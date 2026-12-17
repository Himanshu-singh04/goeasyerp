package tables

import (
	"strings"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// userMemberLogic is the business logic of table 2000000003 User_Member: a user's role in a
// company (blank: all companies). Only a user who is SUPER in that company gives or removes
// one (securityadmin.go).
type userMemberLogic struct{}

func init() { gtables.RegisterUserMemberLogic(userMemberLogic{}) }

// CheckWrite: the role — as it was and as it becomes — is given or removed by a SUPER user of its
// company; an AI agent's user never gets the role SUPER
func (userMemberLogic) CheckWrite(rec *gtables.UserMember, change ftables.ChangeType) error {
	if change == ftables.ChangeModification {
		err := checkMemberAdmin(rec, rec.XRec().Company.String())
		if err != nil {
			return err
		}
	}
	err := checkMemberAdmin(rec, rec.Company.String())
	if err != nil {
		return err
	}
	if change == ftables.ChangeDeletion {
		return nil
	}
	return checkAgentNotSuper(rec)
}

// checkAgentNotSuper: an AI agent's user never gets the role SUPER
func checkAgentNotSuper(rec *gtables.UserMember) error {
	if !strings.EqualFold(rec.Role_id.String(), session.SuperRole) {
		return nil
	}
	user := gtables.NewUser(rec)
	if user.Get(rec.User_id) {
		if user.Kind == gtables.User_Kind.AIAgent {
			return apperrors.AIAgentSuper(rec.User_id.String())
		}
	}
	return nil
}

// checkMemberAdmin refuses a user who is not SUPER in company
func checkMemberAdmin(rec *gtables.UserMember, company string) error {
	if !superIn(rec, company) {
		return apperrors.MemberSuperOnly(company)
	}
	session.SecurityChanged()
	return nil
}
