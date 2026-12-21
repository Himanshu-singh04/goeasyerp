# GoEasyERP extension apps

An extension app adds to GoEasyERP without changing it: new tables and pages, fields on the
base application's tables, fields, columns and buttons on its pages, entries in the main menu,
texts, and business logic that runs alongside the base application's. This guide is for the
author of an app.

**Principles**

- An app only adds. It never edits the base application's files or code, and it never replaces
  or removes what the base application (or another app) has — the build refuses that.
- An app is its own repository, with its own version, releases and CI. It is tested against the
  base release it needs.
- An installation's build merges the base release with the installation's apps and compiles them
  into one program: one database transaction for the base's and the apps' logic, typed fields.
  Apps are never loaded at runtime as separately built code.
- Existing modules are never split out of the base application; new functionality an
  installation needs beyond the base comes as apps.

**Start a new app from the app template**, `https://github.com/hansjlachmann/goeasyerp-app-template`
(Use this template on GitHub, then `go run ./.setup` once: a new id, your name, prefix, number
series and module path). It is a working app — a table and page of its own, a field on Customer
shown on the Customer Card and List, a menu entry, texts in every language, business logic with
tests on the demo data — with its CI and VS Code settings; its README says what to do next. The
template's source is `deploy/app-template` in this repository: CI builds it, and an app its setup
makes, with every change of the base (`scripts/check-app-template.sh`), and
`scripts/publish-app-template.sh <release tag>` publishes it for a release.

**Writing an app with a coding agent?** `deploy/app-skill` is an agent skill (the open `SKILL.md`
format): the rules of this guide as instructions for the agent, with a small example app its code
is taken from. CI builds the example with the base (`scripts/check-app-skill.sh`). An app made from
the app template has it already (after 0.1.233). To use it in another app, copy
`deploy/app-skill/skills/goeasyerp-app` to where the agent looks for skills in your app's
repository.

The test app `testdata/apps/loyalty-points` of this repository has every part described here;
`scripts/check-extension-fixture.sh` builds the base application with it the way an
installation's build does (CI runs it on every change of the base). An app in a repository of
its own, released and installed as described here, is the Test Extension App,
`https://github.com/hansjlachmann/goeasyerp-test-extension-app`.

## 1. An app at a glance

```
goeasyerp-loyalty/                       # the app's repository
├── extensions/                          # the app's directory (its folder in a build)
│   ├── application.yaml                 # identity, prefix, number series, dependencies
│   ├── tables/
│   │   └── 18-customer.extend.yaml      # fields added to Customer
│   ├── pages/
│   │   ├── 21-customer-card.extend.yaml # fields, sections, buttons added to the Customer Card
│   │   └── 22-customer-list.extend.yaml # columns, buttons added to the Customer List
│   ├── menus/
│   │   └── admin.extend.yaml            # entries added to the main menu
│   ├── custom/
│   │   ├── tables/50000-loyalty-tier.yaml    # the app's own tables
│   │   └── pages/50000-loyalty-tiers.yaml    # the app's own pages
│   ├── translations/<language>/*.yaml   # the app's texts (en-US, nb-NO, da-DK)
│   ├── go.mod                           # the app's Go module (business logic)
│   └── *.go                             # func Register() and the logic
└── .github/workflows/ci.yml             # builds and tests the app against the base release
```

## 2. application.yaml — identity, numbers, prefix, dependencies

```yaml
application:
  id: 0f72f6dc-d125-44df-90c1-e61420d854fe   # a new GUID (lower case), never changed
  name: Loyalty Points
  publisher: My Company
  contact: https://example.com
  version: 1.0.0                             # the app's version (its release tags: v1.0.0)
  prefix: lp                                 # the start of the app's own names (below)
  number_series:
    objects: [{from: 50000, to: 50099}]      # its tables, pages, reports, routines
    fields: [{from: 50000, to: 50099}]       # the fields it adds, also to base tables
  dependencies:
    - id: 760e20ec-7a66-4e3f-b6e5-83c94db5a4bd
      name: GoEasyERP Base Application
      min_version: 0.1.161                   # the lowest base release it works with
```

**Numbers.** Every object (table, page, report, routine; unique per object type) and every field
has a number that never changes and is never reused. An app's series must not overlap the base
application's or another app's. The base application (`backend/definitions/application.yaml`)
uses objects 1–999, 1000–1299, 1400–1499, 5400–5499, 5600–5699, 5700–5799 and 9300–9399, fields
1–999, 5400–5499 and 5600–5699, and system tables 2,000,000,000–2,000,000,199. Apps take their
series from 50000 up.

**Prefix.** An app's own names start with its `prefix` (2–10 lower case letters and digits,
starting with a letter) and a separator, so two apps cannot clash by name: the fields it adds to
tables of the base or of another app (`lp_loyalty_points`), its tables (`LP_Loyalty_Tier`) and
its pages (`LP Loyalty Tiers`). The fields of its own tables need none. Name the functions an app
registers on base tables with it too (`LpRecalculatePoints`).

**Dependencies.** Every app depends on the base application; it may also depend on other apps
(and then extend their tables and pages and use their objects and events). A dependency names
the app's `id`, its `name` and the lowest version it needs (`min_version`). The apps of a build
are checked together and merged in dependency order — the base first, an app after the apps it
depends on, so its logic also runs after theirs. Name, publisher and contact are one line of text
each, versions are `major.minor.patch` (with an optional `-rc.1`). Refused, when the app is chosen to install, at
build time and when the server starts: a dependency that is not part of the build, a version
below `min_version`, an id whose app has another name, and apps that depend on each other in a
circle.

## 3. The app's own tables and pages — custom/

New tables (`custom/tables/<id>-<name>.yaml`) and pages (`custom/pages/<id>-<name>.yaml`) are written
exactly like the base application's — its `backend/definitions/tables/*.yaml` and
`backend/definitions/pages/*.yaml` are the examples to follow — with numbers from the app's
series and names with its prefix:

```yaml
table:
  id: 50000
  name: "LP_Loyalty_Tier"
  fields:
    - name: code
      no: 50000
      type: types.Code
      length: 10
      primary_key: true
    - name: min_points
      no: 50002
      type: int
      validation: {min: 0}
  keys:
    - name: Primary
      fields: [code]
      clustered: true
```

The layouts of the app's printed reports are in `custom/reports/<id>-<name>.yaml` (section 8,
"Printed reports").

## 4. Fields on base tables — tables/<id>-<name>.extend.yaml

```yaml
extends_table: Customer          # the table's name or API name — or its number (18)
fields:                          # written like a table definition's fields (every key kept)
  - name: lp_loyalty_points
    no: 50000                    # from the app's field series
    type: int
    validation: {min: 0}
  - name: lp_tier_code
    no: 50001
    type: types.Code
    length: 10
    table_relation: {table: LP_Loyalty_Tier, field: code}
```

The fields become typed fields of the generated record (`rec.Lp_loyalty_points` on
`gtables.Customer`) and columns of the table (added when the server starts, data kept when the
app is removed). Refused: a field without a number in the app's series, a number or name the
table already has, a name without the prefix.

`extends_table` takes the table's number or its name as the table definition writes it — `name`
or `api_name` (`Customer Ledger Entry`, `Customer_ledger_entry`); letter case and spaces versus
underscores do not matter. A name or number no table has stops the merge.

## 5. Pages — pages/<id>-<name>.extend.yaml

An app adds card fields and sections, list columns and buttons to a page; it never changes or
removes what the page has. The page is merged as it is written (every key kept).

```yaml
extends: Customer Card          # the page's name — or its number (21)
layout:
  sections:                     # a card's sections
    - name: General             # an existing section: only fields are added to it
      fields:
        - source: lp_loyalty_points
          after: credit_limit_lcy   # placed after (or before:) a field of the section
          editable: false
    - name: Loyalty             # a new section
      caption: Loyalty
      after: Payments           # placed after (or before:) a section; else at the end
      fields:
        - source: lp_tier_code
  repeater:                     # a list page's columns
    fields:
      - source: lp_loyalty_points
        after: name
        width: 100
actions:
  - name: Loyalty Tiers         # a button, after (or before:) an action
    shortcut: Alt+Y             # every button needs one (see below)
    after: Sales
    promoted: true
    run_page: 50000
  - name: Recalculate Points    # an item of an existing menu button (at any depth)
    in: Customer
    run_object: "table:Customer.LpRecalculatePoints"
```

`extends` takes the page's number or its `name` (letter case and spaces versus underscores do not
matter). A few classic page names belong to two pages — Sales Orders (48 and 9305), Purchase Orders
(56 and 9307) — and are refused as ambiguous: extend those by number.

| Element | Behaviour |
|---------|-----------|
| Card fields, list columns, sections, actions | Added — at the end, or `after:` / `before:` an existing one (a field by its `source`, the others by `name`) |
| `in:` on an action | Added to the items of that menu button |
| An existing section named in `layout.sections` | Only its `fields` are added; its other settings stay |
| Something with the `source` or `name` of an existing one | Refused: an app adds, it never replaces |
| Unknown keys in an extension file, an anchor that does not exist | Refused, naming it |
| Everything added | Marked with the app (`app: <id>`): left out while the app is disabled |

**Keyboard shortcuts.** Every action an app adds that is not a menu button needs a `shortcut:`
(a menu item may have one); the build's test refuses the app otherwise. Write it as
`Ctrl+Alt+Shift+Key`, in that order; it must not be used by another action of the page, an
action with the same name has the same key on every page, and the keys the browsers or the pages
keep are refused (Ctrl+F7 the list's filter pane, Alt+D/E/F/V/S/B/T/H, F1, F3, F5, F6, F10, F12 …).
Free keys are usually an Alt+letter or an F-key with Shift, Ctrl or Alt.

## 6. The main menu — menus/<file>.extend.yaml

```yaml
extends: admin.yaml               # the menu file
items:
  - in: Sales                     # a sub-menu: one name, or the path of names from the top
    after: Customers              # placed after (or before:) an entry; else at the end
    name: Loyalty Tiers
    page_id: 50000
  - in: [Sales, Reports]
    name: Loyalty Points
    run_object: "report:50001"
  - name: Loyalty                 # without in: a new module
    items:
      - name: Loyalty Tiers
        page_id: 50000
```

## 7. Texts — translations/<language>/*.yaml

The app's captions and messages, written like the base application's — `tables.yaml`
(`tables.<table>.caption`, `tables.<table>.fields.<field>`, `tables.<table>.options.<field>.<value>`),
`pages.yaml` (`pages.<page>.caption`), `common.yaml` (`common.actions.<action>`,
`common.sections.<section>`, `common.menu.<entry>`), `messages.yaml` — in every language of the
base application (en-US, nb-NO, da-DK). Keys are the names in lower case with every run of other
characters one `_` ("Loyalty Tiers" → `loyalty_tiers`). They are copied next to the base's texts
as files of their own (`<prefix>-<file>.yaml`). An app only adds texts: a key the base
application or another app already has is refused, as is a language the base application does
not have.

**Checking the texts.** The merge tool lists what is missing:

```bash
go run ./tools/extmerge --check-texts --core backend/definitions --translations translations \
  --extensions ../my-app            # in the base repository; --json for tools
```

It merges the app as a build does (writing nothing) and lists, per language and file, every text
the app's definitions need and the base (or an app it depends on) does not have — its tables'
captions, the fields and option values it adds, its pages' captions and calculated fields, the
actions, sections and menu entries it adds — and every message the app has in one language but
not in another, each with what needs it and YAML to paste (the app's text in another language as
the suggestion, to translate). Keys of its caption files that nothing needs are warnings (a
misspelt key). It fails while a text is missing; an installation's build only warns, and the
pages show the names instead. The template's CI runs it.

### What the definitions may hold

The build checks every value of an app's definitions and stops at the first mistake, naming the
file:

- **Keys:** a key the definition does not have (a misspelt one) is an error; the JSON schemas
  (`backend/schemas`) know them all.
- **File names:** a new table's or page's file starts with its number
  (`50000-loyalty-tier.yaml`), each number in one file. A file never replaces one of the base's
  or of another app's.
- **Names** of fields, columns and keys: lower case letters, digits and `_` (tables and keys also
  upper case), at most 63 characters. A table's `api_name` has the app's prefix, as its name.
- **Values** fit the field: a `default:`, a bound under `validation:` and the constant of a
  FlowField's filter are numbers for number fields, `true`/`false` for `bool`, the option's
  number for options. No text has a line break, a double quote, a backslash or a backquote.
- **References** exist: a FlowField's `source_table`, its `source_field` and the fields it filters
  on, and the fields of keys, are stored fields.
- **Secrets stay secret:** a FlowField, a relation's filter or its dropdown may not read a
  `sensitive` or `masked` field.

## 8. Business logic — the app's Go module

The app's Go code is a Go module in its directory (`go.mod` next to `application.yaml`). Its
go.mod requires the base module (`github.com/hansjlachmann/goeasyerp`) at the base release it
builds on; the module's root package has `func Register()`, which the program calls at startup
— after the base application's logic, the apps in dependency order. Everything an app registers
in `Register` belongs to the app (it stops while the app is disabled). An app registers only
there: registering table logic, functions, routines, reports, page triggers or event
subscribers from an `init` function or later, while the server runs, stops the program. An app
never replaces what the base or another app registered (a report, routine or function of the
same number or name stops the program), and its routines and reports must be in its own number
series. Before a build counts as successful the builder starts its program once (a check
without a database): an app that panics in its `init` or `Register` fails the build ("the
program does not start"), and a built program that does not start on the server three times in
a row is marked Failed — the server goes back to the previous build. A start counts as failed
also when the program has not got past its apps' `init` and `Register` within two minutes (an
endless loop there): the server ends it. So does a crash within five minutes of the start (an
app that fails on the first requests): a start counts as good only after five minutes of
running or a clean stop.

```go
package loyaltypoints

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Register registers the app's business logic
func Register() {
	gtables.RegisterCustomerLogic(customerLogic{})
	salesposting.OnAfterPost.Subscribe(addInvoicePoints)
}

type customerLogic struct{}

// OnModify runs after the base application's Customer OnModify
func (customerLogic) OnModify(rec *gtables.Customer) error { … }
```

**Table triggers.** Business logic is a list per table: the base application's logic and every
app's run in registration order, and the first error stops the operation (the API rolls it
back). An app's logic type has the triggers it needs: `OnInsert`, `OnModify`, `OnDelete`,
`OnRename`, `OnValidate_<Field>` (also of the fields it added) — `func(rec *gtables.<Table>)
error` — and the before-triggers `OnBeforeInsert`, `OnBeforeModify`, `OnBeforeDelete`,
`OnBeforeRename` — `func(rec *gtables.<Table>, handled *bool) error` — which run before the
triggers of that kind; when one sets `*handled = true` the triggers of that kind (the base
application's and every app's) are skipped for that record, the definition's field checks still
run. Use `handled` only to replace base behaviour, sparingly. A method named like a trigger the
table does not have stops the program at startup.

**Events.** For logic that is not a table trigger — posting, prices — the base application
publishes events at chosen points (`backend/foundation/events`), and an app subscribes in its
`Register`. A subscriber runs inside the publisher's transaction: its error stops the operation
and nothing of it is saved.

| Event | Passes | When |
|-------|--------|------|
| `salesposting.OnBeforePost` | `*salesposting.BeforePost` (the sales header, DropShipment) | a sales document is about to be posted — an error refuses it |
| `salesposting.OnAfterPost` | `*salesposting.AfterPost` (the header, ShipmentNo, InvoiceNo, CrMemoNo, DropShipment) | a sales document was posted |
| `purchposting.OnBeforePost` | `*purchposting.BeforePost` (the purchase header, DropShipment) | a purchase document is about to be posted — an error refuses it |
| `purchposting.OnAfterPost` | `*purchposting.AfterPost` (the header, ReceiptNo, InvoiceNo, CrMemoNo, DropShipment) | a purchase document was posted |

After a posting the numbers say what was posted: an order that stays open has its Ship, Receive
and Invoice off again.

A **drop shipment** posts two orders at once: shipping the sales order receives the purchase
order linked to it, and receiving the purchase order ships the sales order. The linked order runs
its own events too (since 0.1.231), with `DropShipment` true: before the posting it has Ship or
Receive on, Invoice off and the dates it is posted on; the quantities are those of the order the
user posts. An error from either order's event stops the whole posting. The user may never have
opened the linked order, so name it in the message.

More events are added to the base where an app needs one: ask for it with the point in the code
and what the app needs to see or change there.

**Page functions, routines and reports.** A button's `run_object: "table:<Table>.<Function>"`
calls a function the app registers with `functions.Register("table", "<Table>", "<Function>",
functions.For(fn))` (with `functions.WithDialog()` when it asks or shows progress). Its own
reports register with `reports.Register` as the base application's do, with numbers from its
series.

**Routines** (since 0.1.232) register with `codeunits.RegisterRoutine`
(`backend/business-logic/codeunits`), with a number from the app's object series. The main menu and
buttons run one with `run_object: "codeunit:<number>"`, the Job Queue by its number; users need
Execute permission on it.

```go
codeunits.RegisterRoutine(codeunits.Routine{ID: 50010, Name: "Expire Points", Run: expirePoints})

func expirePoints(run *codeunits.RoutineRun) error {
	if run.Interactive() && !system.Confirm(run.Text("CONFIRM")) {
		return nil
	}
	return run.Transaction(func() error {
		cust := gtables.NewCustomer(run) // in the run's company and transaction
		…
		run.Message(run.Text("EXPIRED", expired))
		return nil
	})
}
```

- `Transaction` saves what the function wrote when it returns nil, and undoes it on an error. Open
  the records inside it, and ask the user before it.
- `Interactive` is false in a scheduled run, where nobody answers. `Parameter` is the job's
  Parameter; the job's log entry is written for the app.
- With `Table` in the registration the routine works on the page's record: `run.Record()`, as it is
  stored — a blank record from the main menu, nil from the Job Queue.
- `Message`, `Refresh` (the page reads its data again) and `OpenPage` say what happens afterwards.
- Its caption and texts are in `translations/<language>/codeunits.yaml`:
  `codeunits."<number>".caption` and `.texts.<KEY>` (`run.Text`).

**Page triggers** (after 0.1.232) register with the package `backend/business-logic/pages`, for a
page of the base application or of the app:

```go
pages.OnAfterGetRecord(21, func(rec *gtables.Customer, page *pages.Control) {
	page.SetValue("lp_points_to_next_tier", pointsToNextTier(rec)) // a calculated field
	page.SetEditable("lp_tier_code", !rec.Blocked)
})
```

- `OnAfterGetRecord` runs for each record the page shows — on a list for every row, so it should
  read little. It fills the page's calculated fields (`calculated: true` and `type:` in the page
  YAML, the caption in `pages.yaml` under `pages.<page>.fields.<field>`) and switches fields for
  the record (`SetEditable`, `SetVisible`).
- `OnNewRecord(page, func(rec, xRec, belowXRec))` gives a record started on the page its first
  values, e.g. from the record it is entered below (a blank record in an empty list).
- `OnOpenPage(page, func(rec, page) error)` reads the page's parameters (an action's
  `run_page_params`) and sets filters the user cannot remove, or asks for a record first
  (`SelectRecord`). An error stops the page from opening.
- The base application's triggers run first, and an app adds to them: a field they made read-only
  or hid stays so, and replacing one of their values, filters or parameters is an error.
- Page triggers decide what a page shows, not what is allowed: programs that use the API do not
  open pages. A rule belongs in a table trigger.
- Pages on temporary tables and matrix pages (their rows or columns made by code) are not open to
  apps yet.

While an app is disabled its page triggers, routines and reports do not run; a job of the Job Queue that runs one
goes to Error.

**Base conventions apply.** Write logic the way the base application's is written
(`backend/business-logic/` is the example): the generated record methods (`Get`, `FindSet`/`Next`,
`Validate`, `GetOrError`/`ModifyOrError` …), errors with texts from the translations (never an
English text shown to users), and no posting that would leave the general ledger out of balance
(the base refuses it).

**Ledger entries only through posting.** The ledger entry and register tables, and the other
tables marked `posted: true` in their definition (G/L, customer, vendor, bank, item entries …, the
registers, issued reminders, bank statements, attachments, sent e-mails), are written by the base
application's posting. An app posts through the base's routines (`genjnl.NewGenJnlPostLine(run)`,
`salesposting`, the item journal posting …), which write them; the app's own code cannot insert,
delete or rename their records (`Insert`, `InsertAll`, `Delete`, `DeleteAll`, `Rename`) and may
change only the fields users may change on the entry pages (`editable: true` in the definition:
On Hold, Due Date, Applies-to ID …; `ModifyAll` only on such a field). The server refuses the rest
with `ERR_POSTED_TABLE_APP`, also without triggers. Logic an app registers for such a table
(`gtables.RegisterGLEntryLogic` …) is not used. The G/L posting runs in a database transaction
only: a routine posts inside `run.Transaction(…)`, a report with `Transaction: true` in its
Definition; outside one it is refused with `ERR_NOT_IN_TRANSACTION` before anything is written, so
that a posting that does not balance is undone as a whole.

**Printed reports (after 0.1.232).** A report of the app prints when it has a layout,
`custom/reports/<id>-<name>.yaml` — the form of the base's own layouts
(`backend/definitions/reports/`; every key is described in `backend/foundation/reportlayout` and
the schema `report-layout.schema.json`). The request page then offers Preview, Print and PDF, the
Job Queue keeps the PDF with the job's log entry (Show Printout shows it to users who may run the
report) and attaches it to its e-mail, and the report can be chosen in Report Selections and Printer Selections.

- The merge reads each layout as the server does and refuses a mistake in it, and a number
  outside the app's `objects` series: a layout of the base or another app is not replaced.
- A data item or field the report does not have is refused when the report runs, and by the
  build's checks (`go test ./backend/api/handlers`).
- The text check asks for the report's caption and every `text` of the layout in each language,
  except those all reports share (`reports.shared.texts`: `PAGE`, `TOTAL` …).
- `run.SetHead()` sets the values `company_name`, `today` and `user_id`, `run.SetFilterText(rec)`
  the value `filter_text` (the user's filters with their captions).

### Testing the app (`backend/apptest`)

An app's tests are ordinary Go tests (`*_test.go` next to its code). `apptest.New` gives each
test a company of its own — every table of the application with the app's fields, the company
record, the app's logic installed — in a database file that is removed when the test ends. It
needs no container, no network and no C compiler (pure-Go SQLite), so the tests run the same way
in VS Code, on the command line and in the app's CI:

```go
func TestTierFollowsPoints(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register)) // appID: the id in application.yaml
	cust := gtables.NewCustomer(c)                    // the company is a record source
	cust.No = "C1"
	if !cust.Insert(true) {
		t.Fatal(cust.TriggerError())
	}
	…
}
```

- `apptest.Demo("SMALL")` fills the company with the demo data (routine 901; also `SMALL VAT`,
  `LARGE`). It is made once per test run, with the app installed — its triggers and event
  subscribers run on the demo's postings too — and copied for each test: the first test waits a
  few seconds, the others milliseconds. A test changes only its own copy.
- `apptest.Today(date)` sets the date the demo is made around and the work date; set it in a
  test that checks dates, so it does not depend on the day it runs.
- The test runs as the user `TEST` in the company `test` (routines, `system.UserId`,
  `system.WorkDate`). `c.DB()` is the database for code that takes one (a transaction:
  `ftables.BeginTransaction(c.DB())`).
- Messages, captions and report layouts are the merged application's, with the app's own
  `translations/` and (after 0.1.232) `custom/reports/` over them (since 0.1.231; before, the base's messages appeared as their keys):
  a test can check a message's text, and post and print.
- A test may write ledger entries itself to set up its data (code in a `_test.go` file); the
  app's own code may not (see Ledger entries only through posting).
- `c.RunRoutine(number, record)` runs a routine as a page does (a nil record: as the main menu
  does), `c.RunJob(number, parameter)` as a job of the Job Queue.
- `c.PrintReport(number, options)` checks a printed report's layout and prints it;
  `Printed(text)` tells whether a text is on the paper, `Cut()` lists the texts that did not fit.
- `c.OnAfterGetRecord(page, record)`, `c.OnNewRecord(page, record, above)` and
  `c.OnOpenPage(page, parameters)` run a page's triggers, the base application's and the app's,
  and return what they set.
- An app is installed once per test run; a test that does not name it runs with the app
  disabled. Tests with different apps or options must not run in parallel (`t.Parallel`).
- The database is SQLite, not PostgreSQL: SQL the base writes for both behaves the same, and
  the app's own code reaches the database only through the generated records.
- `apptest` is for tests only: the app audit refuses it in the app's other code.

The test app `testdata/apps/loyalty-points` has two examples: a customer's tier following its
points, and the demo's posted invoices giving points through the app's event.

### What an app's Go code may use (the app audit)

Every app is audited before an installation builds it into the server — by the installation's
builder, by Upload App (before the package is recorded) and in an installation repository's CI
pipeline. An app that fails is not built. Run the same audit on your app before you release it:

```bash
go run github.com/hansjlachmann/goeasyerp/cmd/app-audit path/to/your-app
```

The audit reads the source that is built: `*_test.go` files are left out, and so are hidden
files and folders (`.git`, `.github`, `.vscode` …) and a `go.work` you have for your editor:
no build takes them either. It refuses:

- **Getting around Go's rules:** `import "unsafe"`, cgo (`import "C"`, `#cgo`), `//go:linkname`,
  `//go:generate` and other compiler directives (`//go:build`, `//go:embed` and `//go:noinline` are
  allowed, but an app's files have no build constraints: every file is built), assembly, C and
  object files.
- **Standard library packages outside the allowlist:** computation is allowed (`strings`,
  `strconv`, `fmt`, `errors`, `time`, `math`, `sort`, `slices`, `maps`, `regexp`, `bytes`,
  `bufio`, `io`, `context`, `sync`, `unicode`, `encoding/json|csv|base64|hex|xml|binary`,
  hashing, `net/url` …); the environment, files, processes, the network and the database are not
  (`os`, `os/exec`, `syscall`, `net`, `net/http`, `database/sql`, `reflect`, `runtime`, `plugin`,
  `log` …).
- **GoEasyERP outside the app API** (after 0.1.236: a list of allowed names). An app may import
  the records (`backend/generated/tables`), `backend/business-logic` (not `apps`, `migrations`,
  `scheduler`, `jobqueue`, `docmail`, `demodata`, `themerepo`, `refusedposting`) and from
  `backend/foundation` `types`, `system`, `functions`, `events`, `codeunits`, `errors`, `i18n`,
  `format`, `dateformula` and `flowfilter`. Of these it may *use* only the names the app API
  lists (`backend/foundation/appaudit/api.go`) — everything else, also what the base adds later,
  is refused until it is listed:
  - the records of every table that is not a security or system table: `New<Table>`,
    `Get<Setup>`, `Register<Table>Logic`, the record's fields, its constants, option values and
    field numbers, and the classic record functions (`Get`, `FindSet`, `Next`, `SetRange`,
    `SetFilter`, `Validate`, `TestField`, `CalcFields`, `Insert`, `Modify`, `Delete`, `Rename`,
    `TransferFields`, `XRec` …) — not `TableFields`, `ToMap`, `GetDB`, `InitWithDBType`,
    `ChangeCompany` or the `Plain…` functions of secrets;
  - `types`, `system`, `format`, `dateformula` and `errors` whole; `flowfilter.Validate`;
    translated texts (`i18n.GetInstance().Message`, `Translate`, `TableCaption`, `FieldCaption`
    …, not `LoadDir`);
  - the run (`codeunits`): `CurrentUserID`, `CurrentCompany`, `CurrentLanguage`, the dates and
    the work date, `Message`, `Error`, `Confirm`, `RequestInput`, `Hyperlink`, `Notify`,
    `CanExecute`, `CanRead`, `HasPermission`, `Result`, `PageLink` — not the session, the
    context or the dialog themselves (`CurrentAccess`, `GetCurrentContext`,
    `GetCurrentDialog`);
  - registering: `functions.Register`, `For`, `ForArgs`, `ForAssistEdit`, `WithDialog`,
    `WithAssistEdit`, `OnTable` (not `Lookup`, `Resolve`, `All`); routines
    (`codeunits.RegisterRoutine` and the `RoutineRun`'s functions); reports (`reports.Register`,
    `Definition`, `DataItem`, `Option`, `Trigger`, `Skip` … and the `Run`'s functions — not
    `Layouts` or `Execute`); page triggers (`pages.OnAfterGetRecord`, `OnNewRecord`,
    `OnOpenPage` and the `Control`'s and `Open`'s functions);
  - the posting events (`salesposting.OnBeforePost`/`OnAfterPost`, `purchposting.…`:
    `Subscribe`, not `Publish`) and posting through the base: `genjnl.NewGenJnlPostLine(…).Run`,
    `salesposting.NewSalesPost(…).Run`, `purchposting.NewPurchPost(…).Run`,
    `itemjnl.NewItemJnlPostLine(…).Run`.

  An app that needs more asks for it with what it needs to do: the list grows in the base's
  releases. This check needs Go's type information, so it runs where the app's code is compiled:
  the installation's builder, the installation repository's CI, the app template's CI — and on
  your machine, in a base checkout the app is merged into (as for `-govulncheck` below):
  `go run ./cmd/app-audit -typecheck apps/your-app`. Upload App, which has no Go toolchain, runs
  the rest of the audit; the build then runs the type check before anything is compiled. Of the
  standard library's package variables an app may use only `io.EOF` and the other error values,
  `time.UTC`/`time.Local` and the `base64` encodings.
- **Functions that give the server's powers**, whatever their package: the record's database
  connection and SQL (`GetDB`, `SetDB`, `Exec`, `Query`, `QueryRow`, `Begin` …), other
  companies (`ChangeCompany`), other users' rights (`SetCurrentAccess`, `SetCurrentContext`),
  tables on a database of the app's choosing (`InitWithDBType`, `InitTemporary`, `DBSource`), the
  balance check (`Consistent`), the environment (`Getenv`).
- **The security and system tables:** users, roles and their permissions, companies, API tokens,
  installed apps and their builds, packages and audit exceptions, the Job Queue, SMTP Setup, AI
  providers, agents and skills, the change log and its setup, the security events (`gtables.User`,
  `gtables.NewJobQueue`, `gtables.GetSMTPSetup`, `gtables.RegisterCompanyLogic` …), and the
  functions that open any table by its name or number. `system.UserId()` gives the user's ID;
  User Setup, Company Information and the job's log (`JobQueueEntry`) are open as before. The server
  checks every write of these tables too, also one without triggers. Languages (`gtables.Language`)
  are read only: the users' and the Job Queue's language codes follow a rename.
- **Dot imports** (`import . "…"`), and `codeunits.Register`: an app's routines register with
  `codeunits.RegisterRoutine`.
- **Record sources of its own:** a type of the app with a method `GetCompany`, `GetDB` or
  `GetDBType` — declared, promoted from an embedded field (`struct{ *codeunits.RoutineRun }`) or
  named by an interface. Records are opened from what the app was given: a record, an event's
  record, or the report's or routine's run. The server checks it too: `New<Table>` and
  `Get<Setup>` refuse a source that is not one of the base's types (`ERR_RECORD_SOURCE_APP`).
- **Changing another package's variables** in any form (`pkg.X = …`, `(pkg.X) = …`,
  `pkg.X[k] = …`, `delete(pkg.X, k)`, `&pkg.X`, a method with a pointer receiver on it, `*p = …`
  through a pointer to another package's type): an app does not take over the base's or Go's
  behaviour.
- **`go` statements:** code started with `go` would run without the run's user, its
  permissions and its transaction.
- **Modules:** `go.mod` requires only the base (and the modules App Build Setup's *Allowed Go
  Modules* names), and has no `replace` or `exclude` directives. Its own module path is the app's
  alone (`example.com/my-app`): not the path of, or within or around, a module GoEasyERP is built
  from or another app's. Every import is from the standard library, the base, the app's own module
  or a module its `go.mod` requires. No `vendor` folder.
- **Known vulnerabilities in the modules an app brings in:** an app that requires modules besides
  the base is checked with `govulncheck` once it is merged into the base being built (its code
  compiles only there): a function with a known vulnerability that the app's code calls in such a
  module is refused (rule `vulnerability`, the finding names the vulnerability, e.g.
  `GO-2026-1234`, and the version that fixes it). Vulnerabilities in the base's own modules and
  the Go standard library are the base's to fix in its releases. To check yourself, merge your
  app into a base checkout (`go run ./tools/extmerge … --go-root .`, then
  `go generate ./backend/generated/tables`) and run
  `go run ./cmd/app-audit -govulncheck apps/your-app` there.

A finding that is right for an app (an import the allowlist does not have yet) can be approved
by a SUPER user for **exactly one source** — the Git commit or the uploaded package's SHA-256
the report names — in Installed Apps → App Audit Exceptions. A new version, or a tag that moved,
is audited afresh. An approval is recorded in the change log and as a security event. A file the
audit could not read (too large, does not parse, a link) cannot be approved.
Installed Apps → Build → Audit Report gives an app's latest report: the one of the latest build
that took its source, or for an uploaded package no build has taken yet, an audit made then.

The audit does not make an app harmless: an app that passes can still post wrong amounts or
change records in the companies where it runs. It closes the server-wide powers — other
companies, the secrets, files, the network, the database behind the base's checks, other users'
rights. A module allowed in App Build Setup is built in without being audited: allow only modules
you trust.

## 9. Building

`tools/extmerge` merges apps into the base definitions; the base's Dockerfile does it when
`EXTENSIONS_PATH` is a directory of apps (or one app):

```bash
extmerge --core backend/definitions --apps apps --output merged \
         --translations translations --translations-output merged-translations \
         --go-root .
# then: the merged definitions and translations replace the base's, and
go generate ./backend/generated/tables   # the generated records get the apps' fields
go build ./cmd/api-server
```

The merge checks the apps (identity, numbers, prefix, dependencies, what they add), writes each
app's `application.yaml` to `backend/definitions/apps/<id>.yaml` (the server reads the installed
apps from there), and with `--go-root` writes `go.work` (the base and the apps' modules, the base
release an app requires pointed at the base being built) and `backend/installedapps/apps_gen.go` (each
app's `Register`, in dependency order). Both are build outputs, never committed.

**An app's CI** checks out the base release it targets, merges the app into it as above, builds,
and runs the base's page, menu, caption and installed-app tests and the app's own Go tests — the
steps of `scripts/check-extension-fixture.sh` in the base repository. The app template's
`.github/workflows/ci.yml` does all of it, with the app audit, `go vet` and `gofmt`.

## 10. Installing, updating and uninstalling

An app's code is compiled into the program, so installing one takes a build. **App Build
Setup** chooses who builds, one or the other:

- **The installation's own builder (Local Builder).** No repository is needed. The builder runs
  next to the server (`cmd/app-builder`, image `goeasyerp/builder:<version>`). It takes the
  build list from the database and builds the program with the apps into a volume it shares
  with the server, and the server restarts by itself on the new program. Each build and its log
  are listed in App Builds (page 912).
- **A CI pipeline.** The installation has an **installation repository** (template:
  `deploy/installation-template/`) with its build list `apps.yaml` and a GitHub Actions workflow
  that builds and pushes the backend image: the base release of the list with its apps. The
  server runs that image (`BACKEND_IMAGE` in `prod.env`).

Setting either one up is described in `docs/operations.md`.

On **Installed Apps** (Administration → Installed Apps; only users who are SUPER in all companies,
as an app runs in every company):

- **Install App** asks for the app's GitHub repository, its version (a release tag) and the folder
  of its `application.yaml`. The repository must be allowed in App Build Setup (Allowed
  Repositories: GitHub owners or owner/repository, blank allows none). It resolves the tag to its
  commit and records it (Repository Commit), reads `application.yaml` at that commit
  (`GITHUB_TOKEN` of the server for private repositories), checks it against the installed apps
  and those already chosen — numbers, prefix, dependencies and their versions — and shows it as
  **Pending Install**. A newer version of an installed app is an update.
- **Pinned to a commit:** every build — Build Apps, the automatic build after a base upgrade, the
  CI pipeline — takes exactly the recorded commit and refuses when the tag now points to another
  one. A published version never changes: release changes as a new version (a new tag), never by
  moving a tag. Other code under the version that is built in — another commit, another package —
  is refused, also after Uninstall App. An app installed before commits were recorded has none:
  Build Apps and Build List ask to run Install App again with the same version.
- **Uninstall App** marks an app **Pending Removal** (not while another app depends on it).
  **Cancel Pending** takes back a pending install, update or removal: the app is again the version
  built in, with the source it was built from.
- **Build → Build Apps** (Local Builder) asks the builder to build the planned apps. When the
  build is done the server runs it, and the apps show as Installed.
- **Build → Build List** (CI pipeline) downloads `apps.yaml` — the base version and the apps of the next build in
  dependency order, each with its repository, version and folder — to commit to the installation
  repository. Its workflow builds the image; after `scripts/prod.sh pull && up -d` the server shows
  the apps as Installed, and removed apps are gone (their data stays).
- **Upload App** takes an **app package** instead of a repository (App Build Setup: Allow Upload).
  The installation's own builder builds it; a CI pipeline cannot, so Build List refuses a list
  with an uploaded app.

**App packages.** A package is a `.zip` of the app's folder: its `application.yaml`,
definitions, Go code and translations. The files go either at the root of the zip or inside one
top folder, so zipping the `extensions` folder as it is works:

```bash
cd my-app && zip -r ../my-app-1.0.0.zip extensions
```

The package is checked as untrusted input:
- it may be at most 2 MB zipped and 20 MB unpacked;
- it may only contain `.yaml`, `.yml`, `.go`, `.mod`, `.sum`, `.json`, `.md` and `.txt` files,
  plus `LICENSE`, `NOTICE` and `README`;
- links, hidden files and folders, and paths outside the app are refused.

Then its `application.yaml` is checked as Install App checks it. Attach the package to every
release of the app, next to the tag, so installations without GitHub access can upload it.

## 11. Disabling and enabling

Installed Apps has **Disable App** and **Enable App** (SUPER only). A disabled app stays built in
and keeps its data, but its business logic, event subscribers and field checks (also the table
relation checks of its fields) do not run, the page parts and menu entries it added are left out or
greyed out, and its pages, reports, routines and functions are refused — also when other code
runs them (a report printed through Report Selections, a routine run from code). The base application cannot
be disabled; an app cannot be disabled while an enabled app depends on it, nor enabled while an app
it depends on is disabled. Every server reads the switch again within 30 seconds.

## 12. Developing an app against a local container

An app is developed against GoEasyERP in a local Docker container: the development container,
which builds the app into the server each time it is published. The GoEasyERP VS Code extension
publishes with F5; the steps below are what it does, and work by hand too.

**The development container** is the one-computer installation with the app builder and the
development endpoint (`docker-compose.dev.yml`, over `docker-compose.local.yml`):

```bash
docker compose -f docker-compose.local.yml -f docker-compose.dev.yml up -d
```

with a `.env` next to the two files holding `JWT_SECRET`, `POSTGRES_PASSWORD`,
`OPENERP_ENCRYPTION_KEY`, `SETUP_TOKEN` and `BUILDER_DB_PASSWORD` (long random texts),
`COMPOSE_PROFILES=apps` (the builder) and `GOEASYERP_PORT=8080`. It runs at
`http://localhost:8080`, for this computer only, with a demo company (`DEMO_DATA`, default
`SMALL`; empty for none), as a Compose project of its own (`goeasyerp-dev`: its own database, not
a trial installation's). Make the first user with the setup token (the login page, or
`POST /api/auth/init`).

**The development endpoint** exists only on a server started with `GOEASYERP_DEV_ENDPOINT=true`
(the development compose file sets it) and a database that does not look like production — every
company with customers is a demo company, and at most 10 users; otherwise the server logs why and
the routes do not exist. It answers this computer only (the container's network included);
`GOEASYERP_DEV_ENDPOINT_REMOTE=true` lets other computers publish too (a shared test server).
"This computer" is judged by the caller's address: loopback and private network addresses count,
because the developer's `localhost` reaches the container through Docker's network. So keep the
port published on `127.0.0.1` only, as the development compose file does — published on all
interfaces, other computers on the same network could reach the endpoint (with Docker Engine
before 28.0.0 even on `127.0.0.1`: use 28 or newer).
Log in as for the pages (`POST /api/auth/login`, the session cookie); a SUPER user publishes and
reads builds.

| Request | Does |
|---|---|
| `POST /api/dev/apps` | The app's package (a `.zip` of its folder, as for Upload App) as the body. Checked and audited as Upload App does; the same version may be published again (the package is replaced). Requests a build and answers `{build_no, app_id, name, version, sha256}`. An app the audit refuses: status 422 with `data.findings` (`rule`, `file`, `line`, `key`, `detail`). Refused while another build is requested or running. |
| `GET /api/dev/builds/<no>[?from=<byte>]` | The build: `status` (Requested, Running, Succeeded, Failed), `done`, `error_message`, `log` (from the byte `from`; `log_size` is where the next request starts), `running_build` and `live` — true once the server runs this build. |
| `DELETE /api/dev/apps/<app id>` | Unpublishes the app (Uninstall App) and requests the build without it. |
| `GET /api/version` | `{version, build}`: the base version and the build the server runs (0: none). |
| `GET /api/dev/schemas`, `GET /api/dev/schemas/<name>` | The JSON schemas of the YAML files (below); no login. |

A publish is: package → `POST /api/dev/apps` → read the build until `done` (a failed build's log
says why) → wait until `/api/version` names the build → open the browser. While a development
server is set up the server looks for a new build every 2 seconds (otherwise 30). Measured on a
workstation with 4 CPUs:

| The app's change | Built in | Why |
|---|---|---|
| The first publish in a new container | about 2 minutes | the build cache is empty |
| Its Go code, pages, menus or texts | about 6 s (live in about 15 s) | only the app's own packages compile |
| Its tables (a field, a new table) | about 20 s | the changed table's package and the code that uses the tables compile again |

The development container compiles with Go's own settings (`APP_BUILD_LOW_MEMORY=false` in its
`.env`, the default there): a table change compiles in about 19 s with a peak of 1.3 GB. An
installation's builder keeps the settings of a small server (two packages at a time,
`GOGC=25`): about 25 s and 1.2 GB for the same change — set `APP_BUILD_LOW_MEMORY=true` in the
development container's `.env` on a computer with little memory.

The generated table code is one package per table (`backend/generated/tables/internal/<table>/`),
so a table change compiles that table's package, not every table's code. An app keeps importing
`backend/generated/tables` (`gtables.Customer`, `gtables.RegisterCustomerLogic` …): that package
declares every table package's names again. An app cannot import the table packages themselves
(Go's `internal` rule).

Production never takes apps this way: a released version is installed with Install App or Upload
App (section 10).

**JSON schemas of the YAML files.** `backend/schemas/` has a JSON schema for each kind of file an
app has — `application.schema.json`, `table.schema.json` (also an app's `custom/tables`),
`page.schema.json` (`custom/pages`), `report-layout.schema.json` (`custom/reports`), `menu.schema.json`, `table-extension.schema.json`,
`page-extension.schema.json`, `menu-extension.schema.json`, `translations.schema.json` — made
from the Go types that read the files (`go run ./tools/schemagen`), so they know every key,
describe it with the base's own comments and mark a key nobody reads (a typo) as an error. The
GoEasyERP VS Code extension uses them; any editor with a YAML language server can too, with a
line at the top of the file naming the schema of the base version the app builds on (base
releases from 0.1.195 have them):

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/hansjlachmann/goeasyerp/v0.1.195/backend/schemas/page-extension.schema.json
```

**Code Coverage.** Which lines of business logic run while you work — the base's and your app's.
The development container builds every bundle as a coverage build (`APP_BUILD_COVERAGE=true` in
`docker-compose.dev.yml`; never in production: a coverage build counts every code block it runs).
A user who is SUPER in all companies opens Administration → Code Coverage → Record Code
Coverage, a window of its own, presses Start, does the work in the main window (posts a document, runs a routine) and presses
Stop. The main window then shows page 929 Code Coverage: one row per object that ran — a table
(its triggers), a routine, a report, a page (its triggers) — with its hits and the share of its
lines that ran; Lines (Alt+L) opens page 930 with every code line, those that did not run in red.
A file belongs to the object registered in it (`Register<Table>Logic`, `codeunits.Register`,
`reports.Register`, `pages.On…`, else the one object its package declares); everything else is
"(other business logic)". While a recording runs, the server answers other users' requests with
"… is recording Code Coverage" and the Job Queue waits, so the recording holds only your work.
Only one recording at a time; Start deletes the last one. It records only on a database that the
development endpoint accepts (no production data — or a production copy, below).

**A production copy.** To find out what goes wrong in production, load a copy of the production
database into the development container (`scripts/load-prod-copy.sh <dump>`; the extension's
Load Production Copy is coming) and record or debug there — production keeps its speed and nobody waits.
The copy's safety step (`api-server prepare-dev-copy`) puts every job On Hold, deactivates every
user but the SUPER users, revokes the API tokens and switches the AI agents and e-mail off; the
development endpoint and Code Coverage then accept the copy while that still holds. The container
must run production's base version (the copy is refused otherwise), and it builds the installed
apps again at their versions. Every page shows that it is a copy; it holds real data, so delete it
when you are done. docs/operations.md, "A production copy for development".

**Debugging.** Breakpoints in VS Code, in your app's code and in the base application's. The
launch configuration (`launch.json`) decides: `"debug": true` makes F5 publish a debug build,
which the development container runs under the debugger (Delve) and VS Code attaches to;
`"debug": false` (and Ctrl+F5, Run Without Debugging) publishes a normal build, started as
production starts it — faster to build and to run. Keep one configuration of each and pick it in
the Run and Debug list. `"breakOnError": true` (with `"debug": true`) stops where an error is
raised: Go has no exceptions, so the base passes every error it makes — every app error and
`system.Error` — through `foundation/debugbreak`, and the debugger stops there; the line that
raised it is the first frame of your code or the base's below `debugbreak` and `errors` in the
call stack, with its variables. An error that was not raised that way (a plain Go error) stops
where it reaches the user instead. Like the classic debugger it also stops for an error the code
raises and handles itself: continue (F5) goes on. You step from your app's code into the base's (triggers, routines,
`foundation/…`) and back, with the variables shown; the base's files come from the downloaded
base (Download Base: the release the container runs), the table code generated from the merged
definitions from the build itself (`GET /api/dev/builds/<no>/source`). A debug build has the
base's own code and your app's built without optimizations, so it runs slower than production
(the publish asks for it: `POST /api/dev/apps?debug=true`). `GOEASYERP_DEBUG=false` in the
container's `.env` allows no debug builds at all (`docker-compose.dev.yml`: `true`). While the program stands at a breakpoint the whole
server waits — the browser too. After each F5 the server starts the new build under a new
debugger and VS Code attaches again. A debugger that went away without detaching (VS Code
closed) can leave the server stopped at a breakpoint: `docker compose restart backend` starts it
again. The debugger's port (`GOEASYERP_DEBUG_PORT`, 2345) runs any code in the server: it is
published on 127.0.0.1 only, and only the development container has it — the server image has no
debugger, and production never builds for one. The development container needs **Docker Engine
28.0.0 or newer** (`docker version --format '{{.Server.Version}}'`): with an older one, other
computers on the same network could reach ports published on 127.0.0.1. Until Docker is updated,
set `GOEASYERP_DEBUG=false`. Do not attach the container to a network other machines are on
(macvlan, a routed bridge): its debugger listens inside the container's network.


## 13. RecordRef, FieldRef and RecordID

Code that must work with any table — copy, export or check the records of a table it is given
by number — uses a **RecordRef** (`backend/foundation/recref`): a record of a table chosen at run
time. Its **FieldRefs** read and set the fields by number. A **RecordID**
(`backend/foundation/recordid`) names one exact record, and a field of type RecordID stores it.

**RecordRef.** `recref.Open(db, dbType, company, tableID)` or `recref.OpenByName(…, name)` opens a
table; then the classic functions: `Number`, `Name`, `Caption`, `Get(recordID)`,
`GetByKey(values…)` (the key values in key order), `Init`, `SetFilter(fieldNo, expr)`,
`SetRange(fieldNo, from, to)`, `Reset`, `FindSet`/`Next`, `FindFirst`, `IsEmpty`, `Count`,
`Insert`/`Modify`/`Delete(runTrigger)` (refused: `TriggerError()`), `Rename(newKey…)`,
`RecordID()`, `FieldCount`, `FieldIndex(i)` (1-based, in field-number order), `Field(no)`,
`FieldByName(name)`, `FieldExists(no)`, `KeyFields()` (the key field numbers in key order) and
`Table()` (the record underneath). `Rename` outside a transaction runs in one of its own, so a
reference that cannot follow undoes it.

**FieldRef.** `Number`, `Name`, `Caption`, `Type`, `Length`, `Class` (`recref.Normal`,
`FlowField`, `FlowFilter`), `IsKey`, `OptionMembers`, `Relation` (the related table's number, 0
without one), `Value()`, `SetValue(v) error`, `Validate(v) error` (the field's checks and its
OnValidate trigger), `CalcField()`, `SetFilter(expr)`, `SetRange(from, to)`. A value has the
field's type or a plain Go value that is one — a `string` for a Code, Text, Date (ISO) or Decimal
field, an `int` for an Integer or Option field (an option also by its name); anything else is an
error, and nothing is set.

```go
// Summary (an example): the fields 1 and 2 of every record of a table,
// given by its number — e.g. the code and description of a setup table
func (c *SetupSummary) Summary(tableID int) ([]string, error) {
	ref, err := recref.Open(c.db, c.dbType, c.company, tableID)
	if err != nil {
		return nil, err
	}
	defer ref.Close()
	if !ref.FieldExists(1) || !ref.FieldExists(2) {
		return nil, fmt.Errorf("table %d has no fields 1 and 2", tableID)
	}
	var lines []string
	for found := ref.FindSet(); found; found = ref.Next() {
		lines = append(lines, fmt.Sprint(ref.Field(1).Value(), "  ", ref.Field(2).Value()))
	}
	return lines, nil
}
```

**RecordID.** `recordid.Format(rec)` is a record's RecordID, `RecordRef.RecordID()` the same.
Its text — `String()`, also what a RecordID field stores — is `<table id>:<v1>|<v2>|…`, one
canonical form per record: Purchase Header (38) invoice 1023 is `38:2|1023` (an option by its
number). A code is trimmed and upper case, a date `YYYY-MM-DD` (a closing date `C2026-12-31`), a
decimal its shortest exact form (`1.5`), a boolean `0`/`1`; `%`, `|` and `:` in a value are
percent-encoded. `recordid.Parse(text)` reads it back, `TableID()`, `KeyValues()` (the key values
as texts), `IsZero()` (blank), `Display(language)` for people: "Purchase Header: Invoice, 1023".
Never build one from `GetPrimaryKeyValue()`: it gives the first key field only.

**RecordID fields.** A table field with `type: RecordID` in its YAML is a text of 500 characters
with an index of its own; it cannot be a key field, FlowField or FlowFilter. When the record a
RecordID field names is renamed — `Rename`, or a changed key and `Modify` — the field gets the new
RecordID in the same transaction (a failure fails the rename); a temporary record's rename
changes nothing. A company table's record is updated in the RecordID fields of its company; a
global table's record in every company and in the global tables. A RecordID field in a global
table does not follow a company record's rename — a RecordID does not say which company the
record is in (tablegen warns). Not yet handled: posting (a document moved to the posted tables
with a new number). A RecordID field with `on_owner_delete: delete` takes its rows along when the
record it names is deleted with its triggers (`Delete(true)`; see §14).

RecordRef needs the database connection, which an app's code does not get (the app audit
refuses it): RecordRef and RecordID are for the base application's code for now.

## 14. Document Attachments

Any record can have files attached: PDF, JSON, XML, pictures, Office files, anything. They are
kept in table 1173 Document Attachment, one row per file, linked to the record by its RecordID
(§13). The file is stored exactly as uploaded, and is never decoded or re-encoded.

### Files in BLOB fields

A BLOB field (`type: "[]byte"`) says what it may hold:

```yaml
- name: content
  no: 10
  type: "[]byte"
  content: any         # picture (the default) or any
  max_size: 7000000    # bytes; content: any only (0 or missing: the request limit, 8 MB)
```

- `picture` is the behaviour pictures always had: PNG, JPEG and WebP only, decoded, re-encoded
  and scaled.
- `any` stores the bytes unchanged. The content type comes from the bytes: PDF by its signature,
  JSON and XML when they parse, otherwise standard sniffing. The file name is never used for the
  type. An empty file, or one above `max_size`, is refused.

### Turning on the Attachments part on a card

Add a section with `attachments: true` to the card's page YAML. No other code is needed:

```yaml
      - name: Attachments
        caption: Attachments
        attachments: true
```

The part lists the record's files with their name, size, who attached them and when. It has
Attach File, Download, Preview (PDF and pictures) and Delete. A new record must be saved first.
The base application has it on the customer, vendor and project cards, and on the sales and
purchase orders and invoices.

### What happens to the attachments of a record

- **Rename:** the record keeps its files. The RecordID rename cascade updates them.
- **Delete with triggers** (`Delete(true)`, the user's delete): the files are deleted in the same
  transaction. If that fails, the whole delete fails and is rolled back.
- **Delete without triggers** (`Delete(false)`, e.g. a posting deleting its document): the files
  stay until the posted documents carry them.
- **Temporary records:** never touch stored files.

### Permissions

The permissions on Document Attachment apply first. The record's table then decides as well:

- **List and download:** need read on the record's table.
- **Attach and delete:** need modify on it.

A user who may not see purchase invoices sees none of their files. The table API never writes
the table (it is `posted`), only its Description, and never serves the content (`sensitive`).
Page 1173 Document Attachments (Administration) shows only the files of tables the user may
read.

### API endpoints

The endpoints work with the session cookie and with API tokens (`docs/operations.md`,
"Integration users and API tokens").

| Request | What it does |
| --- | --- |
| `POST /api/attachments` | multipart `record_id`, `description`, `file`. The new entry, with `entry_no`, `file_hash` (SHA-256) and `content_type`. |
| `GET /api/attachments?record_id=23:V10000` | The record's attachments, metadata only. `?table=Vendor&key=V10000` finds the record by table and key. |
| `GET /api/attachments/:entry_no/download` | The file. |
| `GET /api/attachments/:entry_no/preview` | A PDF or PNG/JPEG/WebP shown in the browser. Other types: 415. |
| `DELETE /api/attachments/:entry_no` | Deletes the attachment. |
| `POST /api/attachments/:entry_no/link` | `{"record_id": "38:2|1023"}`. The same file on another record too, e.g. the purchase invoice made from an incoming document. |

The same file (by its hash) may be attached to several records, but only once to the same
record.

```sh
curl -H "Authorization: Bearer $GOEASYERP_TOKEN" \
     -F record_id=23:V10000 -F description="Signed terms" -F file=@terms.pdf \
     https://erp.example.com/api/attachments
curl -H "Authorization: Bearer $GOEASYERP_TOKEN" -OJ \
     https://erp.example.com/api/attachments/12/download
```

### Download security

These rules are never weakened:

- A download is always `Content-Disposition: attachment` with the name as
  `filename*=UTF-8''…`, plus `X-Content-Type-Options: nosniff`.
- HTML, SVG, XML and script types are sent as `application/octet-stream`, so a browser never
  shows them as a page of the site.
- Only PDF and PNG/JPEG/WebP have a preview. It is sent `inline` with
  `Content-Security-Policy: sandbox`.

A page action can fetch such a file for its selected row with
`file_url: /api/attachments/{entry_no}/download`, plus `file_preview: true` to show it instead of
saving it. The path must be under `/api/`.
