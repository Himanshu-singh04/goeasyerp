package handlers

import (
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted/fortests"
)

// A setup table's single record is made when a user reads the table — as that user: a
// protected setup table's own check decides (SUPER in all companies for SMTP Setup), and the
// development copy's marker is never made by reading it (it would change whether the
// development endpoint is allowed)
func TestSetupRecordOfProtectedTables(t *testing.T) {
	fortests.Strict(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, create := range []func() error{
		func() error { return (&gtables.SMTPSetup{}).CreateTableWithDBType(db, "", database.DBTypeSQLite) },
		func() error { return (&gtables.DevelopmentCopy{}).CreateTableWithDBType(db, "", database.DBTypeSQLite) },
		func() error { return (&gtables.UserMember{}).CreateTableWithDBType(db, "", database.DBTypeSQLite) },
	} {
		if err := create(); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES ('ADMIN', 'SUPER', '')`)
	if err != nil {
		t.Fatal(err)
	}
	h := NewTablesHandler(db)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		user := c.Get("X-Test-User")
		access := &session.Session{UserID: user, IsSuper: true, HasRoles: true, Company: "TEST", Language: "en-US"}
		c.Locals("session", access)
		fcodeunits.SetCurrentContext(user, user, "TEST", "en-US")
		fcodeunits.SetCurrentAccess(access)
		defer fcodeunits.ClearCurrentContext()
		return c.Next()
	})
	app.Get("/api/tables/:table/list", h.ListRecords)
	count := func(table string) int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM "` + table + `"`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	read := func(user, table string) {
		req := httptest.NewRequest("GET", "/api/tables/"+table+"/list", nil)
		req.Header.Set("X-Test-User", user)
		if _, err := app.Test(req, -1); err != nil {
			t.Fatal(err)
		}
	}

	// a user who is SUPER in one company only (the session says SUPER) reads them: nothing made
	read("ANNA", "SMTP_Setup")
	read("ANNA", "Development_Copy")
	if n := count("SMTP_Setup"); n != 0 {
		t.Errorf("SMTP Setup: a user who may not write it made its record (%d)", n)
	}
	if n := count("Development_Copy"); n != 0 {
		t.Errorf("Development Copy: reading made the marker (%d)", n)
	}
	// SUPER in all companies: SMTP Setup gets its record, the marker still none
	read("ADMIN", "SMTP_Setup")
	read("ADMIN", "Development_Copy")
	if n := count("SMTP_Setup"); n != 1 {
		t.Errorf("SMTP Setup: SUPER's read did not make the record (%d)", n)
	}
	if n := count("Development_Copy"); n != 0 {
		t.Errorf("Development Copy: SUPER's read made the marker (%d)", n)
	}
}
