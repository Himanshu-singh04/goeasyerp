package handlers

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A braked user ID admits one attempt per delay, also when many arrive at once from new
// addresses: the attempt is reserved as it is admitted, before its password is checked
func TestLoginBrakeReservesTheAttempt(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := range loginBrakeAfter + 1 {
		g.failed("KARI", fmt.Sprintf("198.51.100.%d", i))
	}
	if !g.locked("KARI", "203.0.113.1") {
		t.Fatal("the user ID is not braked after its failures")
	}
	now = now.Add(loginBrakeMax) // the delay is over
	if g.locked("KARI", "203.0.113.1") {
		t.Fatal("an attempt after the delay is refused")
	}
	// a second attempt arrives while the first one's password is still being checked
	if !g.locked("KARI", "203.0.113.2") {
		t.Error("a second attempt is admitted before the first one's failure is counted")
	}
	g.succeeded("KARI", "203.0.113.1")
	if g.locked("KARI", "203.0.113.2") {
		t.Error("the brake stays after a successful login")
	}
}

// The current password of a user is checked once at a time: parallel guesses with a copied
// session would each be checked before the first failure is counted
func TestChangePasswordOneCheckAtATime(t *testing.T) {
	db, h := passwordChangeSetup(t)
	app := fiber.New()
	app.Post("/api/auth/password", func(c *fiber.Ctx) error {
		c.Locals("session", &session.Session{UserID: "KARI", Company: "alpha", Language: "en-US"})
		return c.Next()
	}, h.ChangePassword)
	change := func() int {
		body := `{"current_password":"wrong-password","new_password":"brand-new-secret"}`
		req := httptest.NewRequest("POST", "/api/auth/password", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	key := passwordChangeKey("KARI")
	if !logins.begin(key) { // another request is checking the password
		t.Fatal("begin refused with no check running")
	}
	if status := change(); status != fiber.StatusTooManyRequests {
		t.Errorf("a guess while another is checked: %d, want 429", status)
	}
	logins.end(key)
	if status := change(); status != fiber.StatusBadRequest {
		t.Errorf("a wrong password after the other check: %d, want 400", status)
	}
	_ = db
}

// The new password is written only over the hash that was checked: a password an
// administrator set (or a deactivation) while the current one was checked stays
func TestChangePasswordKeepsAResetMeanwhile(t *testing.T) {
	db, h := passwordChangeSetup(t)
	read := func() *gtables.User {
		u := &gtables.User{}
		u.InitWithDBType(db, "", database.DBTypeSQLite)
		if !u.Get("KARI") {
			t.Fatal("KARI not found")
		}
		return u
	}
	checked := read().Password_hash
	// the administrator's reset, committed while the user's current password was checked
	reset := read()
	if err := tables.SetPassword(reset, "set-by-admin-1"); err != nil {
		t.Fatal(err)
	}
	if !reset.Modify(false) {
		t.Fatal(reset.TriggerError())
	}
	var user gtables.User
	saved, _, appErr := h.savePassword("KARI", checked, types.NewText("$2a$10$the-users-new-hash"), &user)
	if appErr != nil {
		t.Fatal(appErr)
	}
	if saved {
		t.Error("the user's new password was written over the administrator's reset")
	}
	if read().Password_hash != reset.Password_hash {
		t.Error("the administrator's password is gone")
	}
	// with the hash as checked, the password is saved and the sessions end
	before := read()
	saved, _, appErr = h.savePassword("KARI", before.Password_hash, types.NewText("$2a$10$the-users-new-hash"), &user)
	if appErr != nil || !saved {
		t.Fatalf("the password was not saved: %v", appErr)
	}
	after := read()
	if after.Password_hash != "$2a$10$the-users-new-hash" || !after.Sessions_valid_from.After(before.Sessions_valid_from) {
		t.Error("the saved password did not end the sessions issued before")
	}
}

func passwordChangeSetup(t *testing.T) (*sql.DB, *AuthHandler) {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	sqlite := database.DBTypeSQLite
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	kari := &gtables.User{}
	kari.InitWithDBType(db, "", sqlite)
	kari.User_id = types.NewCode("KARI")
	kari.Active = true
	if err := tables.SetPassword(kari, "long-secret-1"); err != nil {
		t.Fatal(err)
	}
	if !kari.Insert(true) {
		t.Fatal(kari.TriggerError())
	}
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })
	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	return db, &AuthHandler{db: db, dbType: sqlite, jwtConfig: config, sessionCache: middleware.NewSessionCache()}
}
