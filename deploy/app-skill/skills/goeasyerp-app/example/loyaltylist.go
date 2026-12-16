package loyalty

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// loyaltyListID is the report Loyalty List, printed with the layout
// custom/reports/50201-loyalty-list.yaml: the customers with points, grouped by tier
const loyaltyListID = 50201

type loyaltyList struct{}

func (r *loyaltyList) Definition() *reports.Definition {
	return &reports.Definition{
		OnPreReport: func(run *reports.Run) error {
			run.SetHead() // company_name, today, user_id
			return nil
		},
		DataItems: []*reports.DataItem{{
			Name:                "Customer", // the layout's data item
			Table:               gtables.CustomerTableName,
			Key:                 []string{"lx_tier_code", "no"}, // the groups' field first
			GroupFields:         []string{"lx_tier_code"},
			RequestFilterFields: []string{"no", "lx_tier_code"},
			OnPreDataItem:       reports.Trigger(r.onPreCustomer),
			OnAfterGetRecord:    reports.Trigger(r.onAfterGetCustomer),
		}},
	}
}

func (r *loyaltyList) onPreCustomer(cust *gtables.Customer, run *reports.Run) error {
	run.SetFilterText(cust) // filter_text: the user's filters
	cust.FilterGroup(2)     // a filter of the report's own, besides the user's
	cust.SetFilter("lx_points", ">0")
	cust.FilterGroup(0)
	return nil
}

func (r *loyaltyList) onAfterGetCustomer(cust *gtables.Customer, run *reports.Run) error {
	cust.CalcFields("balance_lcy") // a FlowField is calculated before it is printed
	name := run.Text("NO_TIER")
	tier := gtables.NewLXLoyaltyTier(cust)
	if cust.Lx_tier_code != "" && tier.Get(cust.Lx_tier_code) {
		name = tier.Description.String()
	}
	run.SetValue("tier_name", name)
	return nil
}
