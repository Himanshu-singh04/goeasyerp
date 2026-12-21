package middleware

import (
	"database/sql"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/apitoken"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	_ "github.com/mattn/go-sqlite3"
)

// fakeGuard counts failures per address and locks after max of them
type fakeGuard struct {
	mu       sync.Mutex
	failures map[string]int
	max      int
}

func (g *fakeGuard) Locked(a string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.failures[a] >= g.max
}
func (g *fakeGuard) Failed(a string)    { g.mu.Lock(); defer g.mu.Unlock(); g.failures[a]++ }
func (g *fakeGuard) Succeeded(a string) { g.mu.Lock(); defer g.mu.Unlock(); delete(g.failures, a) }

type tokenTest struct {
	t      *testing.T
	app    *fiber.App
	config JWTConfig
	cache  *SessionCache
	rows   map[string]APITokenRow
	users  map[string]APITokenUser
	access map[string]bool // user:company
	super  map[string]bool // user:company
	used   []time.Time
	now    time.Time
	guard  *fakeGuard
	events func() []securitylog.Event
}

// newTokenTest: companies alpha and beta, user N8N (READER-like permissions) with access to alpha
func newTokenTest(t *testing.T) *tokenTest {
	db, err := sql.Open("sqlite3", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE "Company" (name TEXT PRIMARY KEY); INSERT INTO "Company" VALUES ('alpha'), ('beta')`)
	if err != nil {
		t.Fatal(err)
	}
	tt := &tokenTest{t: t,
		config: JWTConfig{SecretKey: []byte("test-secret"), CookieName: "openerp_session", TokenExpiry: time.Hour},
		cache:  NewSessionCache(),
		rows:   map[string]APITokenRow{},
		users:  map[string]APITokenUser{"N8N": {UserID: "N8N", Name: "n8n", Language: "en-US", Active: true}},
		access: map[string]bool{"N8N:alpha": true},
		super:  map[string]bool{},
		now:    time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		guard:  &fakeGuard{failures: map[string]int{}, max: 5},
	}
	t.Cleanup(tt.cache.Stop)
	tt.events = captureEvents(t)
	tokens := &APITokens{
		Lookup: func(id string) (APITokenRow, bool) { r, ok := tt.rows[id]; return r, ok },
		User:   func(id string) (APITokenUser, bool) { u, ok := tt.users[id]; return u, ok },
		Used:   func(id string, at time.Time) { tt.used = append(tt.used, at) },
		Guard:  tt.guard,
		Now:    func() time.Time { return tt.now },
	}
	access := func(user, company string) bool { return tt.access[user+":"+company] }
	permLoader := func(_ *sql.DB, _ database.DBType, user, company string) (bool, bool, map[string]session.TablePermission) {
		return true, tt.super[user+":"+company], map[string]session.TablePermission{"VENDOR": {Read: true}}
	}
	tt.app = fiber.New()
	tt.app.Use(AuthMiddleware(tt.config, db, database.DBTypeSQLite, tt.cache, permLoader, access, tokens))
	tt.app.Get("/who", func(c *fiber.Ctx) error {
		sess, _ := c.Locals("session").(*session.Session)
		if sess == nil {
			return c.SendString("-")
		}
		if !sess.HasPermission("Vendor", session.PermRead) || sess.HasPermission("Customer", session.PermRead) {
			return c.SendString("wrong permissions")
		}
		if sess.OneCompany != IsAPITokenRequest(c) {
			return c.SendString("not limited to its company")
		}
		return c.SendString(sess.GetUserID() + "@" + sess.GetCompany())
	})
	tt.app.Post("/auth/company", NoAPIToken(), func(c *fiber.Ctx) error { return c.SendString("switched") })
	return tt
}

func captureEvents(t *testing.T) func() []securitylog.Event {
	securitylog.Reset()
	var mu sync.Mutex
	var got []securitylog.Event
	stop := securitylog.Start(func(events []securitylog.Event) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, events...)
		return nil
	})
	t.Cleanup(func() { stop(); securitylog.Reset() })
	return func() []securitylog.Event {
		securitylog.Flush()
		mu.Lock()
		defer mu.Unlock()
		return append([]securitylog.Event(nil), got...)
	}
}

// newToken stores a token row for the user in the company and returns the token
func (tt *tokenTest) newToken(user, company string) (string, string) {
	id, token, hash, err := apitoken.New()
	if err != nil {
		tt.t.Fatal(err)
	}
	tt.rows[id] = APITokenRow{TokenID: id, UserID: user, Company: company, Hash: hash, ExpiresAt: tt.now.AddDate(1, 0, 0)}
	return id, token
}

func (tt *tokenTest) do(method, path string, header map[string]string) (int, string, *httptestResponse) {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := tt.app.Test(req, -1)
	if err != nil {
		tt.t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), &httptestResponse{setCookie: resp.Header.Get("Set-Cookie")}
}

type httptestResponse struct{ setCookie string }

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// refusedReasons: the reasons of the Token Refused events
func (tt *tokenTest) refusedReasons() []string {
	var reasons []string
	for _, e := range tt.events() {
		if e.Kind == securitylog.TokenRefused {
			reasons = append(reasons, e.Details)
		}
	}
	return reasons
}

// A valid token works as its user in its company, with the user's permissions there, and the
// answer sets no cookie
func TestAPITokenValid(t *testing.T) {
	tt := newTokenTest(t)
	_, token := tt.newToken("N8N", "alpha")
	status, body, resp := tt.do("GET", "/who", bearer(token))
	if status != 200 || body != "N8N@alpha" {
		t.Fatalf("valid token: %d %q", status, body)
	}
	if resp.setCookie != "" {
		t.Errorf("a token request got a cookie: %q", resp.setCookie)
	}
	// the same company in the tab header is fine
	status, body, _ = tt.do("GET", "/who", map[string]string{"Authorization": "Bearer " + token, TabCompanyHeader: "alpha"})
	if status != 200 || body != "N8N@alpha" {
		t.Fatalf("same tab company: %d %q", status, body)
	}
}

// Refused tokens answer 401 (never an unauthenticated request) and are security events with
// the reason; the secret is never in them
func TestAPITokenRefused(t *testing.T) {
	tt := newTokenTest(t)
	tt.guard.max = 100
	revokedID, revoked := tt.newToken("N8N", "alpha")
	row := tt.rows[revokedID]
	row.Revoked = true
	tt.rows[revokedID] = row
	expiredID, expired := tt.newToken("N8N", "alpha")
	row = tt.rows[expiredID]
	row.ExpiresAt = tt.now.AddDate(0, 0, -1)
	tt.rows[expiredID] = row
	_, good := tt.newToken("N8N", "alpha")
	goodID, goodSecret, _ := apitoken.Parse(good)
	_, unknown, _, _ := apitoken.New()
	tt.users["OLD"] = APITokenUser{UserID: "OLD", Active: false}
	tt.access["OLD:alpha"] = true
	_, inactive := tt.newToken("OLD", "alpha")
	tt.users["GONE"] = APITokenUser{UserID: "GONE", Active: true}
	_, noAccess := tt.newToken("GONE", "alpha") // removed from the company
	tt.users["BOSS"] = APITokenUser{UserID: "BOSS", Active: true}
	tt.access["BOSS:alpha"] = true
	tt.super["BOSS:alpha"] = true
	_, super := tt.newToken("BOSS", "alpha")

	cases := []struct{ name, token, reason string }{
		{"revoked", revoked, "revoked"},
		{"expired", expired, "expired"},
		{"wrong secret", apitoken.Prefix + goodID + "_" + strings.Repeat("A", len(goodSecret)), "wrong secret"},
		{"unknown", unknown, "unknown"},
		{"malformed", "gee_nonsense", "malformed"},
		{"inactive user", inactive, "inactive user"},
		{"no company access", noAccess, "no company access"},
		{"super user", super, "super user"},
	}
	for _, tc := range cases {
		before := len(tt.refusedReasons())
		status, body, _ := tt.do("GET", "/who", bearer(tc.token))
		if status != 401 || !strings.Contains(body, `"success":false`) {
			t.Errorf("%s: %d %q, want 401", tc.name, status, body)
			continue
		}
		reasons := tt.refusedReasons()
		if len(reasons) != before+1 || !strings.Contains(reasons[len(reasons)-1], "reason: "+tc.reason) {
			t.Errorf("%s: events %v", tc.name, reasons)
		}
	}
	for _, e := range tt.events() {
		if strings.Contains(e.Details, goodSecret) || strings.Contains(e.Details, "gee_") {
			t.Errorf("a security event holds a token: %q", e.Details)
		}
	}
	// a token expiring today still works today
	row = tt.rows[expiredID]
	row.ExpiresAt = tt.now
	tt.rows[expiredID] = row
	if status, body, _ := tt.do("GET", "/who", bearer(expired)); status != 200 {
		t.Errorf("token expiring today: %d %q", status, body)
	}
}

// A token works in its own company only: X-Company naming another is refused (409)
func TestAPITokenOtherCompany(t *testing.T) {
	tt := newTokenTest(t)
	tt.access["N8N:beta"] = true
	_, token := tt.newToken("N8N", "alpha")
	status, _, _ := tt.do("GET", "/who", map[string]string{"Authorization": "Bearer " + token, TabCompanyHeader: "beta"})
	if status != 409 {
		t.Fatalf("other tab company: %d, want 409", status)
	}
	status, _, _ = tt.do("GET", "/who?company=beta", bearer(token))
	if status != 409 {
		t.Fatalf("other company parameter: %d, want 409", status)
	}
	// and it cannot switch company
	status, body, _ := tt.do("POST", "/auth/company", bearer(token))
	if status != 403 || body == "switched" {
		t.Fatalf("company switch with a token: %d %q", status, body)
	}
}

// A cookie wins over a bearer token; another kind of Authorization header is not a token
func TestAPITokenCookieWins(t *testing.T) {
	tt := newTokenTest(t)
	_, token := tt.newToken("N8N", "alpha")
	cookie, err := testToken(tt.config, "HANS", "Hans", "beta", "en-US", "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	tt.access["HANS:beta"] = true
	status, body, _ := tt.do("GET", "/who", map[string]string{"Authorization": "Bearer " + token, "Cookie": tt.config.CookieName + "=" + cookie})
	if status != 200 || body != "HANS@beta" {
		t.Fatalf("cookie and token: %d %q, want the cookie's session", status, body)
	}
	status, body, _ = tt.do("GET", "/who", map[string]string{"Authorization": "Basic Zm9vOmJhcg=="})
	if status != 200 || body != "-" {
		t.Fatalf("basic auth: %d %q, want unauthenticated", status, body)
	}
	// the cookie session may switch company
	status, body, _ = tt.do("POST", "/auth/company", map[string]string{"Cookie": tt.config.CookieName + "=" + cookie})
	if status != 200 || body != "switched" {
		t.Fatalf("company switch with a cookie: %d %q", status, body)
	}
}

// Last Used At is written at most once a minute per token
func TestAPITokenLastUsed(t *testing.T) {
	tt := newTokenTest(t)
	_, token := tt.newToken("N8N", "alpha")
	for i := 0; i < 5; i++ {
		tt.do("GET", "/who", bearer(token))
		tt.now = tt.now.Add(10 * time.Second)
	}
	if len(tt.used) != 1 {
		t.Fatalf("Last Used At written %d times in 50 s, want 1", len(tt.used))
	}
	tt.now = tt.now.Add(time.Minute)
	tt.do("GET", "/who", bearer(token))
	if len(tt.used) != 2 {
		t.Fatalf("Last Used At after a minute: %d writes, want 2", len(tt.used))
	}
}

// Failed tokens count toward the address's lock: while it is locked, a token that fails is
// answered 429, but a correct token still works — others behind the same address cannot stop it
func TestAPITokenGuessingLocksTheAddress(t *testing.T) {
	tt := newTokenTest(t)
	_, good := tt.newToken("N8N", "alpha")
	for i := 0; i < tt.guard.max; i++ {
		_, unknown, _, _ := apitoken.New()
		if status, _, _ := tt.do("GET", "/who", bearer(unknown)); status != 401 {
			t.Fatalf("guess %d: %d", i, status)
		}
	}
	if status, _, _ := tt.do("GET", "/who", bearer("gee_x")); status != 429 {
		t.Fatalf("a bad token from the locked address: %d, want 429", status)
	}
	if status, body, _ := tt.do("GET", "/who", bearer(good)); status != 200 || body != "N8N@alpha" {
		t.Fatalf("a correct token from the locked address: %d %q, want it to work", status, body)
	}
}

// A token stops working when its user becomes SUPER in another company (routine 910 makes no
// token for such a user), and its session is limited to its own company
func TestAPITokenOfAUserWhoBecameSuperElsewhere(t *testing.T) {
	tt := newTokenTest(t)
	_, token := tt.newToken("N8N", "alpha")
	if status, _, _ := tt.do("GET", "/who", bearer(token)); status != 200 {
		t.Fatalf("before: %d", status)
	}
	u := tt.users["N8N"]
	u.Super = true
	tt.users["N8N"] = u
	if status, body, _ := tt.do("GET", "/who", bearer(token)); status != 401 {
		t.Fatalf("user SUPER in another company: %d %q, want 401", status, body)
	}
	found := false
	for _, r := range tt.refusedReasons() {
		if strings.Contains(r, "super user") {
			found = true
		}
	}
	if !found {
		t.Errorf("no Token Refused event with the reason: %v", tt.refusedReasons())
	}
}

// Writes without Origin/Sec-Fetch-Site (an outside program) pass the cross-site check, and the
// CORS configuration allows the Authorization header
func TestAPITokenPassesCrossSiteAndCORS(t *testing.T) {
	app := fiber.New()
	app.Use(CORS([]string{"https://erp.example.com"}))
	app.Use(SameOriginWrites([]string{"https://erp.example.com"}))
	app.Post("/x", func(c *fiber.Ctx) error { return c.SendString("ok") })
	req := httptest.NewRequest("POST", "/x", nil)
	req.Header.Set("Authorization", "Bearer gee_x")
	resp, err := app.Test(req, -1)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("write without Origin: %v %d", err, resp.StatusCode)
	}
	req = httptest.NewRequest("OPTIONS", "/x", nil)
	req.Header.Set("Origin", "https://erp.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization")
	resp, err = app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Access-Control-Allow-Headers")), "authorization") {
		t.Fatalf("CORS allow headers: %q", resp.Header.Get("Access-Control-Allow-Headers"))
	}
}
