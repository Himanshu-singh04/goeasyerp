package tables

import (
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// userRoleLogic is the business logic of table 2000000004 User_Role. A role holds in every
// company, so only a user who is SUPER in all companies changes one (securityadmin.go).
type userRoleLogic struct{}

func init() { gtables.RegisterUserRoleLogic(userRoleLogic{}) }

// CheckWrite: a user who is SUPER in all companies only
func (userRoleLogic) CheckWrite(rec *gtables.UserRole, change ftables.ChangeType) error {
	return checkRolesAdmin(rec)
}

// OnDelete deletes the role's permissions (members keep the role from being deleted)
func (userRoleLogic) OnDelete(rec *gtables.UserRole) error {
	permission := gtables.NewPermission(rec)
	permission.SetRange("role_id", rec.Code)
	_ = trusted.Run(func() error {
		permission.DeleteAll()
		return nil
	})
	return nil
}

// checkRolesAdmin refuses a user who is not SUPER in all companies
func checkRolesAdmin(src ftables.Source) error {
	if !superIn(src, "") {
		return apperrors.RolesSuperOnly()
	}
	session.SecurityChanged()
	return nil
}
