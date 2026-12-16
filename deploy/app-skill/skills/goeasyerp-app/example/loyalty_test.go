package loyalty

import (
	"testing"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/apptest"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appID is the id in application.yaml
const appID = "c93fd3bb-1ffa-4233-9058-ab8222b1e431"

// insertTier inserts an active loyalty tier
func insertTier(t *testing.T, c *apptest.Company, code string, minPoints int) *gtables.LXLoyaltyTier {
	t.Helper()
	tier := gtables.NewLXLoyaltyTier(c)
	tier.Code = types.Code(code)
	tier.Min_points = minPoints
	err := tier.InsertOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	return tier
}

// insertCustomer inserts a customer with points
func insertCustomer(t *testing.T, c *apptest.Company, no string, points int) *gtables.Customer {
	t.Helper()
	cust := gtables.NewCustomer(c)
	cust.No = types.Code(no)
	cust.Lx_points = points
	err := cust.InsertOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	return cust
}

// A closed tier is refused, an active one accepted
func TestClosedTierIsRefused(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	tier := insertTier(t, c, "SILVER", 100)
	cust := insertCustomer(t, c, "C1", 0)
	err := cust.Validate("lx_tier_code", types.Code("SILVER"))
	if err != nil {
		t.Fatal(err)
	}
	tier.Status = gtables.LXLoyaltyTier_Status.Closed
	err = tier.ModifyOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	err = cust.Validate("lx_tier_code", types.Code("SILVER"))
	if err == nil {
		t.Error("a closed tier was accepted")
	}
}

// The report gives every customer the highest tier its points reach
func TestUpdateTiers(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	insertTier(t, c, "SILVER", 100)
	insertTier(t, c, "GOLD", 500)
	want := map[string]types.Code{"C1": "", "C2": "SILVER", "C3": "GOLD"}
	insertCustomer(t, c, "C1", 99)
	insertCustomer(t, c, "C2", 100)
	insertCustomer(t, c, "C3", 700)

	result, err := reports.Execute(updateTiersID, c.GetDB(), c.GetCompany(), c.GetDBType(), reports.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Message != "2 customers changed." {
		t.Errorf("message %q", result.Message)
	}
	for no, tier := range want {
		cust := gtables.NewCustomer(c)
		err = cust.GetOrError(types.Code(no))
		if err != nil {
			t.Fatal(err)
		}
		if cust.Lx_tier_code != tier {
			t.Errorf("customer %s: tier %q, want %q", no, cust.Lx_tier_code, tier)
		}
	}
}

// The routine, run by the Job Queue: every customer starts again from 0 points, keeping the tier
func TestStartLoyaltyYear(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	insertTier(t, c, "SILVER", 100)
	cust := insertCustomer(t, c, "C1", 120)
	cust.Lx_tier_code = "SILVER"
	err := cust.ModifyOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.RunJob(newYearID, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Dialog.Message != "1 customers start again from 0 points." {
		t.Errorf("message %q", result.Dialog.Message)
	}
	err = cust.GetOrError(cust.No)
	if err != nil {
		t.Fatal(err)
	}
	if cust.Lx_points != 0 || cust.Lx_tier_code != "SILVER" {
		t.Errorf("%d points, tier %q", cust.Lx_points, cust.Lx_tier_code)
	}
}

// The page triggers: what the Customer Card shows, and the tiers opened from it
func TestPageTriggers(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	insertTier(t, c, "SILVER", 100)
	insertTier(t, c, "GOLD", 500)
	cust := insertCustomer(t, c, "C1", 120)
	cust.Blocked = true
	page, err := c.OnAfterGetRecord(customerCardID, cust)
	if err != nil {
		t.Fatal(err)
	}
	if page.Values()["lx_points_to_next_tier"] != 380 {
		t.Errorf("calculated fields %v", page.Values())
	}
	if *page.States()["lx_tier_code"].Editable {
		t.Error("a blocked customer's tier can be changed")
	}

	open, err := c.OnOpenPage(tiersPageID, map[string]string{"points": "120"})
	if err != nil {
		t.Fatal(err)
	}
	if len(open.Filters()) != 1 || open.Filters()[0].Value != ">120" {
		t.Errorf("filters %v", open.Filters())
	}

	above := gtables.NewLXLoyaltyTier(c)
	err = above.GetOrError("GOLD")
	if err != nil {
		t.Fatal(err)
	}
	tier := gtables.NewLXLoyaltyTier(c)
	err = c.OnNewRecord(tiersPageID, tier, above)
	if err != nil {
		t.Fatal(err)
	}
	if tier.Min_points != 600 {
		t.Errorf("a tier below GOLD starts at %d points", tier.Min_points)
	}
}

// postSales posts a stored sales document as the Post action does: in a transaction, rolled
// back when the posting is refused
func postSales(t *testing.T, c *apptest.Company, documentType int, no types.Code) error {
	t.Helper()
	tx, err := ftables.BeginTransaction(c.DB())
	if err != nil {
		t.Fatal(err)
	}
	src := ftables.DBSource(tx, c.GetCompany(), c.GetDBType())
	salesHeader := gtables.NewSalesHeader(src)
	err = salesHeader.GetOrError(map[string]any{"document_type": documentType, "no": no})
	if err == nil {
		err = salesposting.NewSalesPost(src).Run(salesHeader)
	}
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}

// On the demo company: posting its open invoice gives the bill-to customer points
func TestPostedInvoiceGivesPoints(t *testing.T) {
	today := time.Date(2026, 3, 2, 0, 0, 0, 0, time.Local)
	c := apptest.New(t, apptest.App(appID, Register), apptest.Demo("SMALL"), apptest.Today(today))
	salesHeader := gtables.NewSalesHeader(c)
	salesHeader.SetRange("document_type", gtables.SalesHeader_Document_type.Invoice)
	if !salesHeader.FindFirst() {
		t.Fatal("the demo data has no open sales invoice")
	}
	cust := gtables.NewCustomer(c)
	err := cust.GetOrError(salesHeader.Bill_to_customer_no)
	if err != nil {
		t.Fatal(err)
	}
	want := cust.Lx_points + pointsPerInvoice

	err = postSales(t, c, int(salesHeader.Document_type), salesHeader.No)
	if err != nil {
		t.Fatal(err)
	}
	err = cust.GetOrError(cust.No)
	if err != nil {
		t.Fatal(err)
	}
	if cust.Lx_points != want {
		t.Errorf("%d points, want %d", cust.Lx_points, want)
	}
}
