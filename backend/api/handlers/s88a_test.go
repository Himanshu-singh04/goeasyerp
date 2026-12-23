package handlers

import (
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A new company is a security event, made through the Company record
func TestCreateCompanyIsASecurityEvent(t *testing.T) {
	events := captureSecurityEvents(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := (&gtables.Company{}).CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	h := NewAuthHandlerWithDBType(db, database.DBTypeSQLite)
	sess := &session.Session{UserID: "ADMIN", Language: "en-US"}
	sess.SetPermissions(true, true, nil)
	app := fiber.New()
	app.Use(func(ctx *fiber.Ctx) error {
		ctx.Locals("session", sess)
		return ctx.Next()
	})
	app.Post("/api/auth/companies", h.CreateCompany)
	for _, want := range []int{200, 409} {
		req := httptest.NewRequest("POST", "/api/auth/companies", strings.NewReader(`{"name":"delta","display_name":"Delta"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Errorf("create: %d, want %d", resp.StatusCode, want)
		}
	}
	var created int
	for _, e := range events() {
		if e.Kind == securitylog.Administration && e.UserID == "ADMIN" && e.Company == "delta" && strings.Contains(e.Details, "company created") {
			created++
		}
	}
	if created != 1 {
		t.Errorf("%d company created events, want 1: %+v", created, events())
	}
}

// The company switch tells nobody without a login whether a company exists
func TestSetCompanyNeedsALoginFirst(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "Company" (name TEXT PRIMARY KEY); INSERT INTO "Company" VALUES ('alpha')`); err != nil {
		t.Fatal(err)
	}
	h := NewAuthHandlerWithDBType(db, database.DBTypeSQLite)
	for _, sess := range []*session.Session{nil, {Language: "en-US"}} {
		app := fiber.New()
		app.Use(func(ctx *fiber.Ctx) error {
			if sess != nil {
				ctx.Locals("session", sess)
			}
			return ctx.Next()
		})
		app.Post("/company", h.SetCompany)
		for _, name := range []string{"alpha", "nosuch"} {
			req := httptest.NewRequest("POST", "/company", strings.NewReader(`{"company":"`+name+`"}`))
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != fiber.StatusUnauthorized {
				t.Errorf("session %v, company %s: %d, want 401", sess != nil, name, resp.StatusCode)
			}
		}
	}
}

// A login whose password is right but whose company is still to be chosen, or does not exist,
// leaves an event
func TestLoginEventsBeforeTheCompany(t *testing.T) {
	events := captureSecurityEvents(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	sqlite := database.DBTypeSQLite
	if _, err := db.Exec(`CREATE TABLE "Company" (name TEXT PRIMARY KEY, display_name TEXT);
		INSERT INTO "Company" VALUES ('alpha', ''), ('beta', '')`); err != nil {
		t.Fatal(err)
	}
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	if err := (&gtables.UserMember{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	var user gtables.User
	user.InitWithDBType(db, "", sqlite)
	user.User_id = types.NewCode("MANY")
	user.Active = true
	if err := tables.SetPassword(&user, "long-secret-1"); err != nil {
		t.Fatal(err)
	}
	if !user.Insert(false) {
		t.Fatal(user.TriggerError())
	}
	if _, err := db.Exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES ('MANY', 'READER', 'alpha'), ('MANY', 'READER', 'beta')`); err != nil {
		t.Fatal(err)
	}
	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	h := NewAuthHandlerFull(db, sqlite, nil, config, middleware.NewSessionCache())
	app := fiber.New()
	app.Post("/login", h.Login)
	t.Cleanup(func() { logins = newLoginGuard() })
	for _, company := range []string{"", "nosuch"} {
		req := httptest.NewRequest("POST", "/login", strings.NewReader(`{"user_id":"MANY","password":"long-secret-1","company":"`+company+`"}`))
		req.Header.Set("Content-Type", "application/json")
		if _, err := app.Test(req, 5000); err != nil {
			t.Fatal(err)
		}
	}
	var notChosen, notFound bool
	for _, e := range events() {
		notChosen = notChosen || e.Kind == securitylog.Login && e.UserID == "MANY" && strings.Contains(e.Details, "company not chosen")
		notFound = notFound || e.Kind == securitylog.CompanyRefused && e.UserID == "MANY" && e.Company == "nosuch"
	}
	if !notChosen || !notFound {
		t.Errorf("not chosen %v, not found %v: %+v", notChosen, notFound, events())
	}
}

// The export event: the mode, the first keys or the query, each part cut by itself
func TestExportDetails(t *testing.T) {
	app := fiber.New()
	var got []string
	app.Get("/", func(c *fiber.Ctx) error {
		keys := []string{strings.Repeat("K", 50), "B", "C", "D", "E", "F", "G"}
		got = append(got, exportDetails(c, "Customer", 22, "csv", 7, false, keys), exportDetails(c, "Customer", 22, "csv", 9, true, nil))
		return nil
	})
	if _, err := app.Test(httptest.NewRequest("GET", "/?filters="+strings.Repeat("x", 300)+"&search=%22a%20b%22", nil)); err != nil {
		t.Fatal(err)
	}
	keys, query := got[0], got[1]
	if !strings.Contains(keys, "mode=keys") || !strings.Contains(keys, "…\"") || !strings.HasSuffix(keys, `"E"+2`) || strings.Contains(keys, "filters=") {
		t.Errorf("keys: %s", keys)
	}
	if !strings.Contains(query, "mode=query") || !strings.Contains(query, `search="\"a b\""`) || len(query) > 250 {
		t.Errorf("query (%d): %s", len(query), query)
	}
}

// A write the user may not make is answered 403, other trigger errors 400
func TestRefusalStatus(t *testing.T) {
	if got := refusalStatus(apperrors.ProtectedTable("SMTP_Setup")); got != 403 {
		t.Errorf("protected table: %d", got)
	}
	if got := refusalStatus(apperrors.CompanySuperOnly()); got != 403 {
		t.Errorf("SUPER only: %d", got)
	}
	if got := refusalStatus(apperrors.InvalidRequestBody()); got != 400 {
		t.Errorf("another error: %d", got)
	}
}
