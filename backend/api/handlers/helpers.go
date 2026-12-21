package handlers

import (
	"database/sql"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// getSession retrieves the per-request session from c.Locals.
// nil: the request is not logged in.
func getSession(c *fiber.Ctx) *session.Session {
	sess, _ := c.Locals("session").(*session.Session)
	return sess
}

// NewCompanyAccess returns the check whether a user may work in a company (role memberships;
// a user without roles everywhere), for the tabs that work in their own company
func NewCompanyAccess(db *sql.DB, dbType database.DBType) middleware.CompanyAccess {
	h := &AuthHandler{db: db, dbType: dbType}
	return func(userID, company string) bool {
		allowed, _ := h.userHasCompanyAccess(userID, company)
		return allowed
	}
}

// NewUserCheck returns the auth middleware's check of a token's user: the user exists, is
// active, from when the user's tokens are good (Sessions Valid From, seconds, as the token's
// time), and whether the user works in a browser (an API Only or AI agent user does not: such a
// user's browser token is refused, also one issued before the user became one)
func NewUserCheck(db *sql.DB, dbType database.DBType) middleware.UserCheck {
	return func(userID string) (time.Time, bool, bool) {
		var user gtables.User
		user.InitWithDBType(db, "", dbType)
		if !user.Get(userID) || !user.Active {
			return time.Time{}, false, false
		}
		browser := !user.Api_only && user.Kind == gtables.User_Kind.Person
		return sessionsValidFrom(&user), browser, true
	}
}

// NewAccessReader returns how a running job reads its user's permissions again (after it waited
// for the user): false when the user no longer exists or is not active
func NewAccessReader(db *sql.DB, dbType database.DBType) func(userID, company string) (bool, bool, map[string]session.TablePermission, bool) {
	return func(userID, company string) (bool, bool, map[string]session.TablePermission, bool) {
		var user gtables.User
		user.InitWithDBType(db, "", dbType)
		if !user.Get(userID) || !user.Active {
			return false, false, nil, false
		}
		hasRoles, isSuper, perms := session.LoadPermissions(db, dbType, userID, company)
		return hasRoles, isSuper, perms, true
	}
}

// sessionsValidFrom is the user's Sessions Valid From in whole seconds (zero: not set)
func sessionsValidFrom(user *gtables.User) time.Time {
	if user.Sessions_valid_from.IsZero() {
		return time.Time{}
	}
	return user.Sessions_valid_from.Truncate(time.Second)
}

// NewPermissionLoader returns a PermissionLoader that uses the same logic as AuthHandler.loadUserPermissions.
func NewPermissionLoader(db *sql.DB, dbType database.DBType) middleware.PermissionLoader {
	h := &AuthHandler{db: db, dbType: dbType}
	return func(_ *sql.DB, _ database.DBType, userID, company string) (bool, bool, map[string]session.TablePermission) {
		return h.loadUserPermissions(userID, company)
	}
}
