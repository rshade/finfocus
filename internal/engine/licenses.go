package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
)

// LicenseGroup compares resources with the same included license.
type LicenseGroup struct {
	Publisher string                `json:"publisher"`
	Product   string                `json:"product"`
	Edition   string                `json:"edition"`
	Resources []LicensedResource    `json:"resources"`
	Available []LicenseAvailability `json:"available,omitempty"`
}

// LicensedResource separates the price breakdown from the alternative quote.
type LicensedResource struct {
	URN            string   `json:"urn"`
	Currency       string   `json:"currency"`
	Display        string   `json:"display,omitempty"`
	MonthlyCharge  *float64 `json:"monthlyCharge,omitempty"`
	MonthlySavings *float64 `json:"monthlySavings,omitempty"`
}

// LicenseAvailability combines agreements within one source and unit only.
type LicenseAvailability struct {
	Source  string  `json:"source"`
	Metric  string  `json:"metric"`
	Display string  `json:"display"`
	Units   float64 `json:"units"`
}

type licenseKey struct{ publisher, product, edition string }

func licenseIdentity(publisher, product, edition string) licenseKey {
	return licenseKey{strings.ToLower(publisher), strings.ToLower(product), strings.ToLower(edition)}
}

func rowLicense(row *OverviewRow) *proto.IncludedLicense {
	if !row.CountsProjected() || row.Status == StatusDeleting {
		return nil
	}
	if list := row.ListProjectedCost(); list != nil {
		return list.License
	}
	return nil
}

// LoadLicenseAvailability reads organization data once per product per overview.
// Only the transient rows receive the answers, never the cached projections.
func (e *Engine) LoadLicenseAvailability(ctx context.Context, rows []OverviewRow) {
	e.LoadPreviewLicenses(ctx, rows, nil)
}

// LoadPreviewLicenses reuses the initial inventory for the same products in this preview.
func (e *Engine) LoadPreviewLicenses(ctx context.Context, rows, prior []OverviewRow) {
	seen := make(map[licenseKey][]LicenseAvailability)
	for i := range prior {
		if l := rowLicense(&prior[i]); l != nil {
			seen[licenseIdentity(l.Publisher, l.Product, l.Edition)] = prior[i].AvailableLicenses
		}
	}
	for i := range rows {
		rows[i].AvailableLicenses = nil
		l := rowLicense(&rows[i])
		if l == nil || l.Publisher == "" || l.Product == "" {
			continue
		}
		key := licenseIdentity(l.Publisher, l.Product, l.Edition)
		if _, ok := seen[key]; !ok {
			seen[key] = e.licenseSources(ctx, l)
		}
		rows[i].AvailableLicenses = seen[key]
	}
}

func (e *Engine) licenseSources(ctx context.Context, l *proto.IncludedLicense) []LicenseAvailability {
	var available []LicenseAvailability
	for _, client := range e.clients {
		if client == nil || client.Conn == nil ||
			!client.HasCapability(pluginhost.CapabilityLicenseEntitlements) {
			continue
		}
		answer, err := readAvailability(ctx, client, l)
		if err != nil {
			logging.FromContext(ctx).
				Warn().
				Str("component", "engine").
				Str("operation", "license_entitlements").
				Str("plugin", client.Name).
				Msg("could not read license inventory")
			continue
		}
		available = append(available, answer...)
	}
	return available
}

// Bound a source that keeps returning fresh tokens until the deadline.
const maxLicensePages = 100

type licenseAgreement struct {
	metric pbc.LicenseMetric
	id     string
}

func readAvailability(
	ctx context.Context,
	client *pluginhost.Client,
	l *proto.IncludedLicense,
) ([]LicenseAvailability, error) {
	// Bound all pages for this product and source without consuming the next lookup’s budget.
	ctx, cancel := context.WithTimeout(ctx, perResourceTimeout)
	defer cancel()
	rpc := pbc.NewLicenseEntitlementSourceServiceClient(client.Conn)
	req := &pbc.GetLicenseEntitlementsRequest{Publisher: l.Publisher, Product: l.Product, Edition: l.Edition}
	tokens := map[string]bool{}
	inventory := licenseInventory{
		totals:     map[string]float64{},
		incomplete: map[string]bool{},
		seen:       map[licenseAgreement]bool{},
	}
	for {
		resp, err := rpc.GetLicenseEntitlements(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("reading license entitlements: %w", err)
		}
		if err = inventory.addPage(resp, l); err != nil {
			return nil, err
		}
		req.PageToken = resp.GetNextPageToken()
		if req.GetPageToken() == "" {
			break
		}
		if len(tokens) >= maxLicensePages-1 {
			return nil, errors.New("license page limit exceeded")
		}
		if tokens[req.GetPageToken()] {
			return nil, errors.New("repeated license page token")
		}
		tokens[req.GetPageToken()] = true
	}
	return inventory.available(client.Name), nil
}

type licenseInventory struct {
	totals     map[string]float64
	incomplete map[string]bool
	seen       map[licenseAgreement]bool
}

func (inv licenseInventory) addPage(resp *pbc.GetLicenseEntitlementsResponse, l *proto.IncludedLicense) error {
	for _, item := range resp.GetEntitlements() {
		if !matchesLicense(item, l) {
			continue
		}
		key := licenseAgreement{metric: item.GetMetric(), id: item.GetAgreementId()}
		if inv.seen[key] {
			return errors.New("duplicate license agreement")
		}
		inv.seen[key] = true
		metric := strings.ToLower(strings.TrimPrefix(item.GetMetric().String(), "LICENSE_METRIC_"))
		if item.Available == nil || item.GetAvailable() < 0 || math.IsNaN(item.GetAvailable()) ||
			math.IsInf(item.GetAvailable(), 1) {
			inv.incomplete[metric] = true
			continue
		}
		inv.totals[metric] += item.GetAvailable()
	}
	return nil
}

func (inv licenseInventory) available(source string) []LicenseAvailability {
	var available []LicenseAvailability
	for _, metric := range slices.Sorted(maps.Keys(inv.totals)) {
		if !inv.incomplete[metric] && !math.IsInf(inv.totals[metric], 1) {
			available = append(
				available,
				LicenseAvailability{
					Source:  source,
					Metric:  metric,
					Units:   inv.totals[metric],
					Display: fmt.Sprintf("%s reports %g available (%s)", source, inv.totals[metric], metric),
				},
			)
		}
	}
	return available
}

func matchesLicense(item *pbc.LicenseEntitlement, l *proto.IncludedLicense) bool {
	return item != nil && item.GetMetric() != pbc.LicenseMetric_LICENSE_METRIC_UNSPECIFIED &&
		strings.EqualFold(item.GetPublisher(), l.Publisher) &&
		strings.EqualFold(item.GetProduct(), l.Product) &&
		strings.EqualFold(item.GetEdition(), l.Edition)
}

func licenseGroups(rows []OverviewRow) []LicenseGroup {
	var groups []LicenseGroup
	indices := make(map[licenseKey]int)
	for i := range rows {
		row := &rows[i]
		l := rowLicense(row)
		if l == nil {
			continue
		}
		key := licenseIdentity(l.Publisher, l.Product, l.Edition)
		idx, ok := indices[key]
		if !ok {
			idx = len(groups)
			indices[key] = idx
			groups = append(
				groups,
				LicenseGroup{
					Publisher: l.Publisher,
					Product:   l.Product,
					Edition:   l.Edition,
					Available: row.AvailableLicenses,
				},
			)
		}
		list := row.ListProjectedCost()
		r := LicensedResource{URN: row.URN, Currency: list.Currency, MonthlySavings: l.MonthlySavings}
		if charge, reported := list.Breakdown["license"]; reported {
			r.MonthlyCharge = &charge
		}
		r.Display = r.display()
		if list != row.ProjectedCost && r.Display != "" {
			r.Display = "list price " + r.Display
		}
		groups[idx].Resources = append(groups[idx].Resources, r)
	}
	return groups
}

// FormatLicenses renders advisory comparisons without changing stack totals.
func FormatLicenses(groups []LicenseGroup) string {
	if len(groups) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nLicenses\n")
	for _, g := range groups {
		fmt.Fprintf(&b, "  %s / %s", cmp.Or(g.Publisher, "Unknown publisher"), cmp.Or(g.Product, "Unknown product"))
		if g.Edition != "" {
			b.WriteString(" / " + g.Edition)
		}
		b.WriteByte('\n')
		for _, r := range g.Resources {
			fmt.Fprintf(&b, "    %s", r.URN)
			if r.Display != "" {
				b.WriteString("  " + r.Display)
			}
			b.WriteByte('\n')
		}
		for _, a := range g.Available {
			fmt.Fprintf(&b, "    %s\n", a.Display)
		}
	}
	return b.String()
}

func (r LicensedResource) display() string {
	var b strings.Builder
	if r.MonthlyCharge != nil {
		fmt.Fprintf(&b, "license %s %.2f/month", r.Currency, *r.MonthlyCharge)
	}
	if r.MonthlySavings != nil {
		fmt.Fprintf(&b, "  could save up to %s %.2f/month", r.Currency, *r.MonthlySavings)
	}

	return strings.TrimSpace(b.String())
}

// LicenseDisplay formats a resource's license for the interactive detail view.
func (r *OverviewRow) LicenseDisplay() string {
	if r == nil || rowLicense(r) == nil {
		return ""
	}
	return FormatLicenses(licenseGroups([]OverviewRow{*r}))
}
