package myapp

import (
	"testing"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/apptest"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appID is the id in application.yaml
const appID = "3f9d6c2a-8b4e-4c1f-9a7d-2e5b8c0f4a61"

// insertZone inserts a delivery zone
func insertZone(t *testing.T, c *apptest.Company, code string, days int, blocked bool) {
	t.Helper()
	zone := gtables.NewMYAPPDeliveryZone(c)
	zone.Code = types.Code(code)
	zone.Delivery_days = days
	zone.Blocked = blocked
	err := zone.InsertOrError(true)
	if err != nil {
		t.Fatal(err)
	}
}

// A blocked zone cannot be given to a customer; an open one can, and the zone counts it
func TestBlockedZoneIsRefused(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	insertZone(t, c, "NORTH", 2, false)
	insertZone(t, c, "ISLANDS", 5, true)

	cust := gtables.NewCustomer(c)
	cust.No = "C1"
	err := cust.InsertOrError(false)
	if err != nil {
		t.Fatal(err)
	}
	err = cust.Validate("myapp_delivery_zone_code", types.Code("ISLANDS"))
	if err == nil {
		t.Error("a blocked zone was accepted")
	}
	err = cust.Validate("myapp_delivery_zone_code", types.Code("NORTH"))
	if err != nil {
		t.Fatal(err)
	}
	err = cust.ModifyOrError(true)
	if err != nil {
		t.Fatal(err)
	}

	zone := gtables.NewMYAPPDeliveryZone(c)
	err = zone.GetOrError(types.Code("NORTH"))
	if err != nil {
		t.Fatal(err)
	}
	zone.CalcFields("no_of_customers")
	if zone.No_of_customers != 1 {
		t.Errorf("customers in the zone: %d, want 1", zone.No_of_customers)
	}
}

// On the demo data: a new order for a customer in a zone is to be shipped the zone's delivery
// days after its order date
func TestOrderShipsAfterTheDeliveryDays(t *testing.T) {
	today := time.Date(2026, 3, 2, 0, 0, 0, 0, time.Local)
	c := apptest.New(t, apptest.App(appID, Register), apptest.Demo("SMALL"), apptest.Today(today))
	insertZone(t, c, "NORTH", 3, false)

	cust := gtables.NewCustomer(c)
	if !cust.FindFirst() {
		t.Fatal("the demo data has no customers")
	}
	err := cust.Validate("myapp_delivery_zone_code", types.Code("NORTH"))
	if err != nil {
		t.Fatal(err)
	}
	err = cust.ModifyOrError(true)
	if err != nil {
		t.Fatal(err)
	}

	salesHeader := gtables.NewSalesHeader(c)
	salesHeader.Document_type = gtables.SalesHeader_Document_type.Order
	err = salesHeader.InsertOrError(true)
	if err != nil {
		t.Fatal(err)
	}
	err = salesHeader.Validate("sell_to_customer_no", cust.No)
	if err != nil {
		t.Fatal(err)
	}
	want := salesHeader.Order_date.AddDays(3)
	if salesHeader.Shipment_date != want {
		t.Errorf("shipment date %s, want %s (order date %s)", salesHeader.Shipment_date, want, salesHeader.Order_date)
	}
}

// A test that does not name the app runs with it disabled: its logic does not run
func TestDisabledAppDoesNotRun(t *testing.T) {
	c := apptest.New(t)
	insertZone(t, c, "ISLANDS", 5, true)
	cust := gtables.NewCustomer(c)
	cust.No = "C1"
	err := cust.InsertOrError(false)
	if err != nil {
		t.Fatal(err)
	}
	err = cust.Validate("myapp_delivery_zone_code", types.Code("ISLANDS"))
	if err != nil {
		t.Errorf("the disabled app's logic ran: %v", err)
	}
}
