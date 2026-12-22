package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rshade/finfocus/internal/proto"
)

// ImpactMetricChange pairs a recommendation's current and projected
// sustainability metric for one kind. Delta is projected minus current when
// both sides are present with matching units; otherwise Delta is nil and the
// missing side is never treated as zero.
type ImpactMetricChange struct {
	Kind      string        `json:"kind"`
	Unit      string        `json:"unit,omitempty"`
	Current   *ImpactMetric `json:"current,omitempty"`
	Projected *ImpactMetric `json:"projected,omitempty"`
	Delta     *float64      `json:"delta,omitempty"`
}

func convertProtoImpactMetrics(metrics []proto.ImpactMetric) []ImpactMetric {
	if len(metrics) == 0 {
		return nil
	}
	out := make([]ImpactMetric, len(metrics))
	for i, m := range metrics {
		out[i] = ImpactMetric{
			Kind:       m.Kind,
			Value:      m.Value,
			Unit:       m.Unit,
			Provenance: m.Provenance,
		}
	}
	return out
}

// HasImpactMetrics reports whether either sustainability metric list is non-empty.
func (d *RecommendationImpactDetail) HasImpactMetrics() bool {
	return d != nil && (len(d.CurrentImpactMetrics) > 0 || len(d.ProjectedImpactMetrics) > 0)
}

// ImpactMetricChanges returns per-kind comparisons of CurrentImpactMetrics and
// ProjectedImpactMetrics in first-seen order. A kind present on only one side
// (or with mismatched units) has Delta == nil.
func (d *RecommendationImpactDetail) ImpactMetricChanges() []ImpactMetricChange {
	if !d.HasImpactMetrics() {
		return nil
	}

	var order []string
	byKind := make(map[string]*ImpactMetricChange)
	ensure := func(kind string) *ImpactMetricChange {
		if c, ok := byKind[kind]; ok {
			return c
		}
		c := &ImpactMetricChange{Kind: kind}
		byKind[kind] = c
		order = append(order, kind)
		return c
	}

	for i := range d.CurrentImpactMetrics {
		m := d.CurrentImpactMetrics[i]
		if m.Kind == "" {
			continue
		}
		c := ensure(m.Kind)
		cp := m
		c.Current = &cp
	}
	for i := range d.ProjectedImpactMetrics {
		m := d.ProjectedImpactMetrics[i]
		if m.Kind == "" {
			continue
		}
		c := ensure(m.Kind)
		cp := m
		c.Projected = &cp
	}

	changes := make([]ImpactMetricChange, 0, len(order))
	for _, kind := range order {
		c := byKind[kind]
		switch {
		case c.Current != nil && c.Projected != nil:
			if c.Current.Unit == c.Projected.Unit {
				c.Unit = c.Current.Unit
				delta := c.Projected.Value - c.Current.Value
				c.Delta = &delta
			}
		case c.Current != nil:
			c.Unit = c.Current.Unit
		case c.Projected != nil:
			c.Unit = c.Projected.Unit
		}
		changes = append(changes, *c)
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}

// ImpactDisplay formats the recommendation's sustainability metric changes for
// compact table or UI display. Returns an empty string when no metrics exist.
func (d *RecommendationImpactDetail) ImpactDisplay() string {
	changes := d.ImpactMetricChanges()
	if len(changes) == 0 {
		return ""
	}
	parts := make([]string, 0, len(changes))
	for _, c := range changes {
		parts = append(parts, c.Format())
	}
	return strings.Join(parts, ", ")
}

// Format renders a single ImpactMetricChange with exact units and provenance
// next to each value where present.
func (c ImpactMetricChange) Format() string {
	label := ImpactMetricKindLabel(c.Kind)
	switch {
	case c.Delta != nil:
		deltaStr := formatSignedImpactValue(*c.Delta)
		if c.Unit != "" {
			deltaStr += " " + c.Unit
		}
		prov := formatPairedProvenance(c.Current.Provenance, c.Projected.Provenance)
		if prov != "" {
			return fmt.Sprintf("%s %s (%s)", label, deltaStr, prov)
		}
		return fmt.Sprintf("%s %s", label, deltaStr)
	case c.Current != nil && c.Projected != nil:
		// Both sides present, mismatched units: no delta.
		return fmt.Sprintf("%s %s -> %s",
			label, formatMetricWithProvenance(*c.Current), formatMetricWithProvenance(*c.Projected))
	case c.Current != nil:
		return fmt.Sprintf("%s %s (current)", label, formatMetricWithProvenance(*c.Current))
	case c.Projected != nil:
		return fmt.Sprintf("%s %s (projected)", label, formatMetricWithProvenance(*c.Projected))
	default:
		return ""
	}
}

// ImpactMetricKindLabel returns a short display label for a MetricKind enum name.
func ImpactMetricKindLabel(kind string) string {
	switch kind {
	case "METRIC_KIND_CARBON_FOOTPRINT":
		return "carbon"
	case "METRIC_KIND_ENERGY_CONSUMPTION":
		return "energy"
	case "METRIC_KIND_WATER_USAGE":
		return "water"
	default:
		trimmed := strings.TrimPrefix(kind, "METRIC_KIND_")
		return strings.ToLower(strings.ReplaceAll(trimmed, "_", " "))
	}
}

// ImpactMetricProvenanceLabel returns a short display label for a CostProvenance
// enum name, or empty when unspecified.
func ImpactMetricProvenanceLabel(provenance string) string {
	switch provenance {
	case "", "COST_PROVENANCE_UNSPECIFIED":
		return ""
	case "COST_PROVENANCE_BILLED":
		return "billed"
	case "COST_PROVENANCE_ESTIMATED":
		return "estimated"
	default:
		return strings.ToLower(strings.TrimPrefix(provenance, "COST_PROVENANCE_"))
	}
}

func formatMetricWithProvenance(m ImpactMetric) string {
	s := formatImpactValue(m.Value)
	if m.Unit != "" {
		s += " " + m.Unit
	}
	if prov := ImpactMetricProvenanceLabel(m.Provenance); prov != "" {
		s += " [" + prov + "]"
	}
	return s
}

func formatPairedProvenance(cur, proj string) string {
	curLabel := ImpactMetricProvenanceLabel(cur)
	projLabel := ImpactMetricProvenanceLabel(proj)
	switch {
	case curLabel == "" && projLabel == "":
		return ""
	case curLabel == projLabel:
		return curLabel
	case curLabel != "" && projLabel != "":
		return curLabel + "->" + projLabel
	case curLabel != "":
		return "current: " + curLabel
	default:
		return "projected: " + projLabel
	}
}

func formatSignedImpactValue(v float64) string {
	s := formatImpactValue(v)
	if v > 0 {
		return "+" + s
	}
	return s
}

func formatImpactValue(v float64) string {
	if v == 0 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "0" || s == "-0" {
		// A change too small for six decimals is still a change.
		return strconv.FormatFloat(v, 'g', 3, 64)
	}
	return s
}
