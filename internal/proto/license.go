package proto

import (
	"math"
	"strings"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// IncludedLicense holds pricing facts only. Organization inventory is never cached.
type IncludedLicense struct {
	Publisher      string   `json:"publisher"`
	Product        string   `json:"product"`
	Edition        string   `json:"edition"`
	MonthlySavings *float64 `json:"monthlySavings,omitempty"`
}

func includedLicense(r *pbc.GetProjectedCostResponse) *IncludedLicense {
	if r.GetLicenseModel() != pbc.LicenseModel_LICENSE_MODEL_INCLUDED {
		return nil
	}
	l := &IncludedLicense{
		Publisher: strings.TrimSpace(r.GetLicensePublisher()),
		Product:   strings.TrimSpace(r.GetLicenseProduct()),
		Edition:   strings.TrimSpace(r.GetLicenseEdition()),
	}
	included, own := r.LicenseIncludedMonthlyCost, r.BringYourOwnMonthlyCost
	if included != nil && own != nil && *included > *own && *own >= 0 && !math.IsInf(*included, 1) {
		savings := *included - *own
		l.MonthlySavings = &savings
	}
	return l
}
