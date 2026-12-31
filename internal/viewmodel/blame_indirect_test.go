package viewmodel

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/blame"
)

func blameTestIndirectCause() blame.AttributionCause {
	const serviceType = "aws:ecs/service:Service"
	rta := blameTestURN("aws:ec2/routeTableAssociation:RouteTableAssociation", "priv-rta")
	route := blameTestURN("aws:ec2/route:Route", "priv-route")
	nat := blameTestURN("aws:ec2/natGateway:NatGateway", "nat-main")
	var drivers []blame.IndirectDriver
	for _, name := range []string{"worker-svc", "mail-svc", "sync-svc", "cron-svc"} {
		urn := blameTestURN(serviceType, name)
		drivers = append(drivers, blame.IndirectDriver{
			URN: urn, ResourceType: serviceType, Operation: blame.OperationCreate,
			Update: blameTestUpdate48(), ConnectorURNs: []string{rta, route},
			Path: []string{
				urn, blameTestURN("aws:ec2/subnet:Subnet", "priv-subnet"), rta,
				blameTestURN("aws:ec2/routeTable:RouteTable", "priv-rt"), route, nat,
			},
			Location: &blame.DeclarationSite{File: "infra/workers.ts", Line: 112, SharedCount: 4},
		})
	}
	return blame.AttributionCause{
		URN: nat, ResourceType: "aws:ec2/natGateway:NatGateway", Classification: blame.Indirect,
		DailyDelta: 13.8, MonthlyDelta: 419.75, SharePercent: blameFloat(32.02),
		IndirectDrivers: drivers,
	}
}

func TestPopulateBlameDisplayIndirect(t *testing.T) {
	t.Parallel()

	report := blame.Report{Inflections: []blame.SpendInflection{{
		Causes: []blame.AttributionCause{blameTestIndirectCause()},
	}}}
	PopulateBlameDisplay(&report)
	cause := report.Inflections[0].Causes[0]
	const path = "worker-svc → priv-subnet ← priv-rta → priv-rt ← priv-route → nat-main"

	assert.Equal(t, "Indirect candidate", cause.Display.Classification)
	assert.Equal(t, []string{
		"4 created aws:ecs/service:Service resources linked via " + path,
	}, cause.Display.Drivers)
	driver := cause.IndirectDrivers[0]
	assert.Equal(t, path, driver.PathDisplay)
	assert.Equal(t, blame.DriverDisplay{Operation: "created"}, driver.Display)
	assert.Equal(t, "infra/workers.ts:112 (shared by 4 resources)", driver.Location.Display)
	assert.Equal(t, "Pulumi Update #48 (commit a91f3c2, PR #312, 2026-12-25 21:14Z)", driver.Update.Display)
}

func TestBlamePathArrows(t *testing.T) {
	t.Parallel()

	a := blameTestURN("t:m:T", "a")
	b := blameTestURN("t:m:T", "b")
	c := blameTestURN("t:m:T", "c")
	tests := []struct {
		name   string
		driver blame.IndirectDriver
		want   string
	}{
		{name: "driver depends on affected", driver: blame.IndirectDriver{Path: []string{a, b, c}}, want: "a → b → c"},
		{
			name:   "affected depends on driver",
			driver: blame.IndirectDriver{Path: []string{a, b, c}, Reverse: true},
			want:   "a ← b ← c",
		},
		{
			name:   "connector depends on both neighbors",
			driver: blame.IndirectDriver{Path: []string{a, b, c}, ConnectorURNs: []string{b}},
			want:   "a ← b → c",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, blamePath(tt.driver))
		})
	}
}

func TestBlameDriverGroups(t *testing.T) {
	t.Parallel()

	a := blameTestURN("t:m:T", "a")
	b := blameTestURN("t:m:T", "b")
	report := blame.Report{Inflections: []blame.SpendInflection{{
		Causes: []blame.AttributionCause{{
			Classification: blame.Indirect,
			IndirectDrivers: []blame.IndirectDriver{
				{ResourceType: "t:m:T", Operation: blame.OperationReplace, Path: []string{a, b}},
				{ResourceType: "t:m:T", Operation: blame.OperationDelete, Path: []string{b, a}},
			},
		}},
	}}}
	PopulateBlameDisplay(&report)

	assert.Equal(t, []string{
		"1 replaced t:m:T resource linked via a → b",
		"1 deleted t:m:T resource linked via b → a",
	}, report.Inflections[0].Causes[0].Display.Drivers)
}
