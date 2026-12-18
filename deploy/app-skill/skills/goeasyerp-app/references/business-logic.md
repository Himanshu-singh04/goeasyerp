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
	reports.Register(loyaltyListID, "lx-loyalty-list",
		func() reports.Report { return &loyaltyList{} })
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

## Printed reports

A report prints when it has a layout: the file `custom/reports/<no>-<name>.yaml`, with the
report's number in its name and as its `id`. Its request page then offers preview, print and PDF;
the Job Queue keeps the PDF with the job's log and can e-mail it. The Go part is a report as
above:

```go example/loyaltylist.go
		DataItems: []*reports.DataItem{{
			Name:                "Customer", // the layout's data item
			Table:               gtables.CustomerTableName,
			Key:                 []string{"lx_tier_code", "no"}, // the groups' field first
			GroupFields:         []string{"lx_tier_code"},
			RequestFilterFields: []string{"no", "lx_tier_code"},
			OnPreDataItem:       reports.Trigger(r.onPreCustomer),
			OnAfterGetRecord:    reports.Trigger(r.onAfterGetCustomer),
		}},
```

```go example/loyaltylist.go
func (r *loyaltyList) onAfterGetCustomer(cust *gtables.Customer, run *reports.Run) error {
	cust.CalcFields("balance_lcy") // a FlowField is calculated before it is printed
```

The layout says, per data item, which sections print and what is in them:

```yaml example/custom/reports/50201-loyalty-list.yaml
        - type: group_header
          group: lx_tier_code
          height: 7
          elements:
            - {value: tier_name, x: 0, y: 1.5, width: 106, bold: true}
        - type: body
          height: 4.5
          elements:
            - {field: "no", x: 0, y: 0, width: 25}
            - {field: name, x: 26, y: 0, width: 80}
            - {field: lx_points, x: 107, y: 0, width: 35, align: right}
            - {field: balance_lcy, x: 143, y: 0, width: 37, align: right, decimal_places: "2:2"}
```

- **Sections**: `header` (with `print_on_every_page`), `group_header`, `body`, `group_footer`,
  `footer`, and `trans_header`/`trans_footer` for totals carried over a page.
- **An element prints one of** `text` (a text key), `caption` or `field` (a field of the data item,
  or `<DataItem>.<field>` of one around it), `value` (set with `run.SetValue`), `total` (the sum of
  a field, in a group footer the group's), `total_value` (the sum of a value), `lines`, `image`,
  `page_no`, `line` or `box`.
- **Millimetres**, from the section's top left corner inside the margins. Let the columns of a
  line not overlap, and give amounts 25 or more at size 9. Numbers and dates print in the user's format by
  themselves: never format them in Go.
- `print_if` and `print_unless` name a value: a section or element prints when it is set.
- `run.SetHead()` sets `company_name`, `today` and `user_id`; `run.SetFilterText(rec)` sets
  `filter_text`.
- **Texts** are in `reports.yaml` under the report's number. `PAGE`, `TOTAL`, `AMOUNT`,
  `QUANTITY` and others are shared by all reports (`reports.shared.texts` in the base's
  translations) and need no text of the app. Prefer `caption` for a column with a field.
- **Groups** need the group's field first in `Key`, and in `GroupFields`.
- For lines inside a document, nest a data item (`DataItems`) and link it with
  `Link: map[string]string{"document_no": "no"}` (the line's field → the header's).
- `run.Context()` is the record of the page it runs from, when `ContextTable` names its table.

Look at a similar report of the base: `backend/definitions/reports/` and
`backend/business-logic/reports/`.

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
- **Names outside the app API.** Of the base an app may use only the names its app API lists
  (`backend/foundation/appaudit/api.go` in the base); the build refuses the rest with
  `REFUSED [api]` and the name. Open: the records (`New…`, `Get…` of setups, `Register…Logic`,
  the fields and the classic record functions), `types`, `system`, `format`, `errors`, translated
  texts (`i18n.GetInstance().Message`), the run's user, language, dates and dialog
  (`codeunits.CurrentUserID`, `Message`, `Confirm`, `RequestInput` …), registering functions,
  routines, reports and page triggers, subscribing to the posting events, and posting through
  `genjnl`, `salesposting`, `purchposting` and `itemjnl`. Not open: the session, context or
  dialog themselves (`CurrentAccess`, `GetCurrentContext`), `TableFields`, `functions.Lookup`,
  `reports.Layouts`, publishing an event, other companies. When a task needs a name that is not
  open, stop and tell the user: the base adds names on request.
- **Calls** such as `GetDB`, `Exec`, `Query`, `Begin`, `ChangeCompany`, `InitTemporary`,
  `Consistent`, `SetCurrentContext`. The name alone is refused, so do not name your own functions
  like that either.
- **Record sources of the app's own:** a type of the app with a method `GetCompany`, `GetDB` or
  `GetDBType`, also through an embedded field (`struct{ *codeunits.RoutineRun }`) or an interface
  naming one. Open records from what the code was given: `run`, `rec`, the event's record.
- **`go` statements.**
- **Registering outside `Register`** (in an `init` function, or later in a trigger), replacing a
  report, routine or function the base or another app registered, or a routine or report number
  outside the app's own series: the server does not start.
- **The security and system tables:** `gtables.User`, `UserMember`, `UserRole`, `Permission`,
  `Company`, `APIToken`, `InstalledApp`, `JobQueue`, `SMTPSetup`, the AI tables, the change log and
  security events, and their `New…`, `Get…` and `Register…Logic`. The user's ID is
  `system.UserId()`; `UserSetup` and `CompanyInformation` are open. `gtables.Language` is read
  only (no `Insert`, `Modify`, `Delete`, `Rename`).
- **Changing another package's variables**, in any form (`pkg.X = …`, `pkg.X[k] = …`,
  `&pkg.X`, `*p = …` through a pointer to the base's type).
- **Other modules** in `go.mod`, imports of a module it does not require, a module path that is
  the base's or a library's, a `vendor` folder, `replace`, build constraints, `//go:generate`, dot imports
  (`import . "…"`).

Never work around the audit. When the task needs one of these, stop and tell the user.

**Not possible for an app**, although the base does it. Say so instead of trying:

- **Writing ledger entries or registers itself** (the tables marked `posted: true`: G/L,
  customer, vendor, item entries …). The server refuses an app's `Insert`, `Delete`, `Rename`
  and changes of their fields (except those users may change: On Hold, Due Date, Applies-to ID).
  Post through the base's posting instead (`genjnl.NewGenJnlPostLine(run)`, the sales or item
  journal posting), and inside `run.Transaction(…)` (a report: `Transaction: true`): the G/L
  posting refuses to run outside a transaction. A test may write entries to set up its data.
- **Temporary pages and matrix pages** (pages whose rows or columns the code makes).
- **Changing the paper of a base report** (the invoice, the order confirmation): its layout cannot be
  replaced or extended. An app can print a report of its own.
- **Calling outside services or reading files on the server.** An outside program uses the
  base's API instead (`docs/api.md` in the base).
