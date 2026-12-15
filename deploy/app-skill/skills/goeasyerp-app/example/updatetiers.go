package loyalty

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// updateTiersID is the report Update Loyalty Tiers: a processing-only report, the app's batch
// job — run from a page, the main menu or the Job Queue
const updateTiersID = 50200

// updateTiers has the state of one run (Register makes a new one for each)
type updateTiers struct {
	changed int
}

func (r *updateTiers) Definition() *reports.Definition {
	return &reports.Definition{
		Transaction: true, // all or nothing
		Options:     []reports.Option{{Name: "reset_points", Type: "bool", Default: "false"}},
		DataItems: []*reports.DataItem{{
			Name:                "customer",
			Table:               gtables.CustomerTableName,
			Key:                 []string{"no"},
			RequestFilterFields: []string{"no", "lx_tier_code"},
			OnAfterGetRecord:    reports.Trigger(r.onAfterGetCustomer),
		}},
		OnPostReport: func(run *reports.Run) error {
			run.Message(run.Text("CHANGED", r.changed))
			run.Refresh() // the page it ran from shows the new values
			return nil
		},
	}
}

func (r *updateTiers) onAfterGetCustomer(cust *gtables.Customer, run *reports.Run) error {
	oldPoints, oldTier := cust.Lx_points, cust.Lx_tier_code
	if run.OptionBool("reset_points") {
		cust.Lx_points = 0
	}
	setTier(cust)
	if cust.Lx_points == oldPoints && cust.Lx_tier_code == oldTier {
		return reports.Skip()
	}
	r.changed++
	return cust.ModifyOrError(true)
}
