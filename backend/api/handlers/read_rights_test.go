package handlers

import (
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// The menu names the installation's modules and apps: never without a login
func TestMenuNeedsLogin(t *testing.T) {
	app := fiber.New()
	app.Get("/api/menu", NewPagesHandler().GetMenu)
	resp, err := app.Test(httptest.NewRequest("GET", "/api/menu", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Errorf("menu without a session: %d, want 401", resp.StatusCode)
	}
}

// Copy and bulk delete with explicit keys keep a table's row restriction, as the list does: a
// row the user may not see is not found
func TestKeysKeepTheRowRestriction(t *testing.T) {
	RestrictRows(gtables.CustomerTableName, func(sess *session.Session) (string, []any, bool) {
		return "no", []any{"C1"}, true
	})
	t.Cleanup(func() { RestrictRows(gtables.CustomerTableName, nil) })
	app := newTablesTestApp(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, no := range []string{"C1", "C2"} {
		c := gtables.NewCustomer(ftables.DBSource(db, "TEST", database.DBTypeSQLite))
		c.No = types.NewCode(no)
		if !c.Insert(false) {
			t.Fatal(c.TriggerError())
		}
	}
	if status, out := sendJSON(t, app, "POST", "/api/tables/Customer/copy", `{"keys":["C1"]}`); status != 200 {
		t.Errorf("copy of a row the user sees: %d %v", status, out)
	}
	if status, _ := sendJSON(t, app, "POST", "/api/tables/Customer/copy", `{"keys":["C2"]}`); status != 404 {
		t.Errorf("copy of a hidden row: %d, want 404", status)
	}
	if status, _ := sendJSON(t, app, "DELETE", "/api/tables/Customer/delete-many", `{"keys":["C2"]}`); status != 404 {
		t.Errorf("delete of a hidden row: %d, want 404", status)
	}
	c2 := gtables.NewCustomer(ftables.DBSource(db, "TEST", database.DBTypeSQLite))
	if !c2.Get(types.NewCode("C2")) {
		t.Error("the hidden row was deleted")
	}
	_, out := sendJSON(t, app, "GET", "/api/tables/Customer/list", "")
	records, _ := out["data"].(map[string]interface{})["records"].([]interface{})
	if len(records) != 1 {
		t.Errorf("list: %d records, want the one the user sees", len(records))
	}
}

// The global logs that name a company (change log, bulk deletes, security events) show a user
// the rows of the session's company; every row only to a user with the right in all companies
func TestLogsShowTheSessionsCompany(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, tbl := range []interface {
		CreateTableWithDBType(database.Executor, string, database.DBType) error
	}{&gtables.UserMember{}, &gtables.Permission{}} {
		if err := tbl.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES
		('LOCAL', 'SUPER', 'alpha'), ('ADMIN', 'SUPER', ''), ('AUDIT', 'AUDITOR', ''), ('CLERK', 'AUDITOR', 'alpha')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "Permission" (role_id, table_name, can_read, can_insert, can_modify, can_delete, can_execute) VALUES ('AUDITOR', 'CHANGE_LOG_ENTRY', true, false, false, false, false)`); err != nil {
		t.Fatal(err)
	}
	as := func(user string, oneCompany bool) *session.Session {
		return &session.Session{DB: database.WrapConnection(db, database.DBTypeSQLite), UserID: user, Company: "alpha",
			HasRoles: true, OneCompany: oneCompany}
	}
	for _, tc := range []struct {
		user       string
		oneCompany bool
		restricted bool
	}{{"LOCAL", false, true}, {"CLERK", false, true}, {"ADMIN", false, false}, {"AUDIT", false, false}, {"ADMIN", true, true}} {
		field, allowed, restricted := rowRestriction(gtables.ChangeLogEntryTableName, as(tc.user, tc.oneCompany))
		if restricted != tc.restricted {
			t.Errorf("%s (one company %v): restricted %v, want %v", tc.user, tc.oneCompany, restricted, tc.restricted)
		}
		if restricted && (field != "company" || len(allowed) != 1 || allowed[0] != "alpha") {
			t.Errorf("%s: %q %v, want company alpha", tc.user, field, allowed)
		}
	}
	for _, table := range []string{gtables.BulkDeleteLogTableName, gtables.SecurityEventTableName} {
		if _, _, restricted := rowRestriction(table, as("LOCAL", false)); !restricted {
			t.Errorf("%s not restricted for a SUPER of one company", table)
		}
	}
	// a single record: of the session's company, or of another
	entry := &gtables.ChangeLogEntry{Company: types.NewText("alpha")}
	if !rowAllowed(entry, gtables.ChangeLogEntryTableName, as("LOCAL", false)) {
		t.Error("an entry of the session's company hidden")
	}
	entry.Company = types.NewText("beta")
	if rowAllowed(entry, gtables.ChangeLogEntryTableName, as("LOCAL", false)) {
		t.Error("an entry of another company shown to a SUPER of one company")
	}
	if !rowAllowed(entry, gtables.ChangeLogEntryTableName, as("ADMIN", false)) {
		t.Error("an entry of another company hidden from a SUPER of all companies")
	}
}

// A scheduled report's PDF is never served as a field: Show Printout checks the report
func TestPrintoutIsNotAField(t *testing.T) {
	if _, ok := blobField(&gtables.JobQueueEntry{}, "printout"); ok {
		t.Error("the BLOB route serves a scheduled report's printout")
	}
	entry := &gtables.JobQueueEntry{Printout: []byte("%PDF-1.7"), Printout_file_name: types.NewText("x.pdf")}
	if _, sent := ftables.PublicMap(entry)["printout"]; sent {
		t.Error("the printout is sent with the record")
	}
}
