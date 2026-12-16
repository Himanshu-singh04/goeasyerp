// Package loyalty is the app's business logic: posted invoices give customers points, and a
// customer's tier follows its points.
package loyalty

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Register registers everything the app adds; it stops while the app is disabled
func Register() {
	gtables.RegisterCustomerLogic(customerLogic{})
	salesposting.OnAfterPost.Subscribe(addInvoicePoints)
	functions.Register("table", gtables.CustomerTableName, "LxAddPoints",
		functions.For(addPoints), functions.WithDialog())
	reports.Register(updateTiersID, "lx-update-loyalty-tiers",
		func() reports.Report { return &updateTiers{} })
	reports.Register(loyaltyListID, "lx-loyalty-list",
		func() reports.Report { return &loyaltyList{} })
	codeunits.RegisterRoutine(codeunits.Routine{ID: newYearID, Name: "Start Loyalty Year", Run: startLoyaltyYear})
	registerPageTriggers()
}

type customerLogic struct{}

// OnValidate_Lx_tier_code: a closed tier cannot be given to a customer (the field's table
// relation is checked before: the tier exists)
func (customerLogic) OnValidate_Lx_tier_code(rec *gtables.Customer) error {
	if rec.Lx_tier_code == "" {
		return nil
	}
	tier := gtables.NewLXLoyaltyTier(rec)
	err := tier.GetOrError(rec.Lx_tier_code)
	if err != nil {
		return err
	}
	if tier.Status == gtables.LXLoyaltyTier_Status.Closed {
		return rec.FieldError("lx_tier_code", text("LX_TIER_CLOSED", tier.Code))
	}
	return nil
}

// setTier gives the customer the highest active tier its points reach (none: blank)
func setTier(cust *gtables.Customer) {
	cust.Lx_tier_code = ""
	tier := gtables.NewLXLoyaltyTier(cust)
	tier.SetCurrentKey("min_points")
	tier.SetRange("status", gtables.LXLoyaltyTier_Status.Active)
	tier.SetFilter("min_points", system.StrSubstNo("..%1", cust.Lx_points))
	if tier.FindLast() {
		cust.Lx_tier_code = tier.Code
	}
}

// pointsPerInvoice: the points a posted sales invoice gives its bill-to customer
const pointsPerInvoice = 10

// addInvoicePoints runs inside the posting's transaction: an error undoes the posting
func addInvoicePoints(e *salesposting.AfterPost) error {
	if e.InvoiceNo == "" {
		return nil
	}
	cust := gtables.NewCustomer(e.SalesHeader)
	err := cust.GetOrError(e.SalesHeader.Bill_to_customer_no)
	if err != nil {
		return err
	}
	cust.Lx_points += pointsPerInvoice
	setTier(cust)
	return cust.ModifyOrError(true)
}

// addPoints is the Customer Card's Add Loyalty Points: it asks for the points and adds them
func addPoints(cust *gtables.Customer) (fcodeunits.Result, error) {
	input := fcodeunits.RequestInput(text("LX_ADD_POINTS"), []fcodeunits.InputField{
		{Name: "points", Label: text("LX_POINTS"), Type: "number", Required: true},
	})
	if input == nil { // canceled
		return fcodeunits.Result{Success: true}, nil
	}
	points := 0
	if !system.Evaluate(&points, input["points"]) || points <= 0 {
		return fcodeunits.Result{}, system.Error(text("LX_POINTS_POSITIVE"))
	}
	cust.Lx_points += points
	setTier(cust)
	err := cust.ModifyOrError(true)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	result := system.Message(text("LX_POINTS_ADDED"), points, cust.Name)
	result.Refresh = true // the card shows the new values
	return result, nil
}

// text is a message of the app (translations/<language>/messages.yaml) in the user's language,
// with %1, %2 … filled in
func text(key string, values ...any) string {
	msg := i18n.GetInstance().Message(key, fcodeunits.CurrentLanguage())
	if len(values) == 0 {
		return msg
	}
	return system.StrSubstNo(msg, values...)
}
