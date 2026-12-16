package loyalty

import (
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/apptest"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
)

// The printed list: the customers with points under their tier, with the totals, and nothing
// cut off
func TestLoyaltyList(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	tier := insertTier(t, c, "SILVER", 100)
	tier.Description = "Silver tier"
	err := tier.ModifyOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	for no, points := range map[string]int{"C1": 0, "C2": 20, "C3": 120, "C4": 1300} {
		cust := insertCustomer(t, c, no, points)
		if points >= tier.Min_points {
			cust.Lx_tier_code = tier.Code
			err = cust.ModifyOrError(true)
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	paper, err := c.PrintReport(loyaltyListID, reports.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Loyalty List", "No tier", "C2", "Silver tier", "C3", "C4", "1,420", "1,440"} {
		if !paper.Printed(want) {
			t.Errorf("%q is not printed", want)
		}
	}
	if paper.Printed("C1") {
		t.Error("a customer without points is printed")
	}
	for _, text := range paper.Cut() {
		t.Error(text)
	}
}
