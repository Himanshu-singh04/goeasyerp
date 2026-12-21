package middleware

import (
	"database/sql"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	_ "github.com/mattn/go-sqlite3"
)

// sessionApp serves "/" with the request's session company ("-" without a session) and keeps
// the request's StillValid check
func sessionApp(t *testing.T, access func(userID, company string) bool, userCheck UserCheck) (*fiber.App, JWTConfig, *func() bool) {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "Company" (name TEXT PRIMARY KEY); INSERT INTO "Company" VALUES ('alpha'), ('secret')`); err != nil {
		t.Fatal(err)
	}
	config := JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	cache := NewSessionCache()
	t.Cleanup(cache.Stop)
	cache.SetUserCheck(userCheck)
	stillValid := func() bool { return true }
	app := fiber.New()
	app.Use(AuthMiddleware(config, db, database.DBTypeSQLite, cache, nil, access, nil))
	app.Get("/", func(c *fiber.Ctx) error {
		stillValid = StillValid(c)
		if sess, _ := c.Locals("session").(*session.Session); sess != nil {
			return c.SendString(sess.GetCompany())
		}
		return c.SendString("-")
	})
	return app, config, &stillValid
}

func sessionCompany(t *testing.T, app *fiber.App, config JWTConfig, userID, company string) string {
	t.Helper()
	token, err := testToken(config, userID, userID, company, "en-US", "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Cookie", config.CookieName+"="+token)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 64)
	n, _ := resp.Body.Read(body)
	return string(body[:n])
}

// A token whose own company the user no longer has roles in gives no session, as a tab naming
// that company is refused
func TestTokenCompanyWithoutAccess(t *testing.T) {
	access := func(userID, company string) bool { return company != "secret" }
	app, config, _ := sessionApp(t, access, nil)
	if got := sessionCompany(t, app, config, "HANS", "alpha"); got != "alpha" {
		t.Errorf("a company the user works in: session %q, want alpha", got)
	}
	if got := sessionCompany(t, app, config, "HANS", "secret"); got != "-" {
		t.Errorf("a company the user has no roles in: session %q, want none", got)
	}
}

// An API Only or AI agent user works without a browser: a cookie of such a user — also one
// issued before the user became one — gives no session, while the agent engine's check of the
// user still holds
func TestBrowserTokenOfAUserWithoutBrowser(t *testing.T) {
	browser := atomic.Bool{}
	browser.Store(true)
	check := func(string) (time.Time, bool, bool) { return time.Time{}, browser.Load(), true }
	app, config, _ := sessionApp(t, nil, check)
	if got := sessionCompany(t, app, config, "HANS", "alpha"); got != "alpha" {
		t.Fatalf("a person's cookie: session %q, want alpha", got)
	}
	browser.Store(false)
	cache := NewSessionCache()
	defer cache.Stop()
	cache.SetUserCheck(check)
	if _, ok := cache.Check("HANS", time.Now()); ok {
		t.Error("the cookie of an API Only user is accepted")
	}
	if !cache.active("HANS") {
		t.Error("the agent engine's user check refuses an active AI agent user")
	}
}

// A long request (a job's event stream) checks again that its session has not ended
func TestStillValidFollowsTheUser(t *testing.T) {
	active := atomic.Bool{}
	active.Store(true)
	check := func(string) (time.Time, bool, bool) { return time.Time{}, true, active.Load() }
	app, config, stillValid := sessionApp(t, nil, check)
	if got := sessionCompany(t, app, config, "HANS", "alpha"); got != "alpha" {
		t.Fatalf("session %q, want alpha", got)
	}
	if !(*stillValid)() {
		t.Fatal("a good session is not still valid")
	}
	active.Store(false) // deactivated while the stream is open
	if (*stillValid)() {
		t.Error("the session of a deactivated user is still valid")
	}
}

// Cache entries are keyed by their parts: a user ID and company that join to the same text as
// another pair are different entries
func TestCacheKeysDoNotCollide(t *testing.T) {
	cache := NewSessionCache()
	defer cache.Stop()
	sess := session.NewSession(nil, "B:C", nil)
	sess.SetUser("A", "A", "en-US", "")
	cache.Set(sess, time.Hour, cache.StartCheck())
	if cache.entry(cacheKey{userID: "A:B", company: "C"}) != nil {
		t.Error("user A:B in company C finds the session of user A in company B:C")
	}
	if cache.entry(cacheKey{userID: "A", company: "B:C"}) == nil {
		t.Error("the session is not cached under its own key")
	}
}
