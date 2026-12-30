package proto

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

func TestIncludedLicense(t *testing.T) {
	t.Parallel()
	price, zero := 42., 0.
	r := &pbc.GetProjectedCostResponse{LicenseIncludedMonthlyCost: &price}
	assert.Nil(t, mapProjectedProto(r).License)
	r.LicenseModel = pbc.LicenseModel_LICENSE_MODEL_BRING_YOUR_OWN
	assert.Nil(t, mapProjectedProto(r).License)
	r.LicenseModel = pbc.LicenseModel_LICENSE_MODEL_INCLUDED
	l := mapProjectedProto(r).License
	require.NotNil(t, l)
	assert.Nil(t, l.MonthlySavings)
	r.BringYourOwnMonthlyCost = &price
	assert.Nil(t, mapProjectedProto(r).License.MonthlySavings)
	r.BringYourOwnMonthlyCost = &zero
	assert.Equal(t, &price, mapProjectedProto(r).License.MonthlySavings)
}
