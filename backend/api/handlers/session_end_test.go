package handlers

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	_ "github.com/mattn/go-sqlite3"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// sessionServer is the auth API with its middleware, user check and permissions on a database
// with user KARI (password long-secret-1, roles READER in alpha and beta)
type sessionServer struct {
	t      *testing.T
	db     *sql.DB
	app    *fiber.App
	config middleware.JWTConfig
}

func newSessionServer(t *testing.T) *sessionServer {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	sqlite := database.DBTypeSQLite
	for _, name := range []string{"User", "User_Member", "User_Role", "Permission", "Company", "User_Personalization"} {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			t.Fatal(name)
		}
		creator := factory().(interface {
			CreateTableWithDBType(database.Executor, string, database.DBType) error
		})
		if err := creator.CreateTableWithDBType(db, "", sqlite); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"alpha", "beta"} {
		if _, err := db.Exec(`INSERT INTO "Company" (name, display_name) VALUES (?, ?)`, name, name); err != nil {
			t.Fatal(err)
		}
	}
	kari := gtables.NewUser(ftables.DBSource(db, "", sqlite))
	kari.User_id = types.NewCode("KARI")
	kari.Active = true
	if err := tables.SetPassword(kari, "long-secret-1"); err != nil {
		t.Fatal(err)
	}
	if err := kari.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	for _, company := range []string{"alpha", "beta"} {
		if _, err := db.Exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES ('KARI', 'READER', ?)`, company); err != nil {
			t.Fatal(err)
		}
	}
	logins = newLoginGuard()
	t.Cleanup(func() { logins = newLoginGuard() })

	config := middleware.JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: 24 * time.Hour, IdleTimeout: 2 * time.Hour}
	cache := middleware.NewSessionCache()
	t.Cleanup(cache.Stop)
	cache.SetUserCheck(NewUserCheck(db, sqlite))
	h := NewAuthHandlerFull(db, sqlite, nil, config, cache)
	app := fiber.New()
	app.Use(middleware.AuthMiddleware(config, db, sqlite, cache, NewPermissionLoader(db, sqlite), NewCompanyAccess(db, sqlite), nil))
	app.Post("/api/auth/login", h.Login)
	app.Post("/api/auth/logout", h.Logout)
	app.Post("/api/auth/language", h.SetLanguage)
	app.Post("/api/auth/company", h.SetCompany)
	app.Post("/api/auth/password", h.ChangePassword)
	app.Get("/who", func(c *fiber.Ctx) error {
		sess := getSession(c)
		if sess == nil {
			return c.SendString("none")
		}
		if sess.HasRoles {
			return c.SendString(sess.GetCompany() + " with roles")
		}
		return c.SendString(sess.GetCompany() + " without roles")
	})
	return &sessionServer{t: t, db: db, app: app, config: config}
}

// call sends a request with a session token and gives the status, the body and the new token
// the answer sets ("" none)
func (s *sessionServer) call(method, path, token, body string) (int, string, string) {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Cookie", s.config.CookieName+"="+token)
	}
	resp, err := s.app.Test(req, -1)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var text strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		text.Write(buf[:n])
		if err != nil {
			break
		}
	}
	set := ""
	for _, cookie := range resp.Cookies() {
		if cookie.Name == s.config.CookieName {
			set = cookie.Value
		}
	}
	return resp.StatusCode, text.String(), set
}

func (s *sessionServer) login(password string) string {
	s.t.Helper()
	status, body, token := s.call("POST", "/api/auth/login", "", `{"user_id":"KARI","password":"`+password+`","company":"alpha"}`)
	if status != http.StatusOK || token == "" {
		s.t.Fatalf("login: %d %s", status, body)
	}
	return token
}

func (s *sessionServer) who(token string) string {
	s.t.Helper()
	_, body, _ := s.call("GET", "/who", token, "")
	return body
}

// A log out ends every token of the user, also while a new login keeps the user's session in
// the cache: the old token neither works nor is exchanged for a new one.
func TestOldTokenRefusedWhileUserIsActive(t *testing.T) {
	s := newSessionServer(t)
	old := s.login("long-secret-1")
	if got := s.who(old); got != "alpha with roles" {
		t.Fatalf("logged in: %q", got)
	}
	s.call("POST", "/api/auth/logout", old, "")
	fresh := s.login("long-secret-1")
	if got := s.who(fresh); got != "alpha with roles" {
		t.Fatalf("logged in again at once: %q", got)
	}
	if got := s.who(old); got != "none" {
		t.Errorf("the token from before the log out: %q, want none", got)
	}
	for path, body := range map[string]string{"/api/auth/language": `{"language":"nb-NO"}`, "/api/auth/company": `{"company":"beta"}`} {
		status, _, token := s.call("POST", path, old, body)
		if status != 401 || token != "" {
			t.Errorf("%s with the ended token: %d, new token %t", path, status, token != "")
		}
	}
	if got := s.who(fresh); got != "alpha with roles" {
		t.Errorf("the new session afterwards: %q", got)
	}
}

// A password change ends the other sessions, also one renewed in the same second; the browser
// that changed it stays logged in.
func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	s := newSessionServer(t)
	mine, other := s.login("long-secret-1"), s.login("long-secret-1")
	status, body, next := s.call("POST", "/api/auth/password", mine, `{"current_password":"long-secret-1","new_password":"brand-new-secret"}`)
	if status != 200 || next == "" {
		t.Fatalf("change: %d %s", status, body)
	}
	if got := s.who(next); got != "alpha with roles" {
		t.Errorf("the browser that changed the password: %q", got)
	}
	if got := s.who(other); got != "none" {
		t.Errorf("another session: %q, want none", got)
	}
	if got := s.who(mine); got != "none" {
		t.Errorf("the token from before the change: %q, want none", got)
	}
}

// The absolute limit counts from the password login: changing company or language gives a token
// that ends no later, whichever newer login the user's cached session comes from.
func TestNewTokensKeepTheLoginTime(t *testing.T) {
	s := newSessionServer(t)
	loginAt := time.Now().Add(-23 * time.Hour).Truncate(time.Second)
	claims := &middleware.Claims{UserID: "KARI", UserName: "Kari", Company: "alpha", Language: "en-US", LoginAt: loginAt.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{IssuedAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}
	old, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.config.SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE "User" SET sessions_valid_from = NULL`); err != nil { // created long ago
		t.Fatal(err)
	}
	s.login("long-secret-1") // a newer login: its session is the cached one
	end := loginAt.Add(24 * time.Hour)
	token := old
	for _, step := range [][2]string{{"/api/auth/language", `{"language":"nb-NO"}`}, {"/api/auth/company", `{"company":"beta"}`}, {"/api/auth/company", `{"company":"beta"}`}} {
		status, body, next := s.call("POST", step[0], token, step[1])
		if status != 200 || next == "" {
			t.Fatalf("%s: %d %s", step[0], status, body)
		}
		got, err := middleware.ParseToken(s.config, next)
		if err != nil {
			t.Fatal(err)
		}
		if got.ExpiresAt.After(end) {
			t.Errorf("%s: the token ends %s, after the limit %s", step[0], got.ExpiresAt.Time, end)
		}
		token = next
	}
}

// Changing the language reads the permissions anew: roles removed on another server are not
// kept by asking again and again.
func TestLanguageChangeReadsPermissionsAnew(t *testing.T) {
	s := newSessionServer(t)
	token := s.login("long-secret-1")
	// another server: nothing tells this one
	if _, err := s.db.Exec(`UPDATE "User_Member" SET role_id = 'SUPER' WHERE company = 'beta'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM "User_Member" WHERE company = 'alpha'`); err != nil {
		t.Fatal(err)
	}
	status, _, next := s.call("POST", "/api/auth/language", token, `{"language":"nb-NO"}`)
	if status != 200 {
		t.Fatalf("language: %d", status)
	}
	if got := s.who(next); got != "alpha without roles" {
		t.Errorf("after the change: %q, want without roles", got)
	}
}

// The cached sessions are checked again after the change is committed, not only when its
// trigger ran; a rolled back change tells nothing.
func TestSecurityChangedAfterCommit(t *testing.T) {
	s := newSessionServer(t)
	remove := func(tx *sql.Tx) {
		member := gtables.NewUserMember(ftables.DBSource(tx, "", database.DBTypeSQLite))
		if !member.GetByPK("KARI", "READER", "beta") || !member.Delete(true) {
			t.Fatal("membership not deleted")
		}
	}
	for _, commit := range []bool{false, true} {
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		remove(tx)
		before := session.SecurityVersion()
		if commit {
			err = ftables.Commit(tx)
		} else {
			err = ftables.Rollback(tx)
		}
		if err != nil {
			t.Fatal(err)
		}
		if changed := session.SecurityVersion() != before; changed != commit {
			t.Errorf("commit %t: sessions checked again %t", commit, changed)
		}
	}
	// a login writes Last Login: no reason to check every session again
	before := session.SecurityVersion()
	s.login("long-secret-1")
	if session.SecurityVersion() != before {
		t.Error("a login made every cached session stale")
	}
}
