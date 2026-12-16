# Business logic in Go

The app's root package has `func Register()`. The server calls it at startup, after the base's
logic. Everything registered there stops while the app is disabled.

```go example/loyalty.go
// Register registers everything the app adds; it stops while the app is disabled
func Register() {
	gtables.RegisterCustomerLogic(customerLogic{})
	salesposting.OnAfterPost.Subscribe(addInvoicePoints)
	functions.Register("table", gtables.CustomerTableName, "LxAddPoints",
		functions.For(addPoints), functions.WithDialog())
	reports.Register(updateTiersID, "lx-update-loyalty-tiers",
		func() reports.Report { return &updateTiers{} })
	codeunits.RegisterRoutine(codeunits.Routine{ID: newYearID, Name: "Start Loyalty Year", Run: startLoyaltyYear})
	registerPageTriggers()
}
```

## Choose the smallest tool

| Need | Use |
|------|-----|
| Required, length, range, related record exists | the table's YAML, no Go |
| React to or check one field | `OnValidate_<Field>` |
| React to or check a whole record | `OnInsert`, `OnModify`, `OnDelete`, `OnRename` |
| Act when a sales or purchase document is posted | `salesposting` / `purchposting` `OnBeforePost`, `OnAfterPost` |
| A button on a page that works on its record | a page function |
| A calculated column, a field read-only for some records, values of a new record on one page, filters when a page opens | a page trigger |
| A batch job over a table's records, with filters and options, also scheduled | a processing-only report |
| Any other job of its own, also scheduled | a routine |

## Triggers

A method of the logic type, `func (customerLogic) OnModify(rec *gtables.Customer) error`.

- The base's trigger runs first, then the apps'. The first error stops the operation and
  everything is rolled back.
- The field name in `OnValidate_<Field>` is written as in the record:
  `OnValidate_Lx_tier_code`. A misspelled trigger name stops the server at startup.
- In `OnInsert` and `OnModify` set fields on `rec`; do not call `rec.Modify`, the record is
  saved afterwards.
- `rec.XRec()` is the record as it was before the change.
- `OnBeforeInsert/Modify/Delete/Rename(rec, handled *bool) error` run first. `*handled = true`
  skips the base's and every app's triggers of that kind for the record. Ask the user before you
  use it.

```go example/loyalty.go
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
```

## Records

`gtables` is `backend/generated/tables`. `gtables.New<Table>(source)` opens a table in the same
company and transaction as `source`: a record, the report's `run`, or an event's record. Always
open from what you were given. The Go type drops the underscores of the table's name:
`LX_Loyalty_Tier` → `gtables.LXLoyaltyTier`.

| Call | Does |
|------|------|
| `rec.GetOrError(key)` | reads by primary key; the error names the missing record |
| `rec.GetOrError(map[string]any{"document_type": 1, "no": no})` | the same for a key of several fields |
| `rec.Get(key) bool` | the same when a missing record is fine |
| `rec.SetRange("field", from, to)` | a range; one value for equality, none removes the filter |
| `rec.SetFilter("field", "A*\|>=100")` | a filter expression |
| `rec.SetCurrentKey("field")` | the sort order |
| `rec.FindFirst()`, `FindLast()`, `IsEmpty()`, `Count()` | |
| `for found := rec.FindSet(); found; found = rec.Next() { … }` | a loop |
| `rec.Validate("field", value)` | sets a field with its checks and triggers |
| `rec.Field = value` | sets a field without them |
| `rec.InsertOrError(true)`, `ModifyOrError(true)`, `DeleteOrError(true)` | saves with triggers (`false`: without) |
| `rec.CalcFields("field")` | calculates a FlowField; it is 0 before |
| `rec.TestField("field")` | an error when the field is blank |
| `rec.FieldError("field", text)` | an error that names the field |
| `gtables.Get<Setup>(rec)` | a setup table's one record, e.g. `GetSalesReceivablesSetup` |

- **A blank date comes before every date**: the filter `<2026-03-02` finds records without a date
  too. Dates in filters are ISO (`date.String()`). Two filters on one field go into two layers:
  `rec.FilterGroup(2)`, `rec.SetFilter("due_date", "<>''")`, `rec.FilterGroup(0)`.
- Codes are `types.Code`, amounts `types.Decimal` (`a.Add(b)`, `a.Cmp(b)`, never floats), dates
  `types.Date`. Options compare with `gtables.<Table>_<Field>.<Value>`.
- `backend/foundation/system` has `CalcDate`, `Round`, `StrSubstNo`, `WorkDate`, `Evaluate` and
  more. Use `system.WorkDate()`, not `time.Now()`, for the user's date.
- Do not read records inside a loop when one filter does it.

House style, as in the base's `backend/business-logic/`: one statement per line, the call first
and the check after it, not `if err := f(); err != nil`.

## Events

A subscriber runs inside the posting's transaction: an error undoes the posting. For
`OnBeforePost` that is how an app refuses one.

```go example/loyalty.go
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
```

`AfterPost` has `ShipmentNo`, `InvoiceNo` and `CrMemoNo` (sales), `ReceiptNo`, `InvoiceNo` and
`CrMemoNo` (purchases), blank when the posting made none. `BeforePost` has the header only; a
document's totals come from `salespost.SumSalesLines(header, salespost.General)` and
`purchpost.SumPurchLines(header, purchpost.General)` (in `backend/business-logic/`), in the
document's currency and in local currency. After a posting use the numbers, not the header's
`Ship`, `Receive` or `Invoice`: an order that stays open has them off again.

A drop shipment posts two orders at once, a sales order and the purchase order linked to it. From
0.1.231 the linked order runs its events too, with `e.DropShipment` true; a refusal stops both, so
name the order in the message — the user may not have opened it. The quantities posted are those
of the other order. Before that the linked order's events do not run.

These four events are all there are. When an app needs another, say so: it has to be added to the base.

## Page functions

The button's `run_object: "table:Customer.LxAddPoints"` calls the function registered under that
name, with the record as it is stored. `functions.WithDialog()` lets it ask.

```go example/loyalty.go
func addPoints(cust *gtables.Customer) (fcodeunits.Result, error) {
	input := fcodeunits.RequestInput(text("LX_ADD_POINTS"), []fcodeunits.InputField{
		{Name: "points", Label: text("LX_POINTS"), Type: "number", Required: true},
	})
	if input == nil { // canceled
		return fcodeunits.Result{Success: true}, nil
	}
```

- `system.Confirm(text)` asks Yes/No; `system.StrMenu("A,B", 1, title)` gives the choice's
  number, 0 when canceled.
- Return `system.Message(text)` to show a message, with `Refresh: true` on the result when the
  page's data changed. Return an error to refuse.
- Ask before you change anything, never in the middle of the changes.

## Page triggers

For what a page shows: the package is `backend/business-logic/pages`, the page one of the base's
or the app's own.

```go example/pagetriggers.go
func registerPageTriggers() {
	pages.OnAfterGetRecord(customerCardID, showLoyalty)
	pages.OnNewRecord(tiersPageID, newTier)
	pages.OnOpenPage(tiersPageID, openTiers)
}
```

```go example/pagetriggers.go
func showLoyalty(rec *gtables.Customer, page *pages.Control) {
	if rec.Blocked {
		page.SetEditable("lx_tier_code", false)
	}
	tier := gtables.NewLXLoyaltyTier(rec)
```

- `OnAfterGetRecord` runs for each record shown, on a list **for every row**: read as little as
  possible, and prefer a FlowField for a total. It never writes to the database.
- `page.SetValue` fills a calculated field: a page field with `calculated: true` and `type:`
  (definitions.md). A field of the table is not filled this way.
- `page.SetEditable` and `page.SetVisible` switch a field for the record. They are no rule: an
  outside program can still change the field. Put the rule into a table trigger too.
- `OnNewRecord(rec, xRec, belowXRec)` gives a new record values on that page only. Values it
  should have wherever it is made belong in `OnInsert` or the field's `default:`. In an empty
  list `xRec` is a blank record: check its key.
- `OnOpenPage` reads the page's parameters (an action's `run_page_params`) and sets filters the
  user cannot remove. They hide nothing from a user who may read the table. An error stops the
  page from opening.
- The base's triggers run first. An app cannot make editable or visible what the base locked or
  hid, nor replace its values, filters or parameters: that is an error on the page.
- Register the same function for the card and the list when both show the field.

## Batch jobs: a processing-only report

A report loops over the records of its data items, has a request page with options and filters,
and runs from a button, the main menu or the Job Queue (Object Type Report).

```go example/updatetiers.go
func (r *updateTiers) Definition() *reports.Definition {
	return &reports.Definition{
		Transaction: true, // all or nothing
		Options:     []reports.Option{{Name: "reset_points", Type: "bool", Default: "false"}},
		DataItems: []*reports.DataItem{{
			Name:                "customer",
			Table:               gtables.CustomerTableName,
			Key:                 []string{"no"},
			RequestFilterFields: []string{"no", "lx_tier_code"},
			OnAfterGetRecord:    reports.Trigger(r.onAfterGetCustomer),
		}},
		OnPostReport: func(run *reports.Run) error {
			run.Message(run.Text("CHANGED", r.changed))
			run.Refresh() // the page it ran from shows the new values
			return nil
		},
	}
}
```

In a trigger, `reports.Skip()` goes to the next record, `reports.Break()` ends the data item and
`reports.Quit()` the report. Read options with `run.OptionBool`, `OptionInt`, `OptionDate`,
`OptionDecimal`. Fixed filters go into the data item's `OnPreDataItem` with `SetRange`. A
scheduled run has nobody to ask: use `system.GuiAllowed()` before a question.

An app cannot schedule its own job. For "every night", tell the user (and write in the README)
what to set up in each company, on the Job Queue page: Object Type to Run = Report (a routine:
Codeunit), Object ID to Run = its number, the recurrence, and Status = Ready.

## Routines

A routine is a function with a number of the app's `objects` series, run from the main menu, a
button (`run_object: "codeunit:50200"`) or the Job Queue. It has no request page: choose a report
when the user should set filters or options. `codeunits` here is
`backend/business-logic/codeunits`, not the package of the same name in `foundation`.

```go example/newyear.go
func startLoyaltyYear(run *codeunits.RoutineRun) error {
	if run.Interactive() && !system.Confirm(run.Text("CONFIRM")) {
		return nil
	}
	return run.Transaction(func() error {
		changed := 0
		cust := gtables.NewCustomer(run)
```

- Open records from `run`. Write only inside `run.Transaction`, with records opened inside it: an
  error undoes everything. Ask before it, never inside.
- `run.Interactive()` is false when the Job Queue runs it: nobody answers questions.
- `run.Parameter()` is the job's Parameter. The job's log entry is written for you.
- `Table: gtables.CustomerTableName` in the registration makes it work on a page's record:
  `cust, ok := run.Record().(*gtables.Customer)`. It is blank from the main menu and nil from the
  Job Queue (`ok` is false).
- `run.Text("KEY", values…)` reads the routine's texts in `codeunits.yaml`. Give the values here: a
  `%1` without one is removed. `run.Message(text)`, `run.Refresh()` and `run.OpenPage(link)` say
  what happens when it is done.
- A user needs Execute permission on the routine, as on a report: name it in the README.

## Messages

Keys in `messages.yaml`, read in the user's language by a helper of the app:

```go example/loyalty.go
func text(key string, values ...any) string {
	msg := i18n.GetInstance().Message(key, fcodeunits.CurrentLanguage())
	if len(values) == 0 {
		return msg
	}
	return system.StrSubstNo(msg, values...)
}
```

`%1` prints an amount or a date as it is stored. For the user's format pass
`format.Decimal(amount, "2:2", fcodeunits.CurrentLanguage())` or `format.Date(date, …)` from
`backend/foundation/format`.

An error for one field is `rec.FieldError("field", text(…))`; the field's caption comes first in
the message, so write the text to follow it ("must not be …"). Any other refusal is
`system.Error(text(…))`. In a report, `run.Text("KEY", values…)` reads the report's own texts.

## What an app may not use

`cmd/app-audit` refuses these, and an app that fails is not built:

- **Imports.** Allowed from the base: `backend/generated/tables`, `backend/business-logic/…`
  (not `apps`, `migrations`, `scheduler`, `jobqueue`, `docmail`, `demodata`, `themerepo`,
  `refusedposting`) and from `backend/foundation/` only `types`, `system`, `functions`,
  `events`, `codeunits`, `errors`, `i18n`, `format`, `dateformula`, `flowfilter`. From the
  standard library computation only: no `os`, `net`, `net/http`, `database/sql`, `reflect`,
  `log`, `unsafe`.
- **Calls** such as `GetDB`, `Exec`, `Query`, `Begin`, `ChangeCompany`, `InitTemporary`,
  `Consistent`, `SetCurrentContext`. The name alone is refused, so do not name your own functions
  like that either. Nor may a type of the app have a method `GetCompany`, `GetDB` or `GetDBType`.
- **Assigning to another package's variables.**
- **Other modules** in `go.mod`, `replace`, build constraints, `//go:generate`, dot imports
  (`import . "…"`).

Never work around the audit. When the task needs one of these, stop and tell the user.

**Not possible for an app**, although the base does it. Say so instead of trying:

- **Temporary pages and matrix pages** (pages whose rows or columns the code makes).
- **Printed reports**: an app's layout files are not merged. Only processing-only reports work.
- **Calling outside services or reading files on the server.** An outside program uses the
  base's API instead (`docs/api.md` in the base).
