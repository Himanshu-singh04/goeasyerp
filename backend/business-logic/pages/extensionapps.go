package pages

import (
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
)

// The page triggers of extension apps: an app registers them in its Register, for a page of the
// base application or of its own.
//
//	pages.OnAfterGetRecord(21, func(rec *gtables.Customer, page *pages.Control) {
//		page.SetEditable("lp_tier_code", rec.Lp_loyalty_points > 0)
//	})
//
// Several triggers of a page run in registration order, the base application's first. An app's
// trigger adds to what those before it did and cannot undo it (foundation/pages/apptriggers.go).
// A page trigger is about what the page shows: rules belong into the table's triggers, which
// run for every change of a record.

// Control is the page as OnAfterGetRecord sees it: it fills the page's calculated fields
// (SetValue) and switches fields for the record (SetEditable, SetVisible)
type Control = pages.Control

// Open is the page as OnOpenPage sees it: its parameters (Param, SetParam) and filters
// (SetFilter, SetFilterExpression), and the record the user picks first (SelectRecord)
type Open = pages.Open

// FixedFilter is a filter of the list SelectRecord shows
type FixedFilter = pages.FixedFilter

// OnAfterGetRecord registers a trigger that runs for each record the page shows — on a list for
// each row, so it should read little from the database. rec is a record of the page's table.
func OnAfterGetRecord[T any](pageID int, fn func(rec T, page *Control)) {
	pages.AddAfterGetRecord(pageID, fn, 1)
}

// OnNewRecord registers a trigger that runs when the user starts a new record on the page: rec
// is the new record with its initial values, xRec the record it is inserted next to — below it
// when belowXRec — or a blank one when the list is empty (check its key, not belowXRec alone)
func OnNewRecord[T any](pageID int, fn func(rec, xRec T, belowXRec bool)) {
	pages.AddNewRecord(pageID, fn, 1)
}

// OnOpenPage registers a trigger that runs when the page opens: it sets filters the user cannot
// remove, or asks the user to pick a record first; an error stops the page from opening. The
// filters are for the page only, they do not take rights from a user.
func OnOpenPage[T any](pageID int, fn func(rec T, page *Open) error) {
	pages.AddOpenPage(pageID, fn, 1)
}
