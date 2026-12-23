package middleware

import (
	"database/sql"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
)

// A tab company the user may not enter is a security event
func TestTabCompanyRefusedIsASecurityEvent(t *testing.T) {
	events := captureEvents(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE "Company" (name TEXT PRIMARY KEY); INSERT INTO "Company" VALUES ('alpha'), ('secret')`); err != nil {
		t.Fatal(err)
	}
	config := JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	cache := NewSessionCache()
	defer cache.Stop()
	app := fiber.New()
	app.Use(AuthMiddleware(config, db, database.DBTypeSQLite, cache, nil, func(_, company string) bool { return company != "secret" }, nil))
	app.Get("/", func(c *fiber.Ctx) error { return c.SendString("ok") })
	token, err := testToken(config, "HANS", "Hans", "alpha", "en-US", "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Cookie", config.CookieName+"="+token)
	req.Header.Set(TabCompanyHeader, "secret")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusConflict {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var found bool
	for _, e := range events() {
		found = found || e.Kind == securitylog.CompanyRefused && e.UserID == "HANS" && e.Company == "secret"
	}
	if !found {
		t.Errorf("no Company Refused event: %+v", events())
	}
}
