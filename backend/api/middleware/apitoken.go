package middleware

import (
	"database/sql"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/apitoken"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// API tokens (table 2000000160): an outside program sends "Authorization: Bearer
// gee_<token id>_<secret>" without a session cookie and works as the token's user in the
// token's company, with that user's permissions there. A token request gets no cookie, cannot
// work in another company (X-Company), and a refused token is answered 401 — it never becomes
// an unauthenticated request. Failed attempts count toward the address's login brake.

// APITokenRow is a token's row as the middleware checks it
type APITokenRow struct {
	TokenID   string
	UserID    string
	Company   string
	Hash      string    // SHA-256 of the secret, hex
	ExpiresAt time.Time // the token's last day (a date)
	Revoked   bool
}

// APITokenUser is the token's user as the session needs it
type APITokenUser struct {
	UserID   string
	Name     string
	Language string
	Menu     string
	Active   bool
	AIAgent  bool // an AI agent's user works through the agent engine only
	Super    bool // SUPER in some company (or all): such a user gets no token, and an existing token stops
}

// APITokenGuard counts failed token attempts per client address (the login guard)
type APITokenGuard interface {
	Locked(address string) bool
	Failed(address string)
	Succeeded(address string)
}

// APITokens is what the auth middleware needs to accept API tokens (nil: no tokens accepted)
type APITokens struct {
	Lookup func(tokenID string) (APITokenRow, bool) // the token's row
	User   func(userID string) (APITokenUser, bool) // the token's user
	Used   func(tokenID string, at time.Time)       // writes Last Used At
	Guard  APITokenGuard                            // nil: not counted (tests)
	Now    func() time.Time                         // nil: time.Now

	mu       sync.Mutex
	lastUsed map[string]time.Time // token ID → Last Used At last written
}

// apiTokenUseInterval: Last Used At is written at most this often per token
const apiTokenUseInterval = time.Minute

// apiTokenLocal marks a request authenticated by an API token (c.Locals: the token ID)
const apiTokenLocal = "api_token"

// IsAPITokenRequest reports whether the request was authenticated by an API token (the
// handlers that a token may not use refuse it: company switch, log out, password)
func IsAPITokenRequest(c *fiber.Ctx) bool {
	id, ok := c.Locals(apiTokenLocal).(string)
	return ok && id != ""
}

func (t *APITokens) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

// touch writes Last Used At when it was not written for this token within the interval
func (t *APITokens) touch(tokenID string, now time.Time) {
	if t.Used == nil {
		return
	}
	t.mu.Lock()
	if t.lastUsed == nil {
		t.lastUsed = map[string]time.Time{}
	}
	last, ok := t.lastUsed[tokenID]
	if ok && now.Sub(last) < apiTokenUseInterval {
		t.mu.Unlock()
		return
	}
	if len(t.lastUsed) > 10000 {
		t.lastUsed = map[string]time.Time{}
	}
	t.lastUsed[tokenID] = now
	t.mu.Unlock()
	t.Used(tokenID, now)
}

// apiTokenRefused answers 401 and records why (never the secret). While the address is locked
// it answers 429: the lock refuses what fails, never a correct token — the secret is too long to
// guess, and a lock that refused correct tokens would let anybody behind the same address stop
// every integration there.
func apiTokenRefused(c *fiber.Ctx, tokens *APITokens, reason, tokenID, userID, company string) error {
	address := ClientKey(c)
	if tokens.Guard != nil && tokens.Guard.Locked(address) {
		securitylog.Record(securitylog.Event{Kind: securitylog.TokenRefused, UserID: userID, Address: c.IP(),
			Company: company, Details: "reason: address locked"})
		return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
			"success": false,
			"error":   apperrors.TooManyRequests().Message(apiTokenLanguage(c)),
		})
	}
	if tokens.Guard != nil {
		tokens.Guard.Failed(address)
	}
	details := "reason: " + reason
	if tokenID != "" {
		details += ", token " + tokenID
	}
	securitylog.Record(securitylog.Event{Kind: securitylog.TokenRefused, UserID: userID, Address: c.IP(),
		Company: company, Details: details})
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
		"success": false,
		"error":   apperrors.APITokenInvalid().Message(apiTokenLanguage(c)),
	})
}

// apiTokenLanguage: the answers before a session exists are in the browser's language
func apiTokenLanguage(c *fiber.Ctx) string {
	ts := i18n.GetInstance()
	language := acceptedLanguage(c.Get(fiber.HeaderAcceptLanguage), ts.GetSupportedLanguages())
	if language == "" {
		language = ts.GetDefaultLanguage()
	}
	return language
}

// authenticateAPIToken is the auth middleware's token path
func authenticateAPIToken(c *fiber.Ctx, token string, config JWTConfig, db *sql.DB, dbType database.DBType,
	cache *SessionCache, permLoader PermissionLoader, access CompanyAccess, tokens *APITokens) error {
	address := ClientKey(c)
	tokenID, secret, ok := apitoken.Parse(token)
	if !ok {
		return apiTokenRefused(c, tokens, "malformed", "", "", "")
	}
	row, found := tokens.Lookup(tokenID)
	if !found {
		// the same work as a known token, so the answer's time does not tell which IDs exist
		apitoken.Matches(secret, strings.Repeat("0", 64))
		return apiTokenRefused(c, tokens, "unknown", tokenID, "", "")
	}
	if !apitoken.Matches(secret, row.Hash) {
		return apiTokenRefused(c, tokens, "wrong secret", tokenID, row.UserID, row.Company)
	}
	if row.Revoked {
		return apiTokenRefused(c, tokens, "revoked", tokenID, row.UserID, row.Company)
	}
	now := tokens.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	expires := time.Date(row.ExpiresAt.Year(), row.ExpiresAt.Month(), row.ExpiresAt.Day(), 0, 0, 0, 0, time.UTC)
	if row.ExpiresAt.IsZero() || today.After(expires) {
		return apiTokenRefused(c, tokens, "expired", tokenID, row.UserID, row.Company)
	}
	check := cache.StartCheck()
	user, found := tokens.User(row.UserID)
	if !found || !user.Active {
		return apiTokenRefused(c, tokens, "inactive user", tokenID, row.UserID, row.Company)
	}
	if user.AIAgent {
		return apiTokenRefused(c, tokens, "AI agent user", tokenID, row.UserID, row.Company)
	}
	// a token is for an integration, never for administration: routine 910 makes no token for a
	// user who is SUPER in any company, and a token stops working when its user becomes one
	if user.Super {
		return apiTokenRefused(c, tokens, "super user", tokenID, row.UserID, row.Company)
	}
	company := row.Company
	if !companyExists(db, company) || access != nil && !access(user.UserID, company) {
		return apiTokenRefused(c, tokens, "no company access", tokenID, row.UserID, row.Company)
	}
	// a token works in its own company only: a tab header naming another is refused as the
	// cookie path refuses a company the user may not work in
	tab := tabCompany(c)
	if tab != "" && !strings.EqualFold(tab, company) {
		securitylog.Record(securitylog.Event{Kind: securitylog.CompanyRefused, UserID: user.UserID, Address: c.IP(),
			Company: tab, Details: "API token: another company"})
		c.Set(TabCompanyUnavailableHeader, "unavailable")
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"success": false,
			"error":   apperrors.CompanyAccessDenied(tab).Message(apiTokenLanguage(c)),
		})
	}

	key := cacheKey{userID: user.UserID, company: company, apiToken: true}
	var sess *session.Session
	entry := cache.entry(key)
	if entry != nil && !entry.stale() {
		sess = entry.Session
	} else {
		menu := user.Menu
		if menu == "" {
			menu = "admin"
		}
		sess = session.NewSession(database.WrapConnection(db, dbType), company, nil)
		sess.SetUser(user.UserID, user.Name, user.Language, menu)
		sess.SetLoginTime(now)
		sess.OneCompany = true
		if permLoader != nil {
			hasRoles, isSuper, perms := permLoader(db, dbType, user.UserID, company)
			sess.SetPermissions(hasRoles, isSuper, perms)
		}
		cache.set(key, sess, config.TokenExpiry, check)
	}
	// the same rule for the permissions read (SUPER for all companies, or a cached session)
	if sess.IsSuper {
		return apiTokenRefused(c, tokens, "super user", tokenID, row.UserID, row.Company)
	}
	if tokens.Guard != nil {
		tokens.Guard.Succeeded(address)
	}
	tokens.touch(tokenID, now)
	c.Locals(apiTokenLocal, strings.Clone(tokenID))
	c.Locals("session", sess)
	c.Locals(stillValidLocal, tokenStillValid(tokens, strings.Clone(tokenID)))
	return c.Next()
}

// tokenStillValid: the check of an API token — not revoked or expired, its user active
func tokenStillValid(tokens *APITokens, tokenID string) func() bool {
	return func() bool {
		row, found := tokens.Lookup(tokenID)
		if !found || row.Revoked || row.ExpiresAt.IsZero() {
			return false
		}
		now := tokens.now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		expires := time.Date(row.ExpiresAt.Year(), row.ExpiresAt.Month(), row.ExpiresAt.Day(), 0, 0, 0, 0, time.UTC)
		if today.After(expires) {
			return false
		}
		user, found := tokens.User(row.UserID)
		return found && user.Active
	}
}

// NoAPIToken refuses a request authenticated by an API token (403): a token works in its own
// company and has no browser session — no company switch, log out, language or password
func NoAPIToken() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !IsAPITokenRequest(c) {
			return c.Next()
		}
		language := apiTokenLanguage(c)
		sess, ok := c.Locals("session").(*session.Session)
		if ok && sess != nil {
			language = sess.Language
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"success": false,
			"error":   apperrors.APITokenNotHere().Message(language),
		})
	}
}
