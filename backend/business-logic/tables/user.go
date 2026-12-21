package tables

import (
	"strings"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/passwords"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"

	"golang.org/x/crypto/bcrypt"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// userLogic is the business logic of table 2000000002 User
type userLogic struct{}

func init() { gtables.RegisterUserLogic(userLogic{}) }

// CheckWrite: a user is created with the permission to insert users; another user is changed,
// renamed or deleted (password, active …) only by a SUPER user of every company where that user
// has roles (securityadmin.go); users change their own record
func (userLogic) CheckWrite(rec *gtables.User, change ftables.ChangeType) error {
	if change == ftables.ChangeInsertion {
		if !fcodeunits.HasPermission(gtables.UserTableName, session.PermInsert) {
			return apperrors.ProtectedTable(gtables.UserTableName)
		}
		return nil
	}
	// the record as read and as written: both must be one the user may change
	oldID := rec.XRec().User_id.String()
	if oldID != "" && oldID != rec.User_id.String() {
		err := checkUserAdmin(rec, oldID)
		if err != nil {
			return err
		}
	}
	err := checkUserAdmin(rec, rec.User_id.String())
	if err != nil {
		return err
	}
	err = checkOwnSecurityFields(rec, change)
	if err != nil {
		return err
	}
	if change == ftables.ChangeDeletion {
		session.SecurityChanged()
	}
	return nil
}

// checkOwnSecurityFields: users change their own record, but not what decides how they log in —
// Kind, API Only, Active, the password — unless they may administer themselves like another user
// (SUPER wherever they have roles). Their password they change with Change Password, which
// asks for the current one (the server's own write).
func checkOwnSecurityFields(rec *gtables.User, change ftables.ChangeType) error {
	if change != ftables.ChangeModification || trusted.Is() {
		return nil
	}
	xRec := rec.XRec()
	if !isCurrentUser(xRec.User_id.String()) {
		return nil
	}
	changed := rec.Kind != xRec.Kind || rec.Api_only != xRec.Api_only || rec.Active != xRec.Active ||
		rec.Password_hash != xRec.Password_hash
	if !changed {
		return nil
	}
	if canAdministerUser(rec, xRec.User_id.String()) {
		return nil
	}
	return apperrors.UserOwnSecurityFields()
}

// OnInsert keeps Kind and API Only in step. The sessions of an earlier user with the same ID are
// not this user's: tokens issued before now are refused.
func (userLogic) OnInsert(rec *gtables.User) error {
	syncUserKind(rec)
	EndSessions(rec)
	return nil
}

// OnRename: as OnInsert, for an earlier user with the new ID
func (userLogic) OnRename(rec *gtables.User) error {
	EndSessions(rec)
	return nil
}

// OnModify keeps Kind and API Only in step and logs a user out everywhere who is deactivated or
// got another password
func (userLogic) OnModify(rec *gtables.User) error {
	xRec := rec.XRec()
	syncUserKind(rec)
	revokeUserSessions(rec, xRec)
	return nil
}

// revokeUserSessions: a user who is deactivated, or whose password another user set, is logged
// out everywhere — the tokens issued so far are no longer accepted (Sessions Valid From)
func revokeUserSessions(rec, xRec *gtables.User) {
	deactivated := xRec.Active && !rec.Active
	passwordSet := rec.Password_hash != xRec.Password_hash && !isCurrentUser(xRec.User_id.String())
	if deactivated || passwordSet {
		EndSessions(rec)
	}
	if rec.Active != xRec.Active || deactivated || passwordSet {
		session.SecurityChanged()
	}
}

// EndSessions ends every session of the user: the tokens issued so far are refused from now on
// (the record must be written). Tokens count in whole seconds, so Sessions Valid From becomes
// the next one — a token issued earlier in this second ends too — and always later than it was;
// a token given after this counts from then (middleware.SessionCheck.IssueTime).
func EndSessions(user *gtables.User) {
	validFrom := time.Now().Truncate(time.Second).Add(time.Second)
	if !user.Sessions_valid_from.IsZero() {
		previous := user.Sessions_valid_from.Truncate(time.Second)
		if !validFrom.After(previous) {
			validFrom = previous.Add(time.Second)
		}
	}
	user.Sessions_valid_from = types.NewDateTimeFromTime(validFrom)
}

// OnValidate_Kind: an AI agent's user stays one while its AI Agent record exists; a user
// becoming an AI agent is not SUPER anywhere and loses its password (it never logs in)
func (userLogic) OnValidate_Kind(rec *gtables.User) error {
	xRec := rec.XRec()
	userID := rec.User_id.String()
	if xRec.Kind == gtables.User_Kind.AIAgent && rec.Kind != gtables.User_Kind.AIAgent {
		agent := gtables.NewAIAgent(rec)
		if agent.Get(types.NewCode(userID)) {
			return apperrors.AIAgentKindChange(userID)
		}
	}
	if rec.Kind == gtables.User_Kind.AIAgent {
		if userIsSuperAnywhere(rec, userID) {
			return apperrors.AIAgentSuper(userID)
		}
		rec.Password_hash = ""
	}
	rec.Api_only = rec.Kind == gtables.User_Kind.APIOnly
	return nil
}

// OnValidate_Api_only: API Only is Kind API Only (kept for programs that still set it)
func (userLogic) OnValidate_Api_only(rec *gtables.User) error {
	if rec.Api_only {
		rec.Kind = gtables.User_Kind.APIOnly
	} else {
		if rec.Kind == gtables.User_Kind.APIOnly {
			rec.Kind = gtables.User_Kind.Person
		}
	}
	return nil
}

// syncUserKind: Kind decides, but API Only ticked on a person (set by code that knows only
// that field) makes it an integration user; an AI agent has no password
func syncUserKind(rec *gtables.User) {
	if rec.Api_only && rec.Kind == gtables.User_Kind.Person {
		rec.Kind = gtables.User_Kind.APIOnly
	}
	rec.Api_only = rec.Kind == gtables.User_Kind.APIOnly
	if rec.Kind == gtables.User_Kind.AIAgent {
		rec.Password_hash = ""
	}
}

// userIsSuperAnywhere: the user has the role SUPER in some company (or in all of them)
func userIsSuperAnywhere(src ftables.Source, userID string) bool {
	member := gtables.NewUserMember(src)
	member.SetRange("user_id", types.NewCode(strings.ToUpper(userID)))
	member.SetRange("role_id", session.SuperRole)
	return member.FindFirst()
}

// checkUserAdmin refuses changing another user without being SUPER wherever that user has
// roles
func checkUserAdmin(rec *gtables.User, userID string) error {
	if isCurrentUser(userID) {
		return nil
	}
	if !canAdministerUser(rec, userID) {
		return apperrors.UserSuperOnly(userID)
	}
	return nil
}

// OnDelete ends the user's access — roles, API tokens, AI agent (endAccess) — and deletes the
// user's preferences, appearance and theme list so they don't remain orphaned. They are global tables (company ""), deleted regardless of the
// session's company. SetRange is an exact match, so a user ID containing filter
// characters (*, |, ..) cannot widen the delete. An installed theme nobody has any more
// stays until it is deleted on the Themes page.
func (userLogic) OnDelete(rec *gtables.User) error {
	err := endAccess(rec, "user_id", rec.User_id)
	if err != nil {
		return err
	}
	db, dbType, userID := rec.GetDB(), rec.GetDBType(), rec.User_id.String()

	var prefs gtables.UserPreferences
	prefs.InitWithDBType(db, "", dbType)
	prefs.SetRange("user_id", userID)
	prefs.DeleteAll()

	var pers gtables.UserPersonalization
	pers.InitWithDBType(db, "", dbType)
	pers.SetRange("user_id", userID)
	pers.DeleteAll()

	var links gtables.UserTheme
	links.InitWithDBType(db, "", dbType)
	links.SetRange("user_id", userID)
	links.DeleteAll()
	return nil
}

// SetPassword hashes and stores the user's password
func SetPassword(user *gtables.User, password string) error {
	if user.Kind == gtables.User_Kind.AIAgent {
		return apperrors.AIAgentNoPassword(user.User_id.String())
	}
	if password == "" {
		return apperrors.FieldRequired(gtables.UserTableName, "password")
	}
	// the password rules (S38): long enough, not a common password, not the user ID
	problem := passwords.Check(password, user.User_id.String())
	switch problem {
	case passwords.TooShort:
		return apperrors.FieldTooShort(gtables.UserTableName, "password", passwords.MinLength)
	case passwords.TooCommon:
		return apperrors.PasswordTooCommon()
	case passwords.HasUserID:
		return apperrors.PasswordHasUserID()
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	user.Password_hash = types.NewText(string(hashedPassword))
	return nil
}

// CheckPassword verifies if the provided password matches the user's stored hash
func CheckPassword(user *gtables.User, password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(user.Password_hash.String()), []byte(password))
	return err == nil
}

// UpdateLastLogin sets the user's last login timestamp to now
func UpdateLastLogin(user *gtables.User) {
	user.Last_login = types.NewDateTimeFromTime(time.Now())
}
