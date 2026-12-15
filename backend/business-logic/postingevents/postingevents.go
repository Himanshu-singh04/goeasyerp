// Package postingevents defines the events of the sales and purchase posting (codeunits 80 and
// 90) that extension apps subscribe to (see foundation/events). It is a package of its own
// because each posting publishes the other's events too: a drop shipment posts the order linked
// to the posted one. Apps use them as salesposting.OnBeforePost, purchposting.OnAfterPost ….
//
// All of them run inside the posting's transaction: a subscriber's error stops the posting and
// nothing of it is saved — with a drop shipment neither of the two orders is posted.
package postingevents

import (
	"github.com/hansjlachmann/goeasyerp/backend/foundation/events"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// BeforeSalesPost: the document about to be posted (its Ship and Invoice say what) — a
// subscriber may refuse it with an error.
//
// DropShipment: the order is not the one the user posts, but shipped because a purchase order
// linked to it is received. Its Ship is set, Invoice is not, and the dates are the purchase
// order's; the quantities shipped are the purchase order's Qty. to Receive. The user may not
// know this order, so an error should name it.
type BeforeSalesPost struct {
	SalesHeader  *gtables.SalesHeader
	DropShipment bool
}

// AfterSalesPost: the document posted and the numbers of the documents the posting wrote (blank
// when it wrote none); the document itself may be deleted already (an invoice, or an order
// invoiced completely). The numbers say what was posted: an order that stays has its Ship and
// Invoice off again. DropShipment: as in BeforeSalesPost, with the
// number of the order's shipment.
type AfterSalesPost struct {
	SalesHeader  *gtables.SalesHeader
	ShipmentNo   types.Code
	InvoiceNo    types.Code
	CrMemoNo     types.Code
	DropShipment bool
}

// BeforePurchPost: the document about to be posted (its Receive and Invoice say what) — a
// subscriber may refuse it with an error.
//
// DropShipment: the order is not the one the user posts, but received because a sales order
// linked to it is shipped. Its Receive is set, Invoice is not, and the dates are the sales
// order's; the quantities received are the sales order's Qty. to Ship. The user may not know
// this order, so an error should name it.
type BeforePurchPost struct {
	PurchHeader  *gtables.PurchaseHeader
	DropShipment bool
}

// AfterPurchPost: the document posted and the numbers of the documents the posting wrote (blank
// when it wrote none); the document itself may be deleted already. The numbers say what was
// posted: an order that stays has its Receive and Invoice off again. DropShipment: as in BeforePurchPost, with the number of the order's receipt.
type AfterPurchPost struct {
	PurchHeader  *gtables.PurchaseHeader
	ReceiptNo    types.Code
	InvoiceNo    types.Code
	CrMemoNo     types.Code
	DropShipment bool
}

var (
	// OnBeforeSalesPost: a sales document is about to be posted
	OnBeforeSalesPost = events.New[*BeforeSalesPost]("Sales-Post.OnBeforePost")
	// OnAfterSalesPost: a sales document was posted
	OnAfterSalesPost = events.New[*AfterSalesPost]("Sales-Post.OnAfterPost")
	// OnBeforePurchPost: a purchase document is about to be posted
	OnBeforePurchPost = events.New[*BeforePurchPost]("Purch.-Post.OnBeforePost")
	// OnAfterPurchPost: a purchase document was posted
	OnAfterPurchPost = events.New[*AfterPurchPost]("Purch.-Post.OnAfterPost")
)

// DropShipment is an order posted along with the order linked to it: its number, the number of
// the shipment or receipt written for it (before the posting: blank) and the dates it is posted on
type DropShipment struct {
	OrderNo      types.Code
	DocumentNo   types.Code
	PostingDate  types.Date
	DocumentDate types.Date
}

// linkedSalesOrder reads the sales order with the posting's dates (the event's, not stored)
func linkedSalesOrder(src ftables.Source, linked DropShipment) (*gtables.SalesHeader, error) {
	salesHeader := gtables.NewSalesHeader(src)
	err := salesHeader.GetOrError(map[string]interface{}{"document_type": int(gtables.SalesHeader_Document_type.Order), "no": linked.OrderNo})
	if err != nil {
		return nil, err
	}
	salesHeader.Posting_date = linked.PostingDate
	salesHeader.Document_date = linked.DocumentDate
	return salesHeader, nil
}

// linkedPurchOrder: linkedSalesOrder for a purchase order
func linkedPurchOrder(src ftables.Source, linked DropShipment) (*gtables.PurchaseHeader, error) {
	purchHeader := gtables.NewPurchaseHeader(src)
	err := purchHeader.GetOrError(map[string]interface{}{"document_type": int(gtables.PurchaseHeader_Document_type.Order), "no": linked.OrderNo})
	if err != nil {
		return nil, err
	}
	purchHeader.Posting_date = linked.PostingDate
	purchHeader.Document_date = linked.DocumentDate
	return purchHeader, nil
}

// BeforeDropShipmentSales publishes OnBeforeSalesPost for a sales order a purchase order ships
func BeforeDropShipmentSales(src ftables.Source, linked DropShipment) error {
	salesHeader, err := linkedSalesOrder(src, linked)
	if err != nil {
		return err
	}
	salesHeader.Ship = true
	salesHeader.Invoice = false
	return OnBeforeSalesPost.Publish(&BeforeSalesPost{SalesHeader: salesHeader, DropShipment: true})
}

// AfterDropShipmentSales publishes OnAfterSalesPost for a sales order a purchase order shipped
func AfterDropShipmentSales(src ftables.Source, linked DropShipment) error {
	salesHeader, err := linkedSalesOrder(src, linked)
	if err != nil {
		return err
	}
	return OnAfterSalesPost.Publish(&AfterSalesPost{SalesHeader: salesHeader, ShipmentNo: linked.DocumentNo, DropShipment: true})
}

// BeforeDropShipmentPurch publishes OnBeforePurchPost for a purchase order a sales order receives
func BeforeDropShipmentPurch(src ftables.Source, linked DropShipment) error {
	purchHeader, err := linkedPurchOrder(src, linked)
	if err != nil {
		return err
	}
	purchHeader.Receive = true
	purchHeader.Invoice = false
	return OnBeforePurchPost.Publish(&BeforePurchPost{PurchHeader: purchHeader, DropShipment: true})
}

// AfterDropShipmentPurch publishes OnAfterPurchPost for a purchase order a sales order received
func AfterDropShipmentPurch(src ftables.Source, linked DropShipment) error {
	purchHeader, err := linkedPurchOrder(src, linked)
	if err != nil {
		return err
	}
	return OnAfterPurchPost.Publish(&AfterPurchPost{PurchHeader: purchHeader, ReceiptNo: linked.DocumentNo, DropShipment: true})
}
