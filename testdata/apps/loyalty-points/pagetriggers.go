package loyaltypoints

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// tiersPageID is the app's list Loyalty Tiers
const tiersPageID = 50000

// registerPageTriggers registers the app's page triggers: on the Customer Card (21) and the
// Customer List (22) and on its own list
func registerPageTriggers() {
	pages.OnAfterGetRecord(21, showLoyalty)
	pages.OnAfterGetRecord(22, showLoyalty)
	pages.OnNewRecord(tiersPageID, newTier)
	pages.OnOpenPage(tiersPageID, openTiers)
}

// showLoyalty fills the calculated field Points to Next Tier (blank in the highest one); a
// blocked customer's tier is not changed
func showLoyalty(rec *gtables.Customer, page *pages.Control) {
	page.SetEditable("lp_tier_code", !rec.Blocked)
	next := 0
	tier := gtables.NewLPLoyaltyTier(rec)
	for found := tier.FindSet(); found; found = tier.Next() {
		missing := tier.Min_points - rec.Lp_loyalty_points
		if missing > 0 && (next == 0 || missing < next) {
			next = missing
		}
	}
	if next > 0 {
		page.SetValue("lp_points_to_next_tier", next)
	}
}

// newTier: a new tier starts 100 points above the one before it
func newTier(rec, xRec *gtables.LPLoyaltyTier, belowXRec bool) {
	if belowXRec && xRec.Code != "" { // blank: the list is empty
		rec.Min_points = xRec.Min_points + 100
	}
}

// openTiers: opened from a customer (the parameter points) the list shows the tiers above its
// points
func openTiers(_ *gtables.LPLoyaltyTier, page *pages.Open) error {
	if page.Param("points") != "" {
		page.SetFilterExpression("min_points", ">"+page.Param("points"))
	}
	return nil
}
