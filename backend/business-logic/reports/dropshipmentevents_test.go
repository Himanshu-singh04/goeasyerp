package reports_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/postingpreview"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/purchgetdropshpt"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/purchposting"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// postingEvents records the posting events while a test listens (subscriptions last for the
// test binary); refuseLinked refuses the linked order of a drop shipment
var postingEvents struct {
	listening    bool
	refuseLinked error
	log          []string
}

func init() {
	record := func(event string, linked bool, no, shippedAs types.Code, ships, invoices bool, date types.Date) {
		postingEvents.log = append(postingEvents.log, fmt.Sprintf("%s %s linked=%v document=%s ships=%v invoices=%v %s", event, no, linked, shippedAs, ships, invoices, date))
	}
	salesposting.OnBeforePost.Subscribe(func(e *salesposting.BeforePost) error {
		if !postingEvents.listening {
			return nil
		}
		record("before sales", e.DropShipment, e.SalesHeader.No, "", e.SalesHeader.Ship, e.SalesHeader.Invoice, e.SalesHeader.Posting_date)
		if e.DropShipment {
			return postingEvents.refuseLinked
		}
		return nil
	})
	salesposting.OnAfterPost.Subscribe(func(e *salesposting.AfterPost) error {
		if postingEvents.listening {
			record("after sales", e.DropShipment, e.SalesHeader.No, e.ShipmentNo, e.SalesHeader.Ship, e.SalesHeader.Invoice, e.SalesHeader.Posting_date)
		}
		return nil
	})
	purchposting.OnBeforePost.Subscribe(func(e *purchposting.BeforePost) error {
		if !postingEvents.listening {
			return nil
		}
		record("before purchase", e.DropShipment, e.PurchHeader.No, "", e.PurchHeader.Receive, e.PurchHeader.Invoice, e.PurchHeader.Posting_date)
		if e.DropShipment {
			return postingEvents.refuseLinked
		}
		return nil
	})
	purchposting.OnAfterPost.Subscribe(func(e *purchposting.AfterPost) error {
		if postingEvents.listening {
			record("after purchase", e.DropShipment, e.PurchHeader.No, e.ReceiptNo, e.PurchHeader.Receive, e.PurchHeader.Invoice, e.PurchHeader.Posting_date)
		}
		return nil
	})
}

func listenToPosting(t *testing.T) {
	postingEvents.listening = true
	t.Cleanup(func() {
		postingEvents.listening, postingEvents.refuseLinked, postingEvents.log = false, nil, nil
	})
}

// linkedDropShipment: a sales order with two drop shipment lines on one purchase order. The
// purchase order has another posting date than the sales order.
func linkedDropShipment(t *testing.T, src ftables.Source, day, purchDay types.Date) (salesNo, purchNo types.Code) {
	t.Helper()
	order := dropShipSalesOrder(t, src, day, 3)
	line := gtables.NewSalesLine(src)
	line.Document_type = gtables.SalesLine_Document_type.Order
	line.Document_no = order.No
	line.Line_no = 20000
	mustOK(t, line.Validate("type", gtables.SalesLine_Type.Item))
	mustOK(t, line.Validate("no", types.Code("1000")))
	mustOK(t, line.Validate("quantity", types.NewDecimalFromInt(2)))
	mustOK(t, line.Validate("drop_shipment", true))
	line.Shipment_date = day
	mustOK(t, line.InsertOrError(true))

	item := gtables.NewItem(src)
	mustOK(t, item.GetOrError(types.Code("1000")))
	purchOrder := gtables.NewPurchaseHeader(src)
	purchOrder.Document_type = gtables.PurchaseHeader_Document_type.Order
	mustOK(t, purchOrder.InsertOrError(true))
	mustOK(t, purchOrder.Validate("buy_from_vendor_no", item.Vendor_no))
	mustOK(t, purchOrder.Validate("posting_date", purchDay))
	mustOK(t, purchOrder.Validate("sell_to_customer_no", types.Code("C00010")))
	mustOK(t, purchOrder.ModifyOrError(true))
	mustOK(t, inTransaction(t, src, func(txSrc ftables.Source) error {
		purchHeader := gtables.NewPurchaseHeader(txSrc)
		mustOK(t, purchHeader.GetOrError(map[string]interface{}{"document_type": 1, "no": purchOrder.No}))
		return purchgetdropshpt.Code(purchHeader, order.No)
	}))
	return order.No, purchOrder.No
}

func shipSalesOrder(txSrc ftables.Source, no types.Code) error {
	toPost := gtables.NewSalesHeader(txSrc)
	err := toPost.GetOrError(map[string]interface{}{"document_type": 1, "no": no})
	if err != nil {
		return err
	}
	toPost.Ship = true
	toPost.Invoice = false
	return salesposting.NewSalesPost(txSrc).Run(toPost)
}

func receivePurchOrder(txSrc ftables.Source, no types.Code) error {
	toPost := gtables.NewPurchaseHeader(txSrc)
	err := toPost.GetOrError(map[string]interface{}{"document_type": 1, "no": no})
	if err != nil {
		return err
	}
	toPost.Receive = true
	toPost.Invoice = false
	return purchposting.NewPurchPost(txSrc).Run(toPost)
}

// postedOf counts what the posting of the two orders wrote
func postedOf(src ftables.Source) [3]int {
	return [3]int{gtables.NewItemLedgerEntry(src).Count(), gtables.NewSalesShipmentHeader(src).Count(), gtables.NewPurchRcptHeader(src).Count()}
}

func wantEvents(t *testing.T, what string, want []string) {
	t.Helper()
	if !slices.Equal(postingEvents.log, want) {
		t.Errorf("%s: events\n%q\nwant\n%q", what, postingEvents.log, want)
	}
	postingEvents.log = nil
}

// Shipping a sales order receives the linked purchase order: that order's events run too, once
// for its two lines, with the sales order's date and the receipt's number; a refusal leaves both
// orders unposted, and a preview saves nothing
func TestDropShipmentEventsOfThePurchaseOrder(t *testing.T) {
	src := documentsCompany(t)
	day := types.NewDateFromTime(time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local))
	salesNo, purchNo := linkedDropShipment(t, src, day, types.NewDateFromTime(time.Date(2026, 10, 2, 0, 0, 0, 0, time.Local)))
	listenToPosting(t)
	before := postedOf(src)
	beforeEvents := []string{
		fmt.Sprintf("before sales %s linked=false document= ships=true invoices=false %s", salesNo, day),
		fmt.Sprintf("before purchase %s linked=true document= ships=true invoices=false %s", purchNo, day),
	}

	postingEvents.refuseLinked = errors.New("refused by an app")
	err := inTransaction(t, src, func(txSrc ftables.Source) error { return shipSalesOrder(txSrc, salesNo) })
	if !errors.Is(err, postingEvents.refuseLinked) {
		t.Errorf("the linked order was refused, the posting gave %v", err)
	}
	if postedOf(src) != before {
		t.Errorf("a refused posting wrote something: %v, before %v", postedOf(src), before)
	}
	wantEvents(t, "refused", beforeEvents)
	postingEvents.refuseLinked = nil

	_, err = postingpreview.Run(src.GetDB(), src.GetCompany(), src.GetDBType(), "ADMIN", func(txSrc ftables.Source) error {
		return shipSalesOrder(txSrc, salesNo)
	})
	mustOK(t, err)
	if postedOf(src) != before {
		t.Errorf("a preview saved something: %v, before %v", postedOf(src), before)
	}
	postingEvents.log = nil

	mustOK(t, inTransaction(t, src, func(txSrc ftables.Source) error { return shipSalesOrder(txSrc, salesNo) }))
	receipt := gtables.NewPurchRcptHeader(src)
	receipt.SetRange("order_no", purchNo)
	mustOK(t, boolErr(receipt.FindFirst(), "no receipt of the purchase order"))
	shipment := gtables.NewSalesShipmentHeader(src)
	shipment.SetRange("order_no", salesNo)
	mustOK(t, boolErr(shipment.FindFirst(), "no shipment of the sales order"))
	wantEvents(t, "posted", append(beforeEvents,
		fmt.Sprintf("after purchase %s linked=true document=%s ships=false invoices=false %s", purchNo, receipt.No, day),
		fmt.Sprintf("after sales %s linked=false document=%s ships=false invoices=false %s", salesNo, shipment.No, day)))

	// the event's values are not stored
	purchOrder := gtables.NewPurchaseHeader(src)
	mustOK(t, purchOrder.GetOrError(map[string]interface{}{"document_type": 1, "no": purchNo}))
	if purchOrder.Receive || purchOrder.Posting_date.Equal(day) {
		t.Errorf("the purchase order kept the event's values: receive %v, posting date %s", purchOrder.Receive, purchOrder.Posting_date)
	}

	// invoicing the sales order moves nothing of the purchase order: only the sales order's events
	mustOK(t, inTransaction(t, src, func(txSrc ftables.Source) error {
		toPost := gtables.NewSalesHeader(txSrc)
		mustOK(t, toPost.GetOrError(map[string]interface{}{"document_type": 1, "no": salesNo}))
		toPost.Ship = false
		toPost.Invoice = true
		return salesposting.NewSalesPost(txSrc).Run(toPost)
	}))
	wantEvents(t, "invoiced", []string{
		fmt.Sprintf("before sales %s linked=false document= ships=false invoices=true %s", salesNo, day),
		fmt.Sprintf("after sales %s linked=false document= ships=false invoices=true %s", salesNo, day),
	})
}

// Receiving a purchase order ships the linked sales order: the same the other way round. An order
// whose lines ship nothing now gets no event.
func TestDropShipmentEventsOfTheSalesOrder(t *testing.T) {
	src := documentsCompany(t)
	day := types.NewDateFromTime(time.Date(2026, 10, 6, 0, 0, 0, 0, time.Local))
	salesNo, purchNo := linkedDropShipment(t, src, types.NewDateFromTime(time.Date(2026, 10, 2, 0, 0, 0, 0, time.Local)), day)

	// a line of its own, so the purchase order has something to post without the links
	item := gtables.NewItem(src)
	mustOK(t, item.GetOrError(types.Code("1000")))
	ownLine := gtables.NewPurchaseLine(src)
	ownLine.Document_type = gtables.PurchaseLine_Document_type.Order
	ownLine.Document_no = purchNo
	ownLine.Line_no = 90000
	mustOK(t, ownLine.Validate("type", gtables.PurchaseLine_Type.Item))
	mustOK(t, ownLine.Validate("no", item.No))
	mustOK(t, ownLine.Validate("quantity", types.NewDecimalFromInt(1)))
	mustOK(t, ownLine.InsertOrError(true))
	setLinkedQty := func(qty func(line *gtables.PurchaseLine) types.Decimal) {
		line := gtables.NewPurchaseLine(src)
		line.SetRange("document_type", gtables.PurchaseLine_Document_type.Order)
		line.SetRange("document_no", purchNo)
		line.SetFilter("sales_order_line_no", "<>0")
		for found := line.FindSetBuffered(); found; found = line.Next() {
			mustOK(t, line.Validate("qty_to_receive", qty(line)))
			mustOK(t, line.ModifyOrError(true))
		}
	}
	setLinkedQty(func(*gtables.PurchaseLine) types.Decimal { return types.Decimal{} })
	listenToPosting(t)
	receive := func() error {
		return inTransaction(t, src, func(txSrc ftables.Source) error { return receivePurchOrder(txSrc, purchNo) })
	}

	// nothing of the sales order ships: no event, so nothing to refuse
	postingEvents.refuseLinked = errors.New("refused by an app")
	mustOK(t, receive())
	if len(postingEvents.log) != 2 {
		t.Errorf("events of a posting that ships nothing of the linked order: %q", postingEvents.log)
	}
	postingEvents.log = nil

	setLinkedQty(func(line *gtables.PurchaseLine) types.Decimal { return line.Outstanding_quantity })
	before := postedOf(src)
	err := receive()
	if !errors.Is(err, postingEvents.refuseLinked) {
		t.Errorf("the linked order was refused, the posting gave %v", err)
	}
	if postedOf(src) != before {
		t.Errorf("a refused posting wrote something: %v, before %v", postedOf(src), before)
	}
	postingEvents.refuseLinked = nil
	postingEvents.log = nil

	mustOK(t, receive())
	shipment := gtables.NewSalesShipmentHeader(src)
	shipment.SetRange("order_no", salesNo)
	mustOK(t, boolErr(shipment.FindFirst(), "no shipment of the sales order"))
	receipt := gtables.NewPurchRcptHeader(src)
	receipt.SetRange("order_no", purchNo)
	mustOK(t, boolErr(receipt.FindLast(), "no receipt of the purchase order"))
	wantEvents(t, "posted", []string{
		fmt.Sprintf("before purchase %s linked=false document= ships=true invoices=false %s", purchNo, day),
		fmt.Sprintf("before sales %s linked=true document= ships=true invoices=false %s", salesNo, day),
		fmt.Sprintf("after sales %s linked=true document=%s ships=false invoices=false %s", salesNo, shipment.No, day),
		fmt.Sprintf("after purchase %s linked=false document=%s ships=false invoices=false %s", purchNo, receipt.No, day),
	})
}
