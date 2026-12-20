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
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// guardBytes: the size of the keys the guard holds
func guardBytes(g *loginGuard) int {
	n := 0
	for key := range g.failures {
		n += len(key)
	}
	for key := range g.brakes {
		n += len(key)
	}
	return n
}

// A typed user ID of any length takes a small, fixed place, and still counts as itself
func TestLoginGuardKeepsShortKeys(t *testing.T) {
	g := newLoginGuard()
	long := strings.Repeat("x", 1<<20)
	for range loginMaxFailures {
		g.failed(long+"a", "203.0.113.7")
	}
	if n := guardBytes(g); n > 1000 {
		t.Errorf("the guard keeps %d bytes of keys for one long user ID", n)
	}
	if !g.locked(strings.ToUpper(long)+"A", "203.0.113.7") {
		t.Error("the failures of a long user ID do not lock it")
	}
	if g.locked(long+"b", "203.0.113.7") {
		t.Error("another long user ID is locked too")
	}
}

// Entries past their time go without waiting for a full map
func TestLoginGuardDropsExpiredEntries(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := range 100 {
		g.failed(fmt.Sprintf("U%d", i), "203.0.113.7")
	}
	now = now.Add(loginFailureWindow + loginLockout + time.Minute)
	g.failed("KARI", "203.0.113.7")
	if len(g.failures) != 1 || len(g.brakes) != 1 {
		t.Errorf("%d failures and %d brakes are kept, want 1 and 1", len(g.failures), len(g.brakes))
	}
}

// A full guard goes on counting: the address is locked and the user ID braked as always
func TestLoginGuardCountsWhenFull(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := range loginGuardMaxEntries {
		g.failed(fmt.Sprintf("MADEUP%d", i), fmt.Sprintf("198.51.%d.%d", i/250, i%250))
	}
	for range loginMaxFailures {
		g.failed("ADMIN", "203.0.113.7")
	}
	if !g.locked("ADMIN", "203.0.113.7") {
		t.Error("a full guard does not lock the guessing address")
	}
	g.failed("ADMIN", "203.0.113.8")
	if !g.locked("ADMIN", "203.0.113.9") {
		t.Error("a full guard does not brake the user ID")
	}
	if len(g.failures) > loginGuardMaxEntries || len(g.brakes) > loginGuardMaxEntries {
		t.Errorf("the guard holds %d failures and %d brakes", len(g.failures), len(g.brakes))
	}
}

// Wrong setup tokens lock the address they come from, never the installer's
func TestSetupTokenGuessesDoNotStopTheInstaller(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	if err := (&gtables.UserMember{}).CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })
	SetSetupToken("the-setup-token")
	t.Cleanup(func() { SetSetupToken("") })
	app := fiber.New(fiber.Config{ProxyHeader: "X-Test-Address"})
	app.Post("/api/auth/init", NewAuthHandlerWithDBType(db, database.DBTypeSQLite).CreateInitialUser)
	post := func(address, token string) int {
		req := httptest.NewRequest("POST", "/api/auth/init",
			strings.NewReader(`{"user_id":"ADMIN","user_name":"Admin","password":"first-secret-1","setup_token":"`+token+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Address", address)
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	for i := range 2 * (loginMaxFailures - 1) {
		post(fmt.Sprintf("203.0.113.%d", i%2), "guess")
	}
	if got := post("198.51.100.20", "the-setup-token"); got != 200 {
		t.Errorf("the right setup token from another address: %d, want 200", got)
	}
}

// passwordChanger: KARI, logged in, changes the password from the test client's address
func passwordChanger(t *testing.T) func(current, next string) int {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	kari := gtables.NewUser(ftables.DBSource(db, "", database.DBTypeSQLite))
	kari.User_id = types.NewCode("KARI")
	kari.Active = true
	if err := tables.SetPassword(kari, "long-secret-1"); err != nil {
		t.Fatal(err)
	}
	if err := kari.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	h := &AuthHandler{db: db, dbType: database.DBTypeSQLite, jwtConfig: config, sessionCache: middleware.NewSessionCache()}
	app := fiber.New()
	app.Post("/api/auth/password", func(c *fiber.Ctx) error {
		c.Locals("session", &session.Session{UserID: "KARI", Company: "alpha", Language: "en-US"})
		return c.Next()
	}, h.ChangePassword)
	return func(current, next string) int {
		req := httptest.NewRequest("POST", "/api/auth/password",
			strings.NewReader(`{"current_password":"`+current+`","new_password":"`+next+`"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
}

// Failed logins from elsewhere do not stop a logged-in user from changing the password
func TestPasswordChangeIsNotBrakedByFailedLogins(t *testing.T) {
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })
	change := passwordChanger(t)
	for i := range loginBrakeAfter + 1 {
		logins.failed("KARI", fmt.Sprintf("203.0.113.%d", i))
	}
	if !logins.locked("KARI", "198.51.100.20") {
		t.Fatal("the user ID is not braked")
	}
	if status := change("long-secret-1", "brand-new-secret"); status != 200 {
		t.Errorf("change of password while others guess: %d, want 200", status)
	}
}

// Typing made-up user IDs between the guesses does not push out the guessed user's failures,
// also when each made-up ID failed more often
func TestLoginGuardKeepsExistingUsersWhenFull(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	g := newLoginGuard()
	g.now = func() time.Time { return now }
	for i := range loginGuardMaxEntries {
		g.failedUnknown(fmt.Sprintf("MADEUP%d", i), "198.51.100.1")
		g.failedUnknown(fmt.Sprintf("MADEUP%d", i), "198.51.100.1")
	}
	for i := range loginBrakeAfter + 1 {
		g.failed("ADMIN", fmt.Sprintf("203.0.113.%d", i))
		g.failedUnknown(fmt.Sprintf("OTHER%d", i), "198.51.100.1")
	}
	if !g.locked("ADMIN", "192.0.2.1") {
		t.Error("made-up user IDs pushed out the brake of an existing user")
	}
}

// What is typed as a user ID never counts as one of the guard's own keys
func TestTypedUserIDIsNoGuardKey(t *testing.T) {
	g := newLoginGuard()
	for i := range loginBrakeAfter + 1 {
		g.failedUnknown(passwordChangeKey("KARI"), fmt.Sprintf("203.0.113.%d", i))
	}
	if g.lockedKey(passwordChangeKey("KARI"), "198.51.100.20") {
		t.Error("a typed user ID braked the password change of a user")
	}
}

// Wrong current passwords are braked too, whatever address they come from
func TestPasswordChangeGuessesAreBraked(t *testing.T) {
	g := newLoginGuard()
	for i := range loginBrakeAfter + 1 {
		g.failedKey(passwordChangeKey("KARI"), fmt.Sprintf("203.0.113.%d", i), true)
	}
	if !g.lockedKey(passwordChangeKey("kari"), "198.51.100.20") {
		t.Error("guesses at the current password from many addresses are not braked")
	}
	if g.locked("KARI", "198.51.100.20") {
		t.Error("they brake the login too")
	}
}

// After a restart the users' usual addresses are known again, from the security events
func TestKnownAddressesSurviveARestart(t *testing.T) {
	for _, d := range apiTokenDatabases(t) {
		t.Run(string(d.dbType), func(t *testing.T) {
			if err := (&gtables.SecurityEvent{}).CreateTableWithDBType(d.db, "", d.dbType); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			event := func(kind securitylog.Kind, user, address string, age time.Duration) securitylog.Event {
				return securitylog.Event{Kind: kind, UserID: user, Address: address, Time: now.Add(-age)}
			}
			err := tables.SecurityEventWriter(d.db, d.dbType)([]securitylog.Event{
				event(securitylog.Login, "KARI", "198.51.100.20", 24*time.Hour),
				event(securitylog.Login, "KARI", "2001:db8:1:2:3::4", time.Hour),
				event(securitylog.Login, "KARI", "198.51.100.30", loginKnownAddressTTL+48*time.Hour),
				event(securitylog.LoginFailed, "KARI", "203.0.113.200", time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			g := newLoginGuard()
			g.readKnown(d.db, d.dbType)
			for i := range loginBrakeAfter + 1 {
				g.failed("KARI", fmt.Sprintf("203.0.113.%d", i))
			}
			for address, want := range map[string]bool{
				"198.51.100.20": false, "2001:db8:1:2::/64": false, // logged in from before
				"198.51.100.30": true, "203.0.113.200": true, // too long ago; only failed
			} {
				if g.locked("KARI", address) != want {
					t.Errorf("%s: braked %v, want %v", address, !want, want)
				}
			}
		})
	}
}
