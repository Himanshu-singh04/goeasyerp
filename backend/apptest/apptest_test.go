package apptest

import (
	"testing"
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// a made-up app: its OnInsert puts a mark into a new customer's Search Name
const testAppID = "6f1f2c3e-1d7a-4c55-9a3e-6c9f9e2b1a01"

type markLogic struct{}

func (markLogic) OnInsert(rec *gtables.Customer) error {
	rec.Search_name = "MARKED BY THE APP"
	return nil
}

func register() { gtables.RegisterCustomerLogic(markLogic{}) }

func insertCustomer(t *testing.T, c *Company, no string) *gtables.Customer {
	t.Helper()
	cust := gtables.NewCustomer(c)
	cust.No = types.Code(no)
	cust.Name = "Test Customer"
	err := cust.InsertOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	return cust
}

// Each test's company is its own: what one test writes, the next does not see
func TestCompaniesAreSeparate(t *testing.T) {
	a := New(t)
	insertCustomer(t, a, "C1")
	b := New(t)
	cust := gtables.NewCustomer(b)
	if cust.Get(types.Code("C1")) {
		t.Fatal("the second company sees the first company's customer")
	}
	company := gtables.NewCompany(b)
	if !company.Get(types.Text(CompanyName)) {
		t.Fatal("no company record")
	}
}

// The app's logic runs where the test names the app, and is disabled where it does not
func TestAppLogic(t *testing.T) {
	with := New(t, App(testAppID, register))
	if got := insertCustomer(t, with, "C1").Search_name; got != "MARKED BY THE APP" {
		t.Fatalf("with the app: Search Name %q", got)
	}
	without := New(t)
	if got := insertCustomer(t, without, "C1").Search_name; got == "MARKED BY THE APP" {
		t.Fatal("the app's logic ran in a test that did not name it")
	}
	again := New(t, App(testAppID, register)) // installed once, enabled again
	if got := insertCustomer(t, again, "C2").Search_name; got != "MARKED BY THE APP" {
		t.Fatalf("the app named again: Search Name %q", got)
	}
}

// The test runs as the test user in the company, on the date asked for
func TestUserContext(t *testing.T) {
	day := time.Date(2026, 3, 9, 0, 0, 0, 0, time.Local)
	New(t, Today(day))
	if fcodeunits.CurrentUserID() != UserID || fcodeunits.CurrentCompany() != CompanyName {
		t.Fatalf("user %q company %q", fcodeunits.CurrentUserID(), fcodeunits.CurrentCompany())
	}
	if got := system.WorkDate(); got.String() != types.NewDateFromTime(day).String() {
		t.Fatalf("work date %s", got)
	}
}

// A rolled back transaction leaves nothing behind (the journal works)
func TestRollback(t *testing.T) {
	c := New(t)
	tx, err := ftables.BeginTransaction(c.DB())
	if err != nil {
		t.Fatal(err)
	}
	cust := gtables.NewCustomer(ftables.DBSource(tx, CompanyName, c.GetDBType()))
	cust.No = "C1"
	if err := cust.InsertOrError(false); err != nil {
		t.Fatal(err)
	}
	if err := ftables.Rollback(tx); err != nil {
		t.Fatal(err)
	}
	if gtables.NewCustomer(c).Get(types.Code("C1")) {
		t.Fatal("the rolled back customer is there")
	}
}

// Demo data is made once and copied: the second company is quick and starts from the demo,
// not from what the first test changed
func TestDemo(t *testing.T) {
	if testing.Short() {
		t.Skip("demo data takes a few seconds")
	}
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local)
	first := New(t, Demo("SMALL"), Today(day))
	cust := gtables.NewCustomer(first)
	if cust.Count() == 0 {
		t.Fatal("no demo customers")
	}
	cust.DeleteAll()

	start := time.Now()
	second := New(t, Demo("SMALL"), Today(day))
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the second demo company took %s: not copied", took)
	}
	if gtables.NewCustomer(second).Count() == 0 {
		t.Fatal("the second company has the first test's changes")
	}
}
