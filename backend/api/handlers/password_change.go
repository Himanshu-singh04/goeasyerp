package handlers

import (
	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// ChangePassword lets the logged-in user change their own password (S38): the current password
// is asked (wrong ones count as failed logins of the user from this address), the new one must
// meet the password rules, and every other session of the user ends (Sessions Valid From) —
// this browser gets a new token and stays logged in.
// POST /api/auth/password {current_password, new_password}
func (h *AuthHandler) ChangePassword(c *fiber.Ctx) error {
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	language := getLanguageOrDefault(sess)
	var requestBody struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.BodyParser(&requestBody); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message(language)))
	}

	userID := sess.GetUserID()
	address := middleware.ClientKey(c)    // as the login guard counts it (an IPv6 /64)
	attempts := passwordChangeKey(userID) // counted apart from the logins
	if logins.lockedKey(attempts, address) {
		recordSecurity(c, securitylog.PasswordChangeFailed, userID, sess.GetCompany(), "address locked")
		return c.Status(fiber.StatusTooManyRequests).JSON(apitypes.NewErrorResponse(apperrors.TooManyRequests().Message(language)))
	}
	// one check of the user's current password at a time: parallel requests would each get a
	// guess before the first failure is counted
	if !logins.begin(attempts) {
		return c.Status(fiber.StatusTooManyRequests).JSON(apitypes.NewErrorResponse(apperrors.TooManyRequests().Message(language)))
	}
	defer logins.end(attempts)
	var user gtables.User
	user.InitWithDBType(h.db, "", h.dbType) // User is a global table
	if !user.Get(types.NewCode(userID)) {
		return c.Status(fiber.StatusNotFound).JSON(apitypes.NewErrorResponse(apperrors.UserNotFound().Message(language)))
	}
	if !user.Active {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.UserInactive().Message(language)))
	}
	checkedHash := user.Password_hash
	if !tables.CheckPassword(&user, requestBody.CurrentPassword) {
		recordSecurity(c, securitylog.PasswordChangeFailed, userID, sess.GetCompany(), "wrong current password")
		noteLock(c, logins.failedKey(attempts, address, true), userID, sess.GetCompany(), "")
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.PasswordCurrentInvalid().Message(language)))
	}
	if err := tables.SetPassword(&user, requestBody.NewPassword); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	_, authAt, ok := h.sessionCache.CheckPresented(c, userID)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message(language)))
	}
	// the checks above take a while: the user is read again with its row locked, and a password
	// an administrator set meanwhile (or a deactivation) stays — the new password is written only
	// over the hash that was checked
	saved, status, appErr := h.savePassword(userID, checkedHash, user.Password_hash, &user)
	if appErr != nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse(appErr.Message(language)))
	}
	if !saved {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.PasswordCurrentInvalid().Message(language)))
	}
	logins.clear(attempts, address)
	logins.succeeded(userID, address)
	recordSecurity(c, securitylog.PasswordChanged, userID, sess.GetCompany(), "other sessions ended")
	session.SecurityChanged()
	h.sessionCache.RemoveByUser(userID)

	check := h.sessionCache.StartCheck()
	check.ValidFrom = sessionsValidFrom(&user)
	company := sess.GetCompany()
	newSess := session.NewSession(database.WrapConnection(h.db, h.dbType), company, nil)
	newSess.SetUser(userID, sess.GetUserName(), sess.GetLanguage(), sess.GetMenu())
	newSess.SetPermissions(h.loadUserPermissions(userID, company))
	newSess.SetLoginTime(sess.GetLoginTime())
	token, err := middleware.GenerateToken(h.jwtConfig, newSess, authAt, check)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse("Failed to create session token"))
	}
	middleware.SetAuthCookie(c, h.jwtConfig, token)
	h.sessionCache.Set(newSess, h.jwtConfig.TokenExpiry, check)
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{"user_id": userID}))
}

// savePassword writes the new password hash and ends every token issued so far, in one
// transaction with the user's row locked: only while the user is active and the stored hash is
// still the one checked (false otherwise). user gets the record as saved.
func (h *AuthHandler) savePassword(userID string, checkedHash, newHash types.Text, user *gtables.User) (bool, int, *apperrors.AppError) {
	failed := apperrors.TableModifyFailed(gtables.UserTableName, userID)
	tx, err := ftables.BeginTransaction(h.db)
	if err != nil {
		return false, fiber.StatusInternalServerError, failed
	}
	current := gtables.NewUser(ftables.DBSource(tx, "", h.dbType)) // User is a global table
	current.LockTable()
	if !current.Get(types.NewCode(userID)) || !current.Active || current.Password_hash != checkedHash {
		_ = ftables.Rollback(tx)
		return false, 0, nil
	}
	current.Password_hash = newHash
	// every token issued so far ends (other browsers, a copied cookie); this browser gets a new
	// one that counts from then
	tables.EndSessions(current)
	// the user proved the current password
	err = trusted.Run(func() error { return current.ModifyOrError(false) })
	if err != nil {
		_ = ftables.Rollback(tx)
		return false, fiber.StatusInternalServerError, failed
	}
	err = ftables.Commit(tx)
	if err != nil {
		return false, fiber.StatusInternalServerError, failed
	}
	*user = *current
	return true, 0, nil
}
