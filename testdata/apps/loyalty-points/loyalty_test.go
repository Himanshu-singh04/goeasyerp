package loyaltypoints

import (
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/apptest"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appID is the app's id (application.yaml)
const appID = "0f72f6dc-d125-44df-90c1-e61420d854fe"

// The app's OnModify runs after the base application's: the tier follows the points, and the
// base's Last Date Modified is still set
func TestTierFollowsPoints(t *testing.T) {
	// a company of its own with the app installed (backend/apptest)
	c := apptest.New(t, apptest.App(appID, Register))
	insertTiers(t, c)
	cust := gtables.NewCustomer(c)
	cust.No = "C1"
	if !cust.Insert(false) {
		t.Fatal("insert customer")
	}
	for points, want := range map[int]string{50: "", 120: "SILVER", 700: "GOLD"} {
		cust.Lp_loyalty_points = points
		if !cust.Modify(true) {
			t.Fatalf("modify: %v", cust.TriggerError())
		}
		if string(cust.Lp_tier_code) != want {
			t.Errorf("%d points: tier %q, want %q", points, cust.Lp_tier_code, want)
		}
		if cust.Last_date_modified.IsZero() {
			t.Error("the base application's OnModify did not run")
		}
	}

	// Negative points are refused by the field's check (validation min 0)
	cust.Lp_loyalty_points = -1
	if cust.Modify(true) {
		t.Error("negative points accepted")
	}

	// Disabled (Installed Apps), the app's logic and field checks do not run; its data stays
	extensions.SetDisabled(appID)
	cust.Lp_loyalty_points = 50
	cust.Lp_tier_code = "GOLD"
	if !cust.Modify(true) {
		t.Fatalf("modify with the app disabled: %v", cust.TriggerError())
	}
	if cust.Lp_tier_code != "GOLD" {
		t.Errorf("the disabled app's OnModify ran: tier %q", cust.Lp_tier_code)
	}
	cust.Lp_loyalty_points = -1
	if !cust.Modify(true) {
		t.Errorf("the disabled app's field check ran: %v", cust.TriggerError())
	}
	// … nor its fields' table relation checks (Validate)
	if err := cust.Validate("lp_tier_code", types.Code("NOSUCH")); err != nil {
		t.Errorf("the disabled app's relation check ran: %v", err)
	}
	extensions.SetDisabled()
	if err := cust.Validate("lp_tier_code", types.Code("NOSUCH")); err == nil {
		t.Error("a tier that does not exist accepted with the app enabled")
	}
}

// insertTiers adds the tiers SILVER (100 points) and GOLD (500)
func insertTiers(t *testing.T, c *apptest.Company) {
	t.Helper()
	for code, min := range map[string]int{"SILVER": 100, "GOLD": 500} {
		tier := gtables.NewLPLoyaltyTier(c)
		tier.Code = types.Code(code)
		tier.Min_points = min
		if !tier.Insert(true) {
			t.Fatalf("insert tier %s: %v", code, tier.TriggerError())
		}
	}
}

// On the demo company (routine 901's SMALL demo, made with the app installed, once, and copied
// for each test): the demo's posted invoices gave their customers points through the app's
// event, and a customer gets its tier with the next change
func TestDemoInvoicesGivePoints(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register), apptest.Demo("SMALL"))
	cust := gtables.NewCustomer(c)
	cust.SetFilter("lp_loyalty_points", ">0")
	if !cust.FindFirst() {
		t.Fatal("no demo customer got points from the demo's posted invoices")
	}
	if cust.Lp_loyalty_points%pointsPerInvoice != 0 {
		t.Errorf("customer %s has %d points: not %d per invoice", cust.No, cust.Lp_loyalty_points, pointsPerInvoice)
	}
	insertTiers(t, c)
	cust.Lp_loyalty_points = 600
	if !cust.Modify(true) {
		t.Fatalf("modify: %v", cust.TriggerError())
	}
	if cust.Lp_tier_code != "GOLD" {
		t.Errorf("600 points: tier %q, want GOLD", cust.Lp_tier_code)
	}
}

// In an app's tests the base application's messages are there as the user sees them, with the
// captions of the app's fields, and its printed reports find their layouts — though the tests
// run in the app's folder
func TestBaseMessagesAndPrintouts(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register), apptest.Demo("SMALL"))
	cust := gtables.NewCustomer(c)
	if !cust.FindFirst() {
		t.Fatal("no demo customer")
	}
	err := cust.Validate("lp_tier_code", types.Code("NOSUCH"))
	if err == nil {
		t.Fatal("a tier that does not exist was accepted")
	}
	want := "Loyalty Tier 'NOSUCH' does not exist"
	if err.Error() != want {
		t.Errorf("the base's message is %q, want %q", err.Error(), want)
	}

	result, err := reports.Execute(101, c.GetDB(), c.GetCompany(), c.GetDBType(), reports.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.PDF), "%PDF-") {
		t.Errorf("Customer - List printed %d bytes, no PDF (%s)", len(result.PDF), result.Message)
	}
}

// The app's routine: on a card's customer, as a job with its parameter and log entry, with a
// parameter it refuses, and not while the app is disabled
func TestExpirePoints(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	points := map[string]int{"C1": 10, "C2": 60, "C3": 20}
	for no, n := range points {
		cust := gtables.NewCustomer(c)
		cust.No = types.Code(no)
		cust.Lp_loyalty_points = n
		err := cust.InsertOrError(true)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(want map[string]int) {
		t.Helper()
		for no, n := range want {
			cust := gtables.NewCustomer(c)
			err := cust.GetOrError(no)
			if err != nil {
				t.Fatal(err)
			}
			if cust.Lp_loyalty_points != n {
				t.Errorf("%s: %d points, want %d", no, cust.Lp_loyalty_points, n)
			}
		}
	}

	card := gtables.NewCustomer(c)
	err := card.GetOrError("C1")
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.RunRoutine(expirePointsID, card)
	if err != nil {
		t.Fatal(err)
	}
	if result.Dialog.Message != "The points of 1 customers expired." || !result.Refresh {
		t.Errorf("from the card: %q", result.Dialog.Message)
	}
	check(map[string]int{"C1": 0, "C2": 60, "C3": 20})

	_, err = c.RunJob(expirePointsID, "many")
	if err == nil || err.Error() != "The parameter many is not a number." {
		t.Errorf("a parameter that is no number: %v", err)
	}
	_, err = c.RunJob(expirePointsID, "100")
	if err != nil {
		t.Fatal(err)
	}
	check(map[string]int{"C1": 0, "C2": 0, "C3": 0})
	entry := gtables.NewJobQueueEntry(c)
	if entry.Count() != 2 || !entry.FindLast() || entry.Status != gtables.JobQueueEntry_Status.Success {
		t.Errorf("%d log entries, the last %v", entry.Count(), entry.Status)
	}

	off := apptest.New(t) // without the app: disabled
	_, err = off.RunRoutine(expirePointsID, nil)
	if err == nil {
		t.Error("the routine of a disabled app ran")
	}
	_, err = off.RunJob(expirePointsID, "")
	if err == nil {
		t.Error("the job of a disabled app ran")
	}
}

// The app's page triggers: a calculated field and a field locked for a record of the Customer
// Card and List, a new tier's points, the tiers opened for a customer; none while the app is
// disabled
func TestPageTriggers(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	var last *gtables.LPLoyaltyTier
	for _, code := range []string{"BRONZE", "SILVER"} {
		tier := gtables.NewLPLoyaltyTier(c)
		var err error
		if last == nil {
			err = c.OnNewRecord(tiersPageID, tier, nil)
		} else {
			err = c.OnNewRecord(tiersPageID, tier, last)
		}
		if err != nil {
			t.Fatal(err)
		}
		tier.Code = types.Code(code)
		err = tier.InsertOrError(true)
		if err != nil {
			t.Fatal(err)
		}
		last = tier
	}
	if last.Min_points != 100 {
		t.Errorf("the second tier starts at %d points, want 100", last.Min_points)
	}

	cust := gtables.NewCustomer(c)
	cust.No = "C1"
	cust.Lp_loyalty_points = 30
	for _, pageID := range []int{21, 22} {
		page, err := c.OnAfterGetRecord(pageID, cust)
		if err != nil {
			t.Fatal(err)
		}
		if page.Values()["lp_points_to_next_tier"] != 70 || !*page.States()["lp_tier_code"].Editable {
			t.Errorf("page %d: %v, %v", pageID, page.Values(), page.States())
		}
	}
	cust.Blocked = true
	page, err := c.OnAfterGetRecord(21, cust)
	if err != nil {
		t.Fatal(err)
	}
	if *page.States()["lp_tier_code"].Editable {
		t.Error("a blocked customer's tier can be changed")
	}

	open, err := c.OnOpenPage(tiersPageID, map[string]string{"points": "30"})
	if err != nil {
		t.Fatal(err)
	}
	if len(open.Filters()) != 1 || open.Filters()[0].Value != ">30" {
		t.Errorf("filters %v", open.Filters())
	}

	off := apptest.New(t) // without the app: disabled
	page, err = off.OnAfterGetRecord(21, cust)
	if err != nil || len(page.Values()) != 0 {
		t.Errorf("a disabled app's trigger ran: %v, %v", page.Values(), err)
	}
}
