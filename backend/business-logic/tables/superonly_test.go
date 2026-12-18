package tables

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// A new company gets all the tables of a company and a rename moves its data: only a SUPER
// user creates or renames one through the table API (code without a user may)
func TestCompanyInsertAndRenameSuperOnly(t *testing.T) {
	db := newTestDB(t)
	var comp gtables.Company
	if err := comp.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	comp.InitWithDBType(db, "", database.DBTypeSQLite)
	comp.Name = types.NewText("first")
	if !comp.Insert(true) {
		t.Fatalf("code without a user: %v", comp.TriggerError())
	}

	t.Cleanup(fcodeunits.ClearCurrentContext)
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CLERK", HasRoles: true})
	other := gtables.NewCompany(ftables.DBSource(db, "", database.DBTypeSQLite))
	other.Name = types.NewText("second")
	if other.Insert(true) {
		t.Fatal("a user without SUPER created a company")
	}
	var appErr *apperrors.AppError
	if !errors.As(other.TriggerError(), &appErr) || appErr.Code != apperrors.ErrCompanySuperOnly {
		t.Errorf("insert error %v", other.TriggerError())
	}

	existing := gtables.NewCompany(ftables.DBSource(db, "", database.DBTypeSQLite))
	if !existing.Get(types.NewText("first")) {
		t.Fatal("company first not found")
	}
	existing.Name = types.NewText("renamed")
	if existing.Modify(true) {
		t.Fatal("a user without SUPER renamed a company")
	}
	if !errors.As(existing.TriggerError(), &appErr) || appErr.Code != apperrors.ErrCompanySuperOnly {
		t.Errorf("rename error %v", existing.TriggerError())
	}

	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if !other.Insert(true) {
		t.Errorf("a SUPER user: %v", other.TriggerError())
	}
}

// Apps are installed and removed by the SUPER-only functions of Installed Apps: a user who is
// not SUPER changes no Installed App row through the table API (the server's own sync may)
func TestInstalledAppSuperOnly(t *testing.T) {
	db := newTestDB(t)
	var app gtables.InstalledApp
	if err := app.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	app.InitWithDBType(db, "", database.DBTypeSQLite)
	app.App_id = types.NewText("11111111-1111-1111-1111-111111111111")
	app.Name = types.NewText("Test App")
	if !app.Insert(true) {
		t.Fatalf("code without a user: %v", app.TriggerError())
	}

	t.Cleanup(fcodeunits.ClearCurrentContext)
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CLERK", HasRoles: true})
	other := gtables.NewInstalledApp(ftables.DBSource(db, "", database.DBTypeSQLite))
	other.App_id = types.NewText("22222222-2222-2222-2222-222222222222")
	other.Name = types.NewText("Other App")
	if other.Insert(true) {
		t.Error("a user without SUPER inserted an app")
	}
	app.Name = types.NewText("Changed")
	if app.Modify(true) {
		t.Error("a user without SUPER modified an app")
	}
	if app.Delete(true) {
		t.Error("a user without SUPER deleted an app")
	}

	// SUPER in one company only: an app runs in every company, so that is not enough
	addSuper(t, db, "CSUPER", "main")
	addSuper(t, db, "ADMIN", "")
	fcodeunits.SetCurrentContext("CSUPER", "Company Super", "main", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CSUPER", HasRoles: true, IsSuper: true})
	if app.Delete(true) {
		t.Error("a user who is SUPER in one company deleted an app")
	}

	fcodeunits.SetCurrentContext("ADMIN", "Admin", "main", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if !app.Delete(true) {
		t.Errorf("a SUPER user: %v", app.TriggerError())
	}
}

// addSuper gives the user the role SUPER in the company ("" all companies)
func addSuper(t *testing.T, db *sql.DB, userID, company string) {
	t.Helper()
	member := gtables.NewUserMember(ftables.DBSource(db, "", database.DBTypeSQLite))
	if err := member.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	member.User_id = types.NewCode(userID)
	member.Role_id = session.SuperRole
	member.Company = types.NewText(company)
	// whoever the test works as just now
	err := trusted.Run(func() error { return member.InsertOrError(false) })
	if err != nil {
		t.Fatal(err)
	}
}

// How apps are built and the stored packages are for users who are SUPER in all companies: not
// for one who is SUPER in one company, nor for one with permissions on the tables
func TestAppSetupAndPackagesSuperInAllCompaniesOnly(t *testing.T) {
	db := newTestDB(t)
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	setup := gtables.NewAppBuildSetup(src)
	pkg := gtables.NewAppPackage(src)
	for _, err := range []error{setup.CreateTableWithDBType(db, "", database.DBTypeSQLite), pkg.CreateTableWithDBType(db, "", database.DBTypeSQLite)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !setup.Insert(true) {
		t.Fatal(setup.TriggerError())
	}
	pkg.App_id, pkg.Version, pkg.Package = "app", "1.0.0", []byte("zip")
	if !pkg.Insert(true) {
		t.Fatal(pkg.TriggerError())
	}
	addSuper(t, db, "CSUPER", "main")
	addSuper(t, db, "ADMIN", "")
	t.Cleanup(fcodeunits.ClearCurrentContext)
	for _, u := range []session.Session{{UserID: "CLERK", HasRoles: true}, {UserID: "CSUPER", HasRoles: true, IsSuper: true}} {
		fcodeunits.SetCurrentContext(u.UserID, u.UserID, "main", "en-US")
		fcodeunits.SetCurrentAccess(&u)
		setup.Allow_upload = true
		if setup.Modify(true) || setup.Delete(true) {
			t.Errorf("%s changed the app build setup", u.UserID)
		}
		pkg.Package = nil
		if pkg.Modify(true) || pkg.Delete(true) {
			t.Errorf("%s changed an app package", u.UserID)
		}
	}
	fcodeunits.SetCurrentContext("ADMIN", "Admin", "main", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if !setup.Modify(true) || !setup.Delete(true) || !pkg.Delete(true) {
		t.Errorf("SUPER in all companies: %v %v", setup.TriggerError(), pkg.TriggerError())
	}
}

// A user's preferences and appearance are changed by that user or a SUPER user only
func TestOwnUserRowsOnly(t *testing.T) {
	db := newTestDB(t)
	var prefs gtables.UserPreferences
	if err := prefs.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fcodeunits.ClearCurrentContext)
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CLERK", HasRoles: true})

	own := gtables.NewUserPreferences(ftables.DBSource(db, "", database.DBTypeSQLite))
	own.User_id, own.Page_id = types.NewCode("CLERK"), 22
	own.Preference_type, own.Preference_name = types.NewCode("LAYOUT"), types.NewCode("DEFAULT")
	if !own.Insert(true) {
		t.Fatalf("own preferences: %v", own.TriggerError())
	}
	other := gtables.NewUserPreferences(ftables.DBSource(db, "", database.DBTypeSQLite))
	other.User_id, other.Page_id = types.NewCode("ADMIN"), 22
	other.Preference_type, other.Preference_name = types.NewCode("LAYOUT"), types.NewCode("DEFAULT")
	if other.Insert(true) {
		t.Fatal("a user wrote another user's preferences")
	}
	var appErr *apperrors.AppError
	if !errors.As(other.TriggerError(), &appErr) || appErr.Code != apperrors.ErrOwnUserRowsOnly {
		t.Errorf("error %v", other.TriggerError())
	}

	fcodeunits.SetCurrentAccess(&session.Session{UserID: "ADMIN", HasRoles: true, IsSuper: true})
	if !own.Delete(true) {
		t.Errorf("a SUPER user deleting another user's preferences: %v", own.TriggerError())
	}

	var pers gtables.UserPersonalization
	if err := pers.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CLERK", HasRoles: true})
	theirs := DefaultUserPersonalization("ADMIN")
	theirs.InitWithDBType(db, "", database.DBTypeSQLite)
	if theirs.Insert(true) {
		t.Error("a user wrote another user's appearance")
	}
}

// What holds for the whole installation (the mail server, the AI providers, skills and agents,
// the change log setup) is for a SUPER of all companies; what concerns one company (its API
// tokens, renaming or deleting it) for a SUPER of that company — never for a user who is SUPER
// in another company only
func TestSuperOfOneCompanyOnly(t *testing.T) {
	db := newTestDB(t)
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	smtp := gtables.NewSMTPSetup(src)
	provider := gtables.NewAIProvider(src)
	logSetup := gtables.NewChangeLogSetup(src)
	token := gtables.NewAPIToken(src)
	comp := gtables.NewCompany(src)
	for _, err := range []error{
		smtp.CreateTableWithDBType(db, "", database.DBTypeSQLite),
		provider.CreateTableWithDBType(db, "", database.DBTypeSQLite),
		logSetup.CreateTableWithDBType(db, "", database.DBTypeSQLite),
		token.CreateTableWithDBType(db, "", database.DBTypeSQLite),
		comp.CreateTableWithDBType(db, "", database.DBTypeSQLite),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	comp.Name = types.NewText("other")
	if !comp.Insert(false) {
		t.Fatal(comp.TriggerError())
	}
	addSuper(t, db, "CSUPER", "main")
	addSuper(t, db, "ADMIN", "")
	t.Cleanup(fcodeunits.ClearCurrentContext)

	work := func(user string) {
		fcodeunits.SetCurrentContext(user, user, "main", "en-US")
		fcodeunits.SetCurrentAccess(&session.Session{UserID: user, HasRoles: true, IsSuper: true, Company: "main"})
	}
	newToken := func(company string) *gtables.APIToken {
		tok := gtables.NewAPIToken(src)
		tok.Token_id = types.NewCode(company + "-T")
		tok.User_id = types.NewCode("API")
		tok.Company = types.NewText(company)
		tok.Expires_at = types.NewDateFromTime(time.Now().AddDate(1, 0, 0))
		return tok
	}

	work("CSUPER")
	smtp.Smtp_server = types.NewText("mail.example.com")
	if smtp.Insert(true) {
		t.Error("a SUPER of one company wrote the SMTP Setup")
	}
	provider.Code = types.NewCode("ANTHROPIC")
	if provider.Insert(true) {
		t.Error("a SUPER of one company wrote an AI provider")
	}
	if logSetup.Insert(true) {
		t.Error("a SUPER of one company wrote the change log setup")
	}
	if other := newToken("other"); other.Insert(true) {
		t.Error("a SUPER of main made an API token for company other")
	}
	if own := newToken("main"); !own.Insert(true) {
		t.Errorf("a SUPER of main making a token for main: %v", own.TriggerError())
	}
	existing := gtables.NewCompany(src)
	if !existing.Get(types.NewText("other")) {
		t.Fatal("company other not found")
	}
	existing.Name = types.NewText("renamed")
	if existing.Modify(true) {
		t.Error("a SUPER of main renamed company other")
	}
	var appErr *apperrors.AppError
	if !errors.As(existing.TriggerError(), &appErr) || appErr.Code != apperrors.ErrCompanySuperOnly {
		t.Errorf("rename of company other by a SUPER of main: %v", existing.TriggerError())
	}
	existing = gtables.NewCompany(src)
	_ = existing.Get(types.NewText("other"))
	if existing.Delete(true) {
		t.Error("a SUPER of main deleted company other")
	}

	work("ADMIN")
	if !smtp.Insert(true) {
		t.Errorf("SUPER in all companies, SMTP Setup: %v", smtp.TriggerError())
	}
	if !provider.Insert(true) {
		t.Errorf("SUPER in all companies, AI provider: %v", provider.TriggerError())
	}
	if other := newToken("other"); !other.Insert(true) {
		t.Errorf("SUPER in all companies, token for other: %v", other.TriggerError())
	}
}

// workAsSuper makes userID SUPER in all companies and works as that user
func workAsSuper(t *testing.T, db *sql.DB, userID string) {
	t.Helper()
	addSuper(t, db, userID, "")
	fcodeunits.SetCurrentContext(userID, userID, "", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: userID, HasRoles: true, IsSuper: true})
}
