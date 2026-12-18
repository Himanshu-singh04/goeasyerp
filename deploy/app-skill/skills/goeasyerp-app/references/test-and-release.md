# Tests, checks, publishing, releasing

## Tests

Ordinary Go tests next to the code. `apptest.New` gives each test a company of its own in a
SQLite file: no server, container or C compiler.

```go example/loyalty_test.go
	c := apptest.New(t, apptest.App(appID, Register))
	tier := insertTier(t, c, "SILVER", 100)
	cust := insertCustomer(t, c, "C1", 0)
	err := cust.Validate("lx_tier_code", types.Code("SILVER"))
	if err != nil {
		t.Fatal(err)
	}
```

- `appID` is the id in `application.yaml`. A test that does not name the app runs with it
  disabled, which is how to test that.
- `apptest.Demo("SMALL")` fills the company with customers, items and posted documents, made
  with the app installed (the first test takes some seconds).
- `apptest.Today(date)` fixes the date. Set it in every test that uses dates or the demo data, so
  that the result does not depend on the day.
- The company is a record source: `gtables.NewCustomer(c)`.
- Run a report with
  `reports.Execute(id, c.GetDB(), c.GetCompany(), c.GetDBType(), reports.RunOptions{Options: …})`
  and check `result.Message` and the records. Test files are not audited.
- Print a report with `c.PrintReport(id, reports.RunOptions{…})`: it checks the layout and gives the
  paper. `paper.Printed("1,440")` tells whether a text is on it, `paper.Cut()` lists what did not
  fit. Check that list: nobody sees a cut amount in a passing build. Look at the PDF too when you
  can (`paper.PDF`).
- Run a routine with `c.RunRoutine(id, record)` as a page does (`nil`: from the menu), or with
  `c.RunJob(id, "parameter")` as the Job Queue does; the message is `result.Dialog.Message`.
- Run a page's triggers with `c.OnAfterGetRecord(pageID, rec)` (then `Values()`, `States()`),
  `c.OnNewRecord(pageID, rec, above)` and `c.OnOpenPage(pageID, params)` (then `Filters()`).
- **Posting needs a transaction** (below): called on the company itself it waits forever for the
  test's one database connection.
- Nobody answers dialogs in a test: `RequestInput` returns nil and `Confirm` false. Put the work
  into a function of its own and test that.
- From 0.1.231 the base's messages are there in tests as the user sees them (English), and its
  printed reports print. Before that the base's messages appear as their keys
  (`errors.ERR_FIELD_ERROR`): with a lower `min_version`, test that an error came, not its wording.
- No `t.Parallel()`.

```go example/loyalty_test.go
	tx, err := ftables.BeginTransaction(c.DB())
	if err != nil {
		t.Fatal(err)
	}
	src := ftables.DBSource(tx, c.GetCompany(), c.GetDBType())
	salesHeader := gtables.NewSalesHeader(src)
	err = salesHeader.GetOrError(map[string]any{"document_type": documentType, "no": no})
	if err == nil {
		err = salesposting.NewSalesPost(src).Run(salesHeader)
	}
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
```

Test the rule and the case it refuses. Change the rule once to see the test fail.

## The checks

The app compiles only merged with the base, so `go build` or `go test` in the app's folder alone
fails with missing packages or fields. That is expected; do not "fix" `go.mod`.

In VS Code with the GoEasyERP extension: **Compile** and **Run Tests**. By hand, in a **throwaway
copy** of the base at the app's base version (the merge replaces its definitions), with `$APP` the
app's folder as an absolute path:

```bash
go run ./cmd/app-audit "$APP"
go run ./tools/extmerge --check-texts --core backend/definitions --translations translations --extensions "$APP"
go run ./tools/extmerge --core backend/definitions --extensions "$APP" --output merged \
  --translations translations --translations-output merged-translations --go-root .
rm -r backend/definitions translations
mv merged backend/definitions && mv merged-translations translations
go generate ./backend/generated/tables
go run ./cmd/app-audit -typecheck "$APP"
go build ./...
go test ./backend/api/handlers ./backend/business-logic/apps ./backend/foundation/apps ./cmd/api-server
(cd "$APP" && GOWORK="$OLDPWD/go.work" CGO_ENABLED=0 go test ./... && gofmt -l .)
```

The base tests check the app's pages, menus, captions, shortcuts and numbers. For the next
round start from a fresh copy. The template's CI workflow runs the same steps on every push.

| Message | Cause |
|---------|-------|
| `go generate` or the merge names a number | outside the series, or used already |
| the merge names a page, section, field or menu | the `after:`/`in:`/`extends` name is not the base's |
| `rec.Lx_… undefined` | not merged and generated, or the field name is misspelled |
| REFUSED [import] / [name] | see "What an app may not use" in business-logic.md |
| REFUSED [api] / [record-source] / [go-statement] | the type check: see "What an app may not use" in business-logic.md |
| the build fails with "the program does not start" | the app panics while the server starts (its `Register`, a registration outside it, a number taken): the panic is in the build log above |
| a test hangs | a posting, or code that writes inside a `FindSet` loop, outside a transaction |
| the server stops at start naming a method | a trigger name the table does not have |

## Trying it

F5 in VS Code publishes the app to the developer's local development container
(`EXTENSIONS.md` §12). Publishing, tagging and installing are the user's decisions: do them only
when asked, and never against a production server.

## Releasing

1. Raise `version` in `application.yaml`, and the changelog if there is one. When the app needs a
   newer base, raise `min_version` together with `BASE_VERSION` in the CI workflow.
2. Commit, let CI pass, then tag `v<version>` and push the tag.
3. Never move a released tag: installations are pinned to its commit. Release a new version.
