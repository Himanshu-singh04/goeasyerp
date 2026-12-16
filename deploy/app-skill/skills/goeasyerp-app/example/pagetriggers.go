package loyalty

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// The pages with triggers: the base's Customer Card and the app's own list Loyalty Tiers
const (
	customerCardID = 21
	tiersPageID    = 50200
)

func registerPageTriggers() {
	pages.OnAfterGetRecord(customerCardID, showLoyalty)
	pages.OnNewRecord(tiersPageID, newTier)
	pages.OnOpenPage(tiersPageID, openTiers)
}

// showLoyalty: the card shows the points missing to the next active tier; a blocked customer
// keeps its tier
func showLoyalty(rec *gtables.Customer, page *pages.Control) {
	if rec.Blocked {
		page.SetEditable("lx_tier_code", false)
	}
	tier := gtables.NewLXLoyaltyTier(rec)
	tier.SetCurrentKey("min_points")
	tier.SetRange("status", gtables.LXLoyaltyTier_Status.Active)
	tier.SetFilter("min_points", system.StrSubstNo(">%1", rec.Lx_points))
	if tier.FindFirst() {
		page.SetValue("lx_points_to_next_tier", tier.Min_points-rec.Lx_points)
	}
}

// newTier: a new tier starts 100 points above the one it is entered below
func newTier(rec, xRec *gtables.LXLoyaltyTier, belowXRec bool) {
	if belowXRec && xRec.Code != "" { // blank: the list is empty
		rec.Min_points = xRec.Min_points + 100
	}
}

// openTiers: opened from a customer, the list shows only the tiers above its points
func openTiers(_ *gtables.LXLoyaltyTier, page *pages.Open) error {
	if page.Param("points") != "" {
		page.SetFilterExpression("min_points", ">"+page.Param("points"))
	}
	return nil
}
