package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/apitoken"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// apiTokenTestDB: companies alpha and beta, users N8N (role INTEGRATION in alpha: read Vendor)
// and ADMIN (SUPER everywhere), and the API Token table
func apiTokenTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	fillAPITokenTestDB(t, db, database.DBTypeSQLite)
	return db
}

// apiTokenDatabases: the test database on SQLite, and on Postgres when TEST_POSTGRES_DSN is
// set (a schema of its own, dropped afterwards)
func apiTokenDatabases(t *testing.T) []renameDB {
	t.Helper()
	out := []renameDB{{apiTokenTestDB(t), database.DBTypeSQLite}}
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		return out
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("apitoken_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	pg, err := sql.Open("postgres", dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = pg.Close()
		_, _ = admin.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		_ = admin.Close()
	})
	fillAPITokenTestDB(t, pg, database.DBTypePostgres)
	return append(out, renameDB{pg, database.DBTypePostgres})
}

func fillAPITokenTestDB(t *testing.T, db *sql.DB, sqlite database.DBType) {
	t.Helper()
	for _, tbl := range []interface {
		CreateTableWithDBType(database.Executor, string, database.DBType) error
	}{&gtables.Company{}, &gtables.User{}, &gtables.UserMember{}, &gtables.UserRole{}, &gtables.Permission{}, &gtables.APIToken{}} {
		if err := tbl.CreateTableWithDBType(db, "", sqlite); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO "Company" (name, display_name) VALUES ('alpha', 'Alpha'), ('beta', 'Beta')`)
	for _, id := range []string{"N8N", "ADMIN", "KARI"} {
		var u gtables.User
		u.InitWithDBType(db, "", sqlite)
		u.User_id = types.NewCode(id)
		u.Active = true
		u.Api_only = id == "N8N"
		if err := tables.SetPassword(&u, "long-secret-1"); err != nil {
			t.Fatal(err)
		}
		if !u.Insert(false) {
			t.Fatal(u.TriggerError())
		}
	}
	exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES ('N8N', 'INTEGRATION', 'alpha'), ('ADMIN', 'SUPER', ''), ('KARI', 'READER', 'beta')`)
	var p gtables.Permission
	p.InitWithDBType(db, "", sqlite)
	p.Role_id = types.NewCode("INTEGRATION")
	p.Table_name = types.NewCode("Vendor")
	p.Can_read = true
	if !p.Insert(false) {
		t.Fatal(p.TriggerError())
	}
}

// An API token made by routine 910 works end to end: the server finds it, the request runs as
// its user with the user's permissions in its company, Last Used At is written; revoked, it is
// refused. The database holds only the secret's hash.
func TestAPITokenEndToEnd(t *testing.T) {
	for _, d := range apiTokenDatabases(t) {
		t.Run(string(d.dbType), func(t *testing.T) { apiTokenEndToEnd(t, d.db, d.dbType) })
	}
}

func apiTokenEndToEnd(t *testing.T, db *sql.DB, sqlite database.DBType) {
	events := captureSecurityEvents(t)
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })

	fcodeunits.SetCurrentContext("ADMIN", "Admin", "alpha", "en-US")
	defer fcodeunits.ClearCurrentContext()
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	routine := codeunits.NewAPITokens(db, "alpha", sqlite).(*codeunits.APITokens)
	expires := time.Now().AddDate(0, 6, 0).Format("2006-01-02")
	token, err := routine.CreateToken("n8n", "alpha", "n8n workflow", expires)
	if err != nil {
		t.Fatal(err)
	}
	id, secret, ok := apitoken.Parse(token)
	if !ok {
		t.Fatalf("token %q has not the format", token)
	}
	// the row: the hash, never the secret
	var rec gtables.APIToken
	rec.InitWithDBType(db, "", sqlite)
	if !rec.Get(types.NewCode(id)) {
		t.Fatal("no row for the token")
	}
	if rec.User_id.String() != "N8N" || rec.Company.String() != "alpha" || rec.Created_by.String() != "ADMIN" ||
		rec.Token_hash.String() != apitoken.Hash(secret) || rec.Expires_at.String() != expires {
		t.Fatalf("row: %+v", rec)
	}
	var dump string
	if err := db.QueryRow(`SELECT token_id || user_id || company || description || token_hash FROM "API_Token"`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dump, secret) {
		t.Fatal("the database holds the secret")
	}
	// the table API never shows the hash (sensitive)
	if _, shown := ftables.PublicMap(&rec)["token_hash"]; shown {
		t.Fatal("the table API shows the hash")
	}
	fcodeunits.ClearCurrentContext()

	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	cache := middleware.NewSessionCache()
	defer cache.Stop()
	app := fiber.New()
	app.Use(middleware.AuthMiddleware(config, db, sqlite, cache, NewPermissionLoader(db, sqlite), NewCompanyAccess(db, sqlite), NewAPITokens(db, sqlite)))
	app.Get("/vendors", func(c *fiber.Ctx) error {
		sess := getSession(c)
		if sess == nil {
			return c.SendStatus(401)
		}
		if !sess.HasPermission("Vendor", session.PermRead) {
			return c.SendStatus(403)
		}
		return c.SendString(sess.GetUserID() + "@" + sess.GetCompany())
	})
	app.Get("/customers", func(c *fiber.Ctx) error {
		sess := getSession(c)
		if sess == nil || !sess.HasPermission("Customer", session.PermRead) {
			return c.SendStatus(403)
		}
		return c.SendString("customers")
	})
	get := func(path string) (int, string) {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if status, body := get("/vendors"); status != 200 || body != "N8N@alpha" {
		t.Fatalf("vendors with the token: %d %q", status, body)
	}
	if status, _ := get("/customers"); status != 403 {
		t.Fatalf("customers (no permission): %d, want 403", status)
	}
	rec.Get(types.NewCode(id))
	if rec.Last_used_at.IsZero() {
		t.Error("Last Used At not written")
	}

	// revoked: refused at once
	fcodeunits.SetCurrentContext("ADMIN", "Admin", "alpha", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if err := codeunits.RevokeToken(&rec); err != nil {
		t.Fatal(err)
	}
	fcodeunits.ClearCurrentContext()
	if status, _ := get("/vendors"); status != 401 {
		t.Fatalf("revoked token: %d, want 401", status)
	}
	kinds := map[securitylog.Kind]int{}
	for _, e := range events() {
		kinds[e.Kind]++
		if strings.Contains(e.Details, secret) {
			t.Errorf("an event holds the secret: %q", e.Details)
		}
	}
	if kinds[securitylog.TokenCreated] != 1 || kinds[securitylog.TokenRevoked] != 1 || kinds[securitylog.TokenRefused] != 1 {
		t.Errorf("events: %v", kinds)
	}
}

// Routine 910 refuses: a user who is not SUPER, a token for a SUPER user, an inactive user, a
// company the user has no role in, an expiry not after today
func TestAPITokenCreateRefusals(t *testing.T) {
	db := apiTokenTestDB(t)
	sqlite := database.DBTypeSQLite
	routine := codeunits.NewAPITokens(db, "alpha", sqlite).(*codeunits.APITokens)
	defer fcodeunits.ClearCurrentContext()
	future := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	code := func(err error) apperrors.ErrorCode {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return appErr.Code
		}
		if err == nil {
			return ""
		}
		return apperrors.ErrorCode(err.Error())
	}

	fcodeunits.SetCurrentContext("KARI", "Kari", "beta", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "KARI", HasRoles: true})
	if _, err := routine.CreateToken("N8N", "alpha", "", future); code(err) != apperrors.ErrAPITokenSuperOnly {
		t.Errorf("not SUPER: %v", err)
	}
	var rec gtables.APIToken
	rec.InitWithDBType(db, "", sqlite)
	rec.Token_id = types.NewCode("X")
	if err := codeunits.RevokeToken(&rec); code(err) != apperrors.ErrAPITokenSuperOnly {
		t.Errorf("revoke, not SUPER: %v", err)
	}

	fcodeunits.SetCurrentContext("ADMIN", "Admin", "alpha", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if _, err := routine.CreateToken("ADMIN", "alpha", "", future); code(err) != apperrors.ErrAPITokenSuperUser {
		t.Errorf("token for SUPER: %v", err)
	}
	if _, err := routine.CreateToken("KARI", "alpha", "", future); code(err) != apperrors.ErrCompanyAccessDenied {
		t.Errorf("no role in the company: %v", err)
	}
	if _, err := routine.CreateToken("N8N", "alpha", "", time.Now().Format("2006-01-02")); code(err) != apperrors.ErrAPITokenExpiry {
		t.Errorf("expires today: %v", err)
	}
	if _, err := db.Exec(`UPDATE "User" SET kind = 2 WHERE user_id = 'N8N'`); err != nil {
		t.Fatal(err)
	}
	if _, err := routine.CreateToken("N8N", "alpha", "", future); code(err) != apperrors.ErrAPITokenAIAgent {
		t.Errorf("AI agent user: %v", err)
	}
	if _, err := db.Exec(`UPDATE "User" SET kind = 1 WHERE user_id = 'N8N'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "User" SET active = 0 WHERE user_id = 'N8N'`); err != nil {
		t.Fatal(err)
	}
	if _, err := routine.CreateToken("N8N", "alpha", "", future); code(err) != apperrors.ErrAPITokenUserInactive {
		t.Errorf("inactive user: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "API_Token"`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("tokens stored after refusals: %d %v", n, err)
	}
}

// An API-only user cannot log in on the login page: the wrong-password answer, and a Login
// Failed event saying why
func TestAPIOnlyUserCannotLogIn(t *testing.T) {
	db := apiTokenTestDB(t)
	events := captureSecurityEvents(t)
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })
	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour}
	h := NewAuthHandlerFull(db, database.DBTypeSQLite, nil, config, middleware.NewSessionCache())
	app := fiber.New()
	app.Post("/login", h.Login)
	login := func(user, password string) (int, string, string) {
		req := httptest.NewRequest("POST", "/login", strings.NewReader(`{"user_id":"`+user+`","password":"`+password+`","company":"alpha"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 5000)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), resp.Header.Get("Set-Cookie")
	}
	wrongStatus, wrongBody, _ := login("KARI", "wrong-password")
	status, body, cookie := login("N8N", "long-secret-1")
	if status != wrongStatus || body != wrongBody || cookie != "" {
		t.Fatalf("API-only login: %d %q %q, want the wrong-password answer %d %q", status, body, cookie, wrongStatus, wrongBody)
	}
	found := false
	for _, e := range events() {
		if e.Kind == securitylog.LoginFailed && e.UserID == "N8N" && e.Details == "API-only user" {
			found = true
		}
	}
	if !found {
		t.Errorf("no Login Failed event for the API-only user: %+v", events())
	}

	// an AI agent's user works through the agent engine only, even with a password left over
	if _, err := db.Exec(`UPDATE "User" SET kind = 2 WHERE user_id = 'KARI'`); err != nil {
		t.Fatal(err)
	}
	status, body, cookie = login("KARI", "long-secret-1")
	if status != wrongStatus || body != wrongBody || cookie != "" {
		t.Fatalf("AI agent login: %d %q %q, want the wrong-password answer", status, body, cookie)
	}
	found = false
	for _, e := range events() {
		if e.Kind == securitylog.LoginFailed && e.UserID == "KARI" && e.Details == "AI agent user" {
			found = true
		}
	}
	if !found {
		t.Errorf("no Login Failed event for the AI agent user: %+v", events())
	}
}
