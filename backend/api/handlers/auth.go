package handlers

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/usertime"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/company"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// getLanguageOrDefault returns the session language or "en-US" as default
func getLanguageOrDefault(sess *session.Session) string {
	if sess != nil {
		lang := sess.GetLanguage()
		if lang != "" {
			return lang
		}
	}
	return "en-US"
}

// AuthHandler handles authentication API requests
type AuthHandler struct {
	db           *sql.DB
	dbType       database.DBType
	companyInit  CompanyInitializer
	jwtConfig    middleware.JWTConfig
	sessionCache *middleware.SessionCache
}

// NewAuthHandler creates a new auth handler (defaults to SQLite)
func NewAuthHandler(db *sql.DB) *AuthHandler {
	return NewAuthHandlerWithDBType(db, database.DBTypeSQLite)
}

// NewAuthHandlerWithDBType creates a new auth handler with explicit database type
func NewAuthHandlerWithDBType(db *sql.DB, dbType database.DBType) *AuthHandler {
	return &AuthHandler{db: db, dbType: dbType}
}

// NewAuthHandlerFull creates an auth handler with company initializer support
func NewAuthHandlerFull(db *sql.DB, dbType database.DBType, companyInit CompanyInitializer, jwtConfig middleware.JWTConfig, sessionCache *middleware.SessionCache) *AuthHandler {
	return &AuthHandler{db: db, dbType: dbType, companyInit: companyInit, jwtConfig: jwtConfig, sessionCache: sessionCache}
}

// Login authenticates a user and creates a session
// POST /api/auth/login
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var requestBody struct {
		UserID   string `json:"user_id"`
		Password string `json:"password"`
		Company  string `json:"company"`
	}

	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message("en-US")))
	}

	if requestBody.UserID == "" || requestBody.Password == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.UserRequired().Message("en-US")))
	}

	// The company to log in to: the one the login page sends (picked, or the last one used),
	// checked only after the password, so the answer tells nobody which companies exist. Without
	// one the user's companies decide: one is logged in to, several are listed to pick from.
	company := requestBody.Company

	// A user ID with too many failed logins from this address, or braked after failures from
	// everywhere, waits (loginGuard, S32), whatever the password; an IPv6 address counts by its
	// /64 network (S35)
	address := middleware.ClientKey(c)
	if logins.locked(requestBody.UserID, address) {
		recordSecurity(c, securitylog.LoginRefused, requestBody.UserID, company, "")
		return c.Status(fiber.StatusTooManyRequests).JSON(apitypes.NewErrorResponse(apperrors.TooManyRequests().Message("en-US")))
	}

	// the check begins before the user is read: a password set or a log out while the password is
	// checked below ends the session this login makes
	check := h.sessionCache.StartCheck()
	var user gtables.User
	user.InitWithDBType(h.db, company, h.dbType)

	// An unknown user ID and a wrong password get the same answer after the same work (a
	// password check against a dummy hash), so the answer does not tell which user IDs exist;
	// only the right password learns that a user is not active
	if !user.Get(types.NewCode(requestBody.UserID)) {
		checkDummyPassword(requestBody.Password)
		recordSecurity(c, securitylog.LoginFailed, requestBody.UserID, company, "unknown user ID")
		noteLock(c, logins.failedUnknown(requestBody.UserID, address), requestBody.UserID, company, "")
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.InvalidCredentials().Message("en-US")))
	}
	if user.Password_hash == "" {
		// a user without a password (an AI agent's) takes as long as a wrong password
		checkDummyPassword(requestBody.Password)
	}
	if !tables.CheckPassword(&user, requestBody.Password) {
		failedLogin(c, securitylog.LoginFailed, requestBody.UserID, company, "wrong password")
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.InvalidCredentials().Message("en-US")))
	}
	// an integration user works only with API tokens: the answer of a wrong password
	if user.Api_only {
		failedLogin(c, securitylog.LoginFailed, requestBody.UserID, company, "API-only user")
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.InvalidCredentials().Message("en-US")))
	}
	// an AI agent's user works through the agent engine only (it has no password anyway)
	if user.Kind == gtables.User_Kind.AIAgent {
		failedLogin(c, securitylog.LoginFailed, requestBody.UserID, company, "AI agent user")
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.InvalidCredentials().Message("en-US")))
	}
	if !user.Active {
		failedLogin(c, securitylog.LoginFailed, requestBody.UserID, company, "user not active")
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.UserInactive().Message("en-US")))
	}
	logins.succeeded(requestBody.UserID, address)
	check.ValidFrom = sessionsValidFrom(&user) // as read with the password that was checked

	if company == "" {
		companies, listErr := h.companiesFor(user.User_id.String())
		if listErr != nil {
			return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CompanyListFailed().Message("en-US")))
		}
		switch len(companies) {
		case 0:
			recordSecurity(c, securitylog.CompanyRefused, user.User_id.String(), "", "login: no company")
			return c.Status(403).JSON(apitypes.NewErrorResponse(apperrors.NoCompanyAccess(user.User_id.String()).Message("en-US")))
		case 1:
			company = companies[0].Name
		default:
			// no session yet: the login page asks which company and logs in again with it; the
			// password was right, so the log says so
			recordSecurity(c, securitylog.Login, user.User_id.String(), "", "password accepted, company not chosen yet")
			return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
				"choose_company": true,
				"companies":      companies,
			}))
		}
	}

	// Verify company exists
	var companyCheck string
	err := h.db.QueryRow(`SELECT name FROM "Company" WHERE name = $1`, company).Scan(&companyCheck)
	if err == sql.ErrNoRows {
		recordSecurity(c, securitylog.CompanyRefused, user.User_id.String(), company, "login: password accepted, company not found")
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.CompanyNotFound().Message("en-US")))
	}
	if err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CompanyVerifyFailed().Message("en-US")))
	}

	company = companyCheck // the stored name, not the request's text (which lasts only as long as the request)

	// Check company access before proceeding (use canonical user ID from DB, not raw input)
	allowed, _ := h.userHasCompanyAccess(user.User_id.String(), company)
	if !allowed {
		recordSecurity(c, securitylog.CompanyRefused, user.User_id.String(), company, "login")
		return c.Status(403).JSON(apitypes.NewErrorResponse(apperrors.CompanyAccessDenied(company).Message("en-US")))
	}

	// Update last login (ignore failure - non-critical)
	tables.UpdateLastLogin(&user)
	_ = trusted.Run(func() error { return user.ModifyOrError(false) })

	// Load permissions for this user/company
	hasRoles, isSuper, perms := h.loadUserPermissions(user.User_id.String(), company)

	// Create per-request session and cache it
	userMenu := user.Menu.String()
	if userMenu == "" {
		userMenu = "admin"
	}
	dbWrapper := database.WrapConnection(h.db, h.dbType)
	sess := session.NewSession(dbWrapper, company, nil)
	sess.SetUser(user.User_id.String(), user.User_name.String(), user.Language.String(), userMenu)
	sess.SetPermissions(hasRoles, isSuper, perms)
	loginTime := time.Now()
	sess.SetLoginTime(loginTime)
	// a login starts on today (the work date of My Settings lasts for the session)
	ResetWorkDate(h.db, h.dbType, user.User_id.String())

	// Generate JWT and set cookie
	token, tokenErr := middleware.GenerateToken(h.jwtConfig, sess, loginTime, check)
	if tokenErr != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse("Failed to create session token"))
	}
	middleware.SetAuthCookie(c, h.jwtConfig, token)
	recordSecurity(c, securitylog.Login, user.User_id.String(), company, "")

	// Cache the session
	h.sessionCache.Set(sess, h.jwtConfig.TokenExpiry, check)

	ts := i18n.GetInstance()
	userLang := user.Language.String()
	if userLang == "" {
		userLang = "en-US"
	}

	// Look up the translation_key from the Language table
	translationKey := "en-US" // Default
	var lang gtables.Language
	lang.InitWithDBType(h.db, company, h.dbType)
	if lang.Get(types.NewCode(userLang)) {
		if !lang.Translation_key.IsEmpty() {
			translationKey = lang.Translation_key.String()
		}
	}

	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"user_id":         user.User_id.String(),
		"user_name":       user.User_name.String(),
		"email":           user.Email.String(),
		"language":        userLang,
		"translation_key": translationKey,
		"menu":            userMenu,
		"company":         company,
		"message":         ts.Message("MSG_LOGIN_SUCCESS", translationKey),
	})
	return c.JSON(response)
}

// revokeSessions makes every token of the user issued so far invalid (a copied cookie too):
// Sessions Valid From becomes now, which every server checks (NewUserCheck)
func (h *AuthHandler) revokeSessions(userID string) {
	var user gtables.User
	user.InitWithDBType(h.db, "", h.dbType)
	if !user.Get(userID) {
		return
	}
	tables.EndSessions(&user)
	_ = trusted.Run(func() error { return user.ModifyOrError(false) })
	session.SecurityChanged()
}

// Logout ends the current user session
// POST /api/auth/logout
func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	sess := getSession(c)
	language := getLanguageOrDefault(sess)

	// Remove from cache
	if sess != nil && sess.GetUserID() != "" {
		h.registerTime(sess)
		recordSecurity(c, securitylog.Logout, sess.GetUserID(), sess.GetCompany(), "")
		h.revokeSessions(sess.GetUserID())
		h.sessionCache.RemoveByUser(sess.GetUserID())
	}

	// Clear cookie
	middleware.ClearAuthCookie(c, h.jwtConfig)

	ts := i18n.GetInstance()
	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"message": ts.Message("MSG_LOGOUT_SUCCESS", language),
	})
	return c.JSON(response)
}

// registerTime adds the session's time in its company to the user's time register (when the
// user registers time; a failure only logs — logging out or changing company goes on)
func (h *AuthHandler) registerTime(sess *session.Session) {
	if sess.GetCompany() == "" {
		return
	}
	src := ftables.DBSource(h.db, sess.GetCompany(), h.dbType)
	if err := usertime.Register(src, sess.GetUserID(), sess.GetLoginTime(), time.Now()); err != nil {
		log.Printf("user time register of %s in %s: %v", sess.GetUserID(), sess.GetCompany(), err)
	}
}

// GetCurrentUser returns the currently logged in user
// GET /api/auth/user
func (h *AuthHandler) GetCurrentUser(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")

	sess := getSession(c)
	if sess == nil {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}

	language := getLanguageOrDefault(sess)
	userID := sess.GetUserID()
	if userID == "" {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NotLoggedIn().Message(language)))
	}

	// Get full user details (User is a global table: no company)
	var user gtables.User
	user.InitWithDBType(h.db, "", h.dbType)

	if !user.Get(types.NewCode(userID)) {
		return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.UserNotFound().Message(language)))
	}

	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"user_id":    user.User_id.String(),
		"user_name":  user.User_name.String(),
		"email":      user.Email.String(),
		"language":   user.Language.String(),
		"active":     user.Active,
		"created_at": user.Created_at.Time,
		"last_login": user.Last_login.Time,
		// the company switch dialog offers New Company (POST /api/auth/companies) only then
		"can_create_company": sess.IsSuper,
	})
	return c.JSON(response)
}

// initialUserMu: one first-user setup at a time in this server (the table lock covers others)
var initialUserMu sync.Mutex

// CreateInitialUser creates the first admin user (for setup)
// POST /api/auth/init
func (h *AuthHandler) CreateInitialUser(c *fiber.Ctx) error {
	var requestBody struct {
		UserID   string `json:"user_id"`
		UserName string `json:"user_name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		// SetupToken: the installation's setup token (InitSetupToken, S37)
		SetupToken string `json:"setup_token"`
	}

	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message("en-US")))
	}

	// Only while no user exists, and one call at a time: the check and the insert in one
	// transaction with the User table locked (a lock across servers on PostgreSQL), so two
	// calls at once cannot both make a SUPER user
	initialUserMu.Lock()
	defer initialUserMu.Unlock()
	tx, err := ftables.BeginTransaction(h.db)
	if err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CreateUserFailed().Message("en-US")))
	}
	defer func() { _ = ftables.Rollback(tx) }() // after Commit: nothing to roll back
	var user gtables.User
	user.InitWithDBType(tx, "", h.dbType) // User is a global table: no company
	user.LockTable()
	if user.Count() > 0 {
		middleware.SecurityEventRecorded(c) // the login page asks this on every load: no event
		return c.Status(403).JSON(apitypes.NewErrorResponse(apperrors.UsersExist().Message("en-US")))
	}
	// (after the check above: the login page asks with an empty body whether users exist)
	// (wrong tokens count per address, on their own: 10 lock the address)
	address := middleware.ClientKey(c)
	if setupTokenGuard().Locked(address) {
		recordSecurity(c, securitylog.SetupTokenRefused, requestBody.UserID, "", "address locked")
		return c.Status(fiber.StatusTooManyRequests).JSON(apitypes.NewErrorResponse(apperrors.TooManyRequests().Message("en-US")))
	}
	if !setupTokenValid(requestBody.SetupToken) {
		if strings.TrimSpace(requestBody.SetupToken) != "" { // the login page's empty question is no guess
			recordSecurity(c, securitylog.SetupTokenRefused, requestBody.UserID, "", "wrong setup token")
			noteLock(c, setupTokenGuard().failed(address), requestBody.UserID, "", "setup token")
		}
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.SetupTokenInvalid().Message("en-US")))
	}

	// Create the initial user
	now := time.Now()
	user.User_id = types.NewCode(requestBody.UserID)
	user.User_name = types.NewText(requestBody.UserName)
	user.Email = types.NewText(requestBody.Email)
	user.Language = types.NewCode("en-US")
	user.Active = true
	user.Created_at = types.NewDateTimeFromTime(now)
	user.Last_login = types.NewDateTimeFromTime(now) // Initialize to avoid NULL

	if err := tables.SetPassword(&user, requestBody.Password); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(err, "en-US")))
	}

	// nobody is logged in yet: the setup token gave the right
	if trusted.Run(func() error { return user.InsertOrError(true) }) != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CreateUserFailed().Message("en-US")))
	}
	// The first user is the administrator: SUPER in every company (a user without roles may
	// do nothing)
	var member gtables.UserMember
	member.InitWithDBType(tx, "", h.dbType)
	member.User_id = user.User_id
	member.Role_id = types.NewCode(session.SuperRole)
	if trusted.Run(func() error { return member.InsertOrError(true) }) != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CreateUserFailed().Message("en-US")))
	}
	if err := ftables.Commit(tx); err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CreateUserFailed().Message("en-US")))
	}
	recordSecurity(c, securitylog.FirstUser, user.User_id.String(), "", "SUPER in every company")

	ts := i18n.GetInstance()
	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"message":   ts.Message("MSG_USER_CREATED", "en-US"),
		"user_id":   user.User_id.String(),
		"user_name": user.User_name.String(),
	})
	return c.JSON(response)
}

// CompanyInfo is a company as listed for the login page and the company switcher.
// Name is the technical key (prefixes the company's tables); DisplayName is what
// users see (Display Name) and may be blank.
type CompanyInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// companiesFor lists the companies a user may work in: those of the user's role memberships
// (a membership with a blank company: all), or all companies for a user without roles
func (h *AuthHandler) companiesFor(userID string) ([]CompanyInfo, error) {
	rows, err := h.db.Query(`SELECT name, COALESCE(display_name, '') FROM "Company" ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []CompanyInfo{}
	for rows.Next() {
		var info CompanyInfo
		err = rows.Scan(&info.Name, &info.DisplayName)
		if err != nil {
			return nil, err
		}
		all = append(all, info)
	}
	allowed, hasRoles := h.getUserAllowedCompanies(userID)
	if !hasRoles || allowed == nil {
		return all, nil
	}
	allowedSet := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		allowedSet[strings.ToLower(name)] = true
	}
	filtered := make([]CompanyInfo, 0, len(allowed))
	for _, info := range all {
		if allowedSet[strings.ToLower(info.Name)] {
			filtered = append(filtered, info)
		}
	}
	return filtered, nil
}

// ListCompanies returns the companies the logged-in user may work in (the company switcher).
// Not logged in: 401 — the login page gets the user's companies from the login itself, so the
// company names are never shown to someone without a password.
// GET /api/auth/companies
func (h *AuthHandler) ListCompanies(c *fiber.Ctx) error {
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message(getLanguageOrDefault(sess))))
	}
	companies, err := h.companiesFor(sess.GetUserID())
	if err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CompanyListFailed().Message(sess.GetLanguage())))
	}
	return c.JSON(apitypes.NewSuccessResponse(companies))
}

// SetLanguage changes the current session language
// POST /api/auth/language
func (h *AuthHandler) SetLanguage(c *fiber.Ctx) error {
	var requestBody struct {
		Language string `json:"language"`
		Persist  bool   `json:"persist"` // If true, also update user record
	}

	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message("en-US")))
	}

	if requestBody.Language == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.LanguageRequired().Message("en-US")))
	}

	// Validate language code (must be one of supported languages)
	supportedLanguages := []string{"en-US", "nb-NO", "da-DK"}
	valid := false
	for _, lang := range supportedLanguages {
		if lang == requestBody.Language {
			valid = true
			break
		}
	}
	if !valid {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.UnsupportedLanguage(requestBody.Language).Message("en-US")))
	}

	sess := getSession(c)
	if sess == nil {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}

	// Capture current values before creating new session
	userID := sess.GetUserID()
	userName := sess.GetUserName()
	company := sess.GetCompany()
	menu := sess.GetMenu()

	// Optionally persist to user record
	if requestBody.Persist {
		if userID != "" && company != "" {
			var user gtables.User
			user.InitWithDBType(h.db, company, h.dbType)
			if user.Get(types.NewCode(userID)) {
				user.Language = types.NewCode(requestBody.Language)
				_ = trusted.Run(func() error { return user.ModifyOrError(false) }) // Don't run triggers
			}
		}
	}

	// the new token continues the one the request presented: checked again, and the permissions
	// read anew (the cached ones may be older than the session they would be kept in)
	check, authAt, ok := h.sessionCache.CheckPresented(c, userID)
	if !ok {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}

	// Create new session with updated language (avoid mutating cached session)
	dbWrapper := database.WrapConnection(h.db, h.dbType)
	newSess := session.NewSession(dbWrapper, company, nil)
	newSess.SetUser(userID, userName, requestBody.Language, menu)
	newSess.SetPermissions(h.loadUserPermissions(userID, company))
	newSess.SetLoginTime(sess.GetLoginTime())

	// Re-issue JWT with updated language
	token, tokenErr := middleware.GenerateToken(h.jwtConfig, newSess, authAt, check)
	if tokenErr == nil {
		middleware.SetAuthCookie(c, h.jwtConfig, token)
		h.sessionCache.Set(newSess, h.jwtConfig.TokenExpiry, check)
	}

	ts := i18n.GetInstance()
	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"language": requestBody.Language,
		"message":  ts.Message("MSG_LANGUAGE_UPDATED", requestBody.Language),
	})
	return c.JSON(response)
}

// SetCompany changes the current session company
// POST /api/auth/company
func (h *AuthHandler) SetCompany(c *fiber.Ctx) error {
	var requestBody struct {
		Company string `json:"company"`
	}

	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message("en-US")))
	}

	if requestBody.Company == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.CompanyRequired().Message("en-US")))
	}

	// a logged-in user first: whether a company exists is never told to anybody else
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	userID := sess.GetUserID()

	// Verify company exists
	var companyCheck string
	err := h.db.QueryRow(`SELECT name FROM "Company" WHERE name = $1`, requestBody.Company).Scan(&companyCheck)
	if err == sql.ErrNoRows {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.CompanyNotFound().Message("en-US")))
	}
	if err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CompanyVerifyFailed().Message("en-US")))
	}

	requestBody.Company = companyCheck // the stored name, not the request's text (as Login)

	// Check company access
	allowed, _ := h.userHasCompanyAccess(userID, requestBody.Company)
	if !allowed {
		recordSecurity(c, securitylog.CompanyRefused, userID, requestBody.Company, "company switch")
		language := getLanguageOrDefault(sess)
		return c.Status(403).JSON(apitypes.NewErrorResponse(apperrors.CompanyAccessDenied(requestBody.Company).Message(language)))
	}

	check, authAt, ok := h.sessionCache.CheckPresented(c, userID)
	if !ok {
		return c.Status(401).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}

	// Leaving the company ends the time registered in it; the new company's starts now
	h.registerTime(sess)
	loginTime := time.Now()

	// Remove old cache entry
	h.sessionCache.Remove(userID, sess.GetCompany())

	// Capture current values
	userName := sess.GetUserName()
	language := sess.GetLanguage()
	menu := sess.GetMenu()

	// Create new session with updated company (avoid mutating cached session)
	dbWrapper := database.WrapConnection(h.db, h.dbType)
	newSess := session.NewSession(dbWrapper, requestBody.Company, nil)
	newSess.SetUser(userID, userName, language, menu)
	newSess.SetLoginTime(loginTime)

	// Load permissions for the new company context
	hasRoles, isSuper, perms := h.loadUserPermissions(userID, requestBody.Company)
	newSess.SetPermissions(hasRoles, isSuper, perms)

	// Re-issue JWT with updated company: the same login, so the absolute limit stays
	token, tokenErr := middleware.GenerateToken(h.jwtConfig, newSess, authAt, check)
	if tokenErr == nil {
		middleware.SetAuthCookie(c, h.jwtConfig, token)
		h.sessionCache.Set(newSess, h.jwtConfig.TokenExpiry, check)
	}

	ts := i18n.GetInstance()
	language = getLanguageOrDefault(newSess)
	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"company": requestBody.Company,
		"message": ts.Message("MSG_COMPANY_CHANGED", language),
	})
	return c.JSON(response)
}

// GetLanguages returns supported languages
// GET /api/auth/languages
func (h *AuthHandler) GetLanguages(c *fiber.Ctx) error {
	languages := []map[string]string{
		{"code": "en-US", "name": "English (US)"},
		{"code": "da-DK", "name": "Dansk"},
		{"code": "nb-NO", "name": "Norsk (Bokmål)"},
	}

	response := apitypes.NewSuccessResponse(languages)
	return c.JSON(response)
}

// CompanyChanged updates the sessions after a company was renamed (newName set) or deleted
// (newName ""): cached sessions of the company are dropped — the auth middleware logs
// their users out, as their token names a company that no longer exists — and the user
// who renamed the company they work in gets a new token for the new name.
func (h *AuthHandler) CompanyChanged(c *fiber.Ctx, oldName, newName string) {
	h.sessionCache.RemoveByCompany(oldName)
	sess := getSession(c)
	changedBy := ""
	if sess != nil {
		changedBy = sess.GetUserID()
	}
	if newName == "" {
		recordSecurity(c, securitylog.Administration, changedBy, oldName, "company deleted")
	} else {
		recordSecurity(c, securitylog.Administration, changedBy, oldName, "company renamed to "+newName)
	}
	if newName == "" || sess == nil || sess.GetCompany() != oldName || sess.GetUserID() == "" {
		return
	}
	userID, userName, language, menu := sess.GetUserID(), sess.GetUserName(), sess.GetLanguage(), sess.GetMenu()
	check, authAt, ok := h.sessionCache.CheckPresented(c, userID)
	if !ok {
		return
	}
	newSess := session.NewSession(database.WrapConnection(h.db, h.dbType), newName, nil)
	newSess.SetUser(userID, userName, language, menu)
	newSess.SetLoginTime(sess.GetLoginTime())
	hasRoles, isSuper, perms := h.loadUserPermissions(userID, newName)
	newSess.SetPermissions(hasRoles, isSuper, perms)
	token, err := middleware.GenerateToken(h.jwtConfig, newSess, authAt, check)
	if err != nil {
		return
	}
	middleware.SetAuthCookie(c, h.jwtConfig, token)
	h.sessionCache.Set(newSess, h.jwtConfig.TokenExpiry, check)
}

// CreateCompany creates a new company
// POST /api/auth/companies
func (h *AuthHandler) CreateCompany(c *fiber.Ctx) error {
	// a new company makes every company table: a logged-in SUPER user only (the Companies page
	// is the usual way, with its table permissions)
	sess := getSession(c)
	if sess == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	if !sess.IsSuper {
		return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(apperrors.PermissionDenied(string(session.PermInsert), "Company").Message(sess.GetLanguage())))
	}
	language := getLanguageOrDefault(sess)
	var requestBody struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
	}

	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message(language)))
	}

	if requestBody.Name == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.CompanyRequired().Message(language)))
	}

	// Validate company name (a-z, 0-9, underscores, hyphens; 2-50 characters)
	name, nameErr := company.NormalizeName(requestBody.Name)
	if nameErr != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(nameErr, language)))
	}

	// Check if company already exists
	var existingName string
	err := h.db.QueryRow(`SELECT name FROM "Company" WHERE name = $1`, name).Scan(&existingName)
	if err == nil {
		return c.Status(409).JSON(apitypes.NewErrorResponse(apperrors.CompanyAlreadyExists(name).Message(language)))
	}

	// Insert company
	displayName := strings.TrimSpace(requestBody.DisplayName)
	if r := []rune(displayName); len(r) > 100 {
		displayName = string(r[:100])
	}
	// through the Company record as the user: its checks run, and the change log has it
	err = h.insertCompany(name, displayName)
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
		}
		return c.Status(500).JSON(apitypes.NewErrorResponse(apperrors.CompanyCreateFailed().Message(language)))
	}
	recordSecurity(c, securitylog.Administration, sess.GetUserID(), name, "company created")

	// Initialize company-scoped tables for the new company
	if h.companyInit != nil {
		if initErr := h.companyInit.InitializeCompanyTablesWithDBType(h.db, name, h.dbType); initErr != nil {
			fmt.Printf("Warning: Failed to initialize tables for company '%s': %v\n", name, initErr)
		}
	}

	ts := i18n.GetInstance()
	response := apitypes.NewSuccessResponse(map[string]interface{}{
		"name":         name,
		"display_name": displayName,
		"message":      ts.Message("MSG_COMPANY_CREATED", language),
	})
	return c.JSON(response)
}

// insertCompany inserts the Company record in a transaction of its own (with its triggers and
// the change log entry)
func (h *AuthHandler) insertCompany(name, displayName string) error {
	tx, err := ftables.BeginTransaction(h.db)
	if err != nil {
		return err
	}
	companyRec := gtables.NewCompany(ftables.DBSource(tx, "", h.dbType))
	companyRec.Init()
	companyRec.Name = types.NewText(name)
	companyRec.Display_name = types.NewText(displayName)
	err = companyRec.InsertOrError(true)
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}

// getUserAllowedCompanies returns the list of companies a user is allowed to access.
// If the user has no User_Member records at all, returns (nil, false) — meaning the permission
// system is not configured for this user and all companies are allowed.
// If the user has memberships, returns the distinct company names (blank company = all companies).
func (h *AuthHandler) getUserAllowedCompanies(userID string) ([]string, bool) {
	var query string
	if h.dbType == database.DBTypePostgres {
		query = `SELECT DISTINCT company FROM "User_Member" WHERE user_id = $1`
	} else {
		query = `SELECT DISTINCT company FROM "User_Member" WHERE user_id = ?`
	}

	rows, err := h.db.Query(query, userID)
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	var companies []string
	hasBlank := false
	for rows.Next() {
		var company string
		if err := rows.Scan(&company); err != nil {
			continue
		}
		if company == "" {
			hasBlank = true
		} else {
			companies = append(companies, company)
		}
	}

	// No memberships at all — permission system not configured for this user
	if len(companies) == 0 && !hasBlank {
		return nil, false
	}

	// Blank company means access to all companies
	if hasBlank {
		return nil, true
	}

	return companies, true
}

// userHasCompanyAccess checks if a user can access a specific company.
// Returns (allowed, hasRoles). If hasRoles is false, all companies are allowed.
func (h *AuthHandler) userHasCompanyAccess(userID, company string) (bool, bool) {
	allowedCompanies, hasRoles := h.getUserAllowedCompanies(userID)
	if !hasRoles {
		return true, false // No roles = all access
	}
	if allowedCompanies == nil {
		return true, true // Blank company = all companies
	}
	for _, c := range allowedCompanies {
		if strings.EqualFold(c, company) {
			return true, true
		}
	}
	return false, true
}

// loadUserPermissions loads a user's merged permissions in a company (session.LoadPermissions):
// (hasRoles, isSuper, permissions)
func (h *AuthHandler) loadUserPermissions(userID, company string) (bool, bool, map[string]session.TablePermission) {
	return session.LoadPermissions(h.db, h.dbType, userID, company)
}
