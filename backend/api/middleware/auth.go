package middleware

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/apitoken"
	"log"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// Claims represents the JWT claims for a user session
type Claims struct {
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
	Company  string `json:"company"`
	Language string `json:"language"`
	Menu     string `json:"menu"`
	// LoginAt: when the user logged in to the company (Unix seconds) — kept when the token is
	// re-issued for the same company, for the user time register at log out
	LoginAt int64 `json:"login_at,omitempty"`
	// AuthAt: when the user logged in with the password (Unix seconds) — the start of the
	// absolute limit, copied unchanged into every token that continues the session (another
	// company, another language, a renewal)
	AuthAt int64 `json:"auth_at,omitempty"`
	jwt.RegisteredClaims
}

// issuedAt is when the token was issued (zero: not known)
func (c *Claims) issuedAt() time.Time {
	if c.IssuedAt != nil {
		return c.IssuedAt.Time
	}
	return time.Time{}
}

// LoginTime is when the user logged in to the token's company (tokens without login_at: when
// the token was issued)
func (c *Claims) LoginTime() time.Time {
	if c.LoginAt != 0 {
		return time.Unix(c.LoginAt, 0)
	}
	if c.IssuedAt != nil {
		return c.IssuedAt.Time
	}
	return time.Time{}
}

// AuthTime is when the user logged in with the password (tokens without auth_at: LoginTime)
func (c *Claims) AuthTime() time.Time {
	if c.AuthAt != 0 {
		return time.Unix(c.AuthAt, 0)
	}
	return c.LoginTime()
}

// claimsLocal holds the token the request's session comes from (c.Locals)
const claimsLocal = "session_token"

// stillValidLocal holds how a long request (a job's event stream) checks again that the
// session or API token it was made with has not ended
const stillValidLocal = "still_valid"

// StillValid returns the check whether the request's session cookie or API token is still good:
// its user exists and is active and did not end the session, the token is not revoked (a
// request without one: always true)
func StillValid(c *fiber.Ctx) func() bool {
	check, ok := c.Locals(stillValidLocal).(func() bool)
	if !ok {
		return func() bool { return true }
	}
	return check
}

// cookieStillValid: the check of a session cookie's token
func cookieStillValid(cache *SessionCache, claims *Claims) func() bool {
	userID, issuedAt := strings.Clone(claims.UserID), claims.issuedAt()
	return func() bool {
		_, ok := cache.Check(userID, issuedAt)
		return ok
	}
}

// PresentedToken is the token of the request's session cookie (nil: the request has none)
func PresentedToken(c *fiber.Ctx) *Claims {
	claims, _ := c.Locals(claimsLocal).(*Claims)
	return claims
}

// CheckPresented checks the request's token again, for a handler that goes on to give the
// browser a new one: the user exists, is active and did not end the session meanwhile. authAt is
// the password login the new token continues.
func (sc *SessionCache) CheckPresented(c *fiber.Ctx, userID string) (check SessionCheck, authAt time.Time, ok bool) {
	issuedAt, authAt := time.Now(), time.Now()
	if claims := PresentedToken(c); claims != nil {
		issuedAt, authAt = claims.issuedAt(), claims.AuthTime()
	}
	check, ok = sc.Check(userID, issuedAt)
	return check, authAt, ok
}

// PermissionLoader loads permissions for a user in a company.
// Returns (hasRoles, isSuper, permissions).
type PermissionLoader func(db *sql.DB, dbType database.DBType, userID, company string) (bool, bool, map[string]session.TablePermission)

// JWTConfig holds JWT authentication configuration
type JWTConfig struct {
	SecretKey  []byte
	CookieName string
	// TokenExpiry: the longest a session lasts after its login (absolute)
	TokenExpiry time.Duration
	// IdleTimeout: a session without a request for this long ends (S39); a token lasts this long
	// and is renewed while the user works (0: no idle limit, tokens last TokenExpiry)
	IdleTimeout  time.Duration
	SecureCookie bool
}

// DefaultIdleTimeout is the idle limit without SESSION_IDLE_TIMEOUT
const DefaultIdleTimeout = 2 * time.Hour

// renewAfter: a token is renewed on a request when it is older than this (or a quarter of
// the idle limit, when that is shorter) — not on every request
const renewAfter = 5 * time.Minute

// idleTimeoutFromEnv reads SESSION_IDLE_TIMEOUT (a duration like 30m or 8h; 0 none)
func idleTimeoutFromEnv() time.Duration {
	value := strings.TrimSpace(os.Getenv("SESSION_IDLE_TIMEOUT"))
	if value == "" {
		return DefaultIdleTimeout
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		log.Printf("WARNING: SESSION_IDLE_TIMEOUT=%q is not a duration (e.g. 30m, 2h): using %s", value, DefaultIdleTimeout)
		return DefaultIdleTimeout
	}
	if d > 0 && d < time.Minute {
		d = time.Minute
	}
	return d
}

// expiry is when a token issued at now for a password login at authAt ends: the idle limit
// from now, never after the absolute limit from the login
func (config JWTConfig) expiry(now, authAt time.Time) time.Time {
	end := authAt.Add(config.TokenExpiry)
	if config.IdleTimeout > 0 && now.Add(config.IdleTimeout).Before(end) {
		return now.Add(config.IdleTimeout)
	}
	return end
}

// DefaultJWTConfig returns a JWTConfig populated from environment variables
func DefaultJWTConfig() JWTConfig {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		// Generate random secret for dev — log warning
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			log.Fatal("Failed to generate random JWT secret:", err)
		}
		secret = hex.EncodeToString(b)
		log.Println("WARNING: No JWT_SECRET set — using random key. Sessions will not survive restarts.")
	}

	// SecureCookie when DB_HOST is set (production/Docker = PostgreSQL = HTTPS)
	secureCookie := os.Getenv("DB_HOST") != ""

	return JWTConfig{
		SecretKey:    []byte(secret),
		CookieName:   "openerp_session",
		TokenExpiry:  24 * time.Hour,
		IdleTimeout:  idleTimeoutFromEnv(),
		SecureCookie: secureCookie,
	}
}

// GenerateToken creates the signed JWT of a session. authAt is when the user logged in with the
// password; check is the user's check from before the session was made: the token counts as
// issued then, so whatever ends the user's sessions after it ends this one too.
func GenerateToken(config JWTConfig, sess *session.Session, authAt time.Time, check SessionCheck) (string, error) {
	issuedAt := check.IssueTime()
	loginAt := sess.GetLoginTime()
	if loginAt.IsZero() {
		loginAt = issuedAt
	}
	claims := &Claims{
		UserID:   sess.GetUserID(),
		UserName: sess.GetUserName(),
		Company:  sess.GetCompany(),
		Language: sess.GetLanguage(),
		Menu:     sess.GetMenu(),
		LoginAt:  loginAt.Unix(),
		AuthAt:   authAt.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(config.expiry(issuedAt, authAt)),
			IssuedAt:  jwt.NewNumericDate(issuedAt),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(config.SecretKey)
}

// ParseToken validates a JWT string and returns the claims
func ParseToken(config JWTConfig, tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return config.SecretKey, nil
	})
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}

	return claims, nil
}

// SessionChangedHeader is set on every response that re-issues the session cookie.
const SessionChangedHeader = "X-Session-Changed"

// SetAuthCookie sets the JWT as an HTTP-only cookie
func SetAuthCookie(c *fiber.Ctx, config JWTConfig, token string) {
	// The session (company, user) of this response differs from the request's: the frontend
	// reloads its session state (e.g. the menu bar after renaming the current company)
	c.Set(SessionChangedHeader, "1")
	c.Cookie(&fiber.Cookie{
		Name:     config.CookieName,
		Value:    token,
		Path:     "/",
		HTTPOnly: true,
		Secure:   config.SecureCookie,
		SameSite: "Lax",
		MaxAge:   int(config.TokenExpiry.Seconds()),
	})
}

// setCookie sets the token cookie without telling the frontend the session changed (a renewal)
func setCookie(c *fiber.Ctx, config JWTConfig, token string) {
	c.Cookie(&fiber.Cookie{
		Name:     config.CookieName,
		Value:    token,
		Path:     "/",
		HTTPOnly: true,
		Secure:   config.SecureCookie,
		SameSite: "Lax",
		MaxAge:   int(config.TokenExpiry.Seconds()),
	})
}

// renewToken gives a token that is a while old a new idle limit (S39): a session ends only
// after IdleTimeout without requests, or at the absolute limit after its login. A token is
// renewed only after the user check — a token revoked on another server within the session
// cache's 30 seconds is never renewed past its revocation. checked is the user check when the
// request made one already (nil: renewToken makes it).
func renewToken(c *fiber.Ctx, config JWTConfig, cache *SessionCache, claims *Claims, checked *SessionCheck) {
	if config.IdleTimeout <= 0 || claims.ExpiresAt == nil {
		return
	}
	now := time.Now()
	every := renewAfter
	if config.IdleTimeout/4 < every {
		every = config.IdleTimeout / 4
	}
	if now.Sub(claims.issuedAt()) < every {
		return
	}
	expires := config.expiry(now, claims.AuthTime())
	if !expires.After(claims.ExpiresAt.Time) {
		return // at the absolute limit: no longer
	}
	if checked == nil {
		check, ok := cache.Check(claims.UserID, claims.issuedAt())
		if !ok {
			return
		}
		checked = &check
	}
	renewed := *claims
	renewed.AuthAt = claims.AuthTime().Unix()
	renewed.IssuedAt = jwt.NewNumericDate(checked.IssueTime())
	renewed.ExpiresAt = jwt.NewNumericDate(expires)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &renewed).SignedString(config.SecretKey)
	if err != nil {
		return
	}
	setCookie(c, config, token)
}

// ClearAuthCookie removes the auth cookie
func ClearAuthCookie(c *fiber.Ctx, config JWTConfig) {
	c.Cookie(&fiber.Cookie{
		Name:     config.CookieName,
		Value:    "",
		Path:     "/",
		HTTPOnly: true,
		Secure:   config.SecureCookie,
		SameSite: "Lax",
		MaxAge:   -1,
	})
}

// The company of a browser tab: each tab keeps its company and sends it with every request
// (the header; the query parameter where a request cannot carry one, e.g. an image), so tabs
// in different companies do not move each other. Without it the request runs in the cookie's
// company — the one the user chose last, where a new tab starts.
const (
	TabCompanyHeader = "X-Company"
	TabCompanyParam  = "company"
	// TabCompanyUnavailableHeader marks the answer to a tab whose company is gone or no longer
	// allowed (409): the tab goes back to the cookie's company — never runs elsewhere silently
	TabCompanyUnavailableHeader = "X-Tab-Company"
)

// CompanyAccess reports whether the user may work in the company (role memberships)
type CompanyAccess func(userID, company string) bool

// tabCompany is the company the request's tab sends ("" none). A copy: Fiber's header and
// query strings point into the request's buffer, which the next request reuses — the session
// (cached) keeps this one. The browser sends the header URL-encoded (a company name may hold
// letters such as Æ, Ø, Å, which a header cannot carry as UTF-8); see headerCompany.
func tabCompany(c *fiber.Ctx) string {
	company := headerCompany(c.Get(TabCompanyHeader))
	if company == "" {
		company = strings.TrimSpace(c.Query(TabCompanyParam))
	}
	return strings.Clone(company)
}

// headerCompany decodes the X-Company header: URL-encoded (the app's frontend), else as sent.
// Bytes that are not UTF-8 are read as Latin-1 — what a browser sends for "Å" in a raw header
// value (a page loaded before the frontend encoded it); passed on as they are, PostgreSQL
// refuses them and the session would get no roles.
func headerCompany(value string) string {
	value = strings.TrimSpace(value)
	decoded, err := url.PathUnescape(value)
	if err == nil {
		value = decoded
	}
	if utf8.ValidString(value) {
		return value
	}
	runes := make([]rune, len(value))
	for i := 0; i < len(value); i++ {
		runes[i] = rune(value[i])
	}
	return string(runes)
}

// AuthMiddleware reads the JWT cookie, loads/creates a session, and stores it in c.Locals("session").
// The session's company is the tab's when it sends one (checked with access the first time),
// else the token's.
//
// Without a cookie a request may bring an API token ("Authorization: Bearer gee_…", tokens set):
// see apitoken.go. A cookie wins when a request brings both.
func AuthMiddleware(config JWTConfig, db *sql.DB, dbType database.DBType, cache *SessionCache, permLoader PermissionLoader, access CompanyAccess, tokens *APITokens) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// a request of the AI agent engine carries its agent's session (set in Go, never sent)
		agent := aiAgentSession(c)
		if agent != nil {
			return authenticateAIAgent(c, agent, cache)
		}
		cookie := c.Cookies(config.CookieName)
		if cookie == "" && tokens != nil {
			token, ok := apitoken.FromHeader(c.Get(fiber.HeaderAuthorization))
			if ok {
				return authenticateAPIToken(c, token, config, db, dbType, cache, permLoader, access, tokens)
			}
		}
		if cookie == "" {
			// No cookie — unauthenticated request
			c.Locals("session", (*session.Session)(nil))
			return c.Next()
		}

		claims, err := ParseToken(config, cookie)
		if err != nil {
			// Invalid/expired token — clear cookie and continue unauthenticated
			ClearAuthCookie(c, config)
			c.Locals("session", (*session.Session)(nil))
			return c.Next()
		}
		refuse := func() error { // the token is no longer good
			ClearAuthCookie(c, config)
			c.Locals("session", (*session.Session)(nil))
			return c.Next()
		}
		c.Locals(claimsLocal, claims)

		company, loginTime := claims.Company, claims.LoginTime()
		tab := tabCompany(c)
		if tab != "" && tab != claims.Company {
			// the tab works in another company: its own session, from now on
			company, loginTime = tab, time.Now()
		}

		// Try cache first (a cached session's company was checked when it was made); a session
		// checked too long ago, or before a change to users, roles or permissions, is made again
		// below — the user, the company access and the permissions read anew
		// (the cached session is the user's, whatever token it was made for: this one may have been
		// ended by a log out or a password change)
		key := cacheKey{userID: claims.UserID, company: company}
		if entry := cache.entry(key); entry != nil {
			if !entry.stale() {
				if !entry.accepts(claims.issuedAt()) {
					return refuse()
				}
				renewToken(c, config, cache, claims, nil)
				c.Locals("session", entry.Session)
				c.Locals(stillValidLocal, cookieStillValid(cache, claims))
				return c.Next()
			}
			loginTime = entry.Session.GetLoginTime()
			cache.remove(key)
		}
		// The user must still exist and be active, and the token must not be older than the
		// user's Sessions Valid From (log out, deactivated, password set by an administrator)
		check, ok := cache.Check(claims.UserID, claims.issuedAt())
		if !ok {
			return refuse()
		}
		if company != claims.Company {
			if !companyExists(db, company) || access != nil && !access(claims.UserID, company) {
				securitylog.Record(securitylog.Event{Kind: securitylog.CompanyRefused, UserID: claims.UserID, Address: c.IP(),
					Company: company, Details: "tab company (X-Company)"})
				c.Set(TabCompanyUnavailableHeader, "unavailable")
				return c.Status(fiber.StatusConflict).JSON(fiber.Map{
					"success": false,
					"error":   apperrors.CompanyAccessDenied(company).Message(claims.Language),
				})
			}
		} else if company != "" && (!companyExists(db, company) || access != nil && !access(claims.UserID, company)) {
			// The token's company no longer exists (renamed or deleted by someone else), or the
			// user's roles in it were removed: continue unauthenticated (log in again)
			return refuse()
		}

		// Build session from claims + DB reference
		dbWrapper := database.WrapConnection(db, dbType)
		sess := session.NewSession(dbWrapper, company, nil)
		sess.SetUser(claims.UserID, claims.UserName, claims.Language, claims.Menu)
		sess.SetLoginTime(loginTime)

		// Load permissions (e.g., after server restart when cache is empty)
		if permLoader != nil {
			hasRoles, isSuper, perms := permLoader(db, dbType, claims.UserID, company)
			sess.SetPermissions(hasRoles, isSuper, perms)
		}

		// Cache it
		cache.set(key, sess, config.TokenExpiry, check)
		renewToken(c, config, cache, claims, &check)

		c.Locals("session", sess)
		c.Locals(stillValidLocal, cookieStillValid(cache, claims))
		return c.Next()
	}
}

// companyExists reports whether a Company record named name exists. On a database error it
// answers true, so a short outage does not log everybody out.
func companyExists(db *sql.DB, name string) bool {
	var found int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "Company" WHERE name = $1`, name).Scan(&found); err != nil {
		return true
	}
	return found > 0
}
