// Package myapp is the app's business logic. The server calls Register at startup, after the
// base application has registered its own logic.
//
// Delivery zones: a customer belongs to a zone (Customer: Delivery Zone Code), a blocked zone
// cannot be chosen, and a new sales order for the customer is to be shipped the zone's delivery
// days after its order date.
package myapp

import (
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Register registers the app's business logic: everything registered here belongs to the app
// and stops while the app is disabled
func Register() {
	gtables.RegisterCustomerLogic(customerLogic{})
	gtables.RegisterSalesHeaderLogic(salesHeaderLogic{})
}

type customerLogic struct{}

// OnValidate_Myapp_delivery_zone_code: a blocked zone cannot be chosen (runs after the field's
// table relation is checked, so the zone exists)
func (customerLogic) OnValidate_Myapp_delivery_zone_code(rec *gtables.Customer) error {
	if rec.Myapp_delivery_zone_code == "" {
		return nil
	}
	zone := gtables.NewMYAPPDeliveryZone(rec)
	err := zone.GetOrError(rec.Myapp_delivery_zone_code)
	if err != nil {
		return err
	}
	if zone.Blocked {
		return rec.FieldError("myapp_delivery_zone_code", text("MYAPP_ZONE_BLOCKED", zone.Code))
	}
	return nil
}

type salesHeaderLogic struct{}

// OnValidate_Sell_to_customer_no: an order for a customer in a zone is to be shipped the zone's
// delivery days after its order date (runs after the base application's trigger, which has
// filled in the customer's fields)
func (salesHeaderLogic) OnValidate_Sell_to_customer_no(rec *gtables.SalesHeader) error {
	if rec.Document_type != gtables.SalesHeader_Document_type.Order {
		return nil
	}
	cust := gtables.NewCustomer(rec)
	if !cust.Get(rec.Sell_to_customer_no) {
		return nil
	}
	if cust.Myapp_delivery_zone_code == "" {
		return nil
	}
	zone := gtables.NewMYAPPDeliveryZone(rec)
	err := zone.GetOrError(cust.Myapp_delivery_zone_code)
	if err != nil {
		return err
	}
	if zone.Delivery_days > 0 && !rec.Order_date.IsZero() {
		return rec.Validate("shipment_date", rec.Order_date.AddDays(zone.Delivery_days))
	}
	return nil
}

// text is a message of the app (translations/<language>/messages.yaml) in the user's language,
// with %1, %2 … filled in
func text(key string, values ...any) string {
	msg := i18n.GetInstance().Message(key, fcodeunits.CurrentLanguage())
	return system.StrSubstNo(msg, values...)
}
