package tables

import (
	"errors"
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// Users change their own record (name, language …), but not what decides how they log in: their
// Kind, API Only, Active and password stay as an administrator set them. Change Password (the
// server's own write) still changes the password.
func TestOwnSecurityFields(t *testing.T) {
	db := newTestDB(t)
	sqlite := database.DBTypeSQLite
	src := ftables.DBSource(db, "", sqlite)
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	if err := (&gtables.UserMember{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][3]string{{"ADMIN", "SUPER", ""}, {"CLERK", "CLERK", "a"}} {
		u := gtables.NewUser(src)
		u.User_id = types.NewCode(m[0])
		u.Active = true
		u.Password_hash = types.NewText("$2a$10$stored")
		if !u.Insert(true) {
			t.Fatalf("insert user %s: %v", m[0], u.TriggerError())
		}
		member := gtables.NewUserMember(src)
		member.User_id = types.NewCode(m[0])
		member.Role_id = types.NewCode(m[1])
		member.Company = types.NewText(m[2])
		if !member.Insert(true) {
			t.Fatalf("insert member %v: %v", m, member.TriggerError())
		}
	}
	as := func(id string, isSuper bool) {
		access := &session.Session{UserID: id, Company: "a"}
		access.SetPermissions(true, isSuper, nil)
		fcodeunits.SetCurrentContext(id, id, "a", "en-US")
		fcodeunits.SetCurrentAccess(access)
	}
	t.Cleanup(fcodeunits.ClearCurrentContext)
	own := func(id string, change func(u *gtables.User)) (*gtables.User, bool) {
		u := gtables.NewUser(src)
		if !u.Get(types.NewCode(id)) {
			t.Fatalf("user %s not found", id)
		}
		change(u)
		return u, u.Modify(true)
	}

	as("CLERK", false)
	if u, ok := own("CLERK", func(u *gtables.User) { u.User_name = types.NewText("Clerk") }); !ok {
		t.Fatalf("a user changing their own name was refused: %v", u.TriggerError())
	}
	changes := map[string]func(u *gtables.User){
		"Active":   func(u *gtables.User) { u.Active = false },
		"API Only": func(u *gtables.User) { u.Api_only = true },
		"Kind":     func(u *gtables.User) { u.Kind = gtables.User_Kind.APIOnly },
		"password": func(u *gtables.User) { u.Password_hash = types.NewText("$2a$10$chosen") },
	}
	for field, change := range changes {
		u, ok := own("CLERK", change)
		if ok {
			t.Errorf("a user without administration rights changed their own %s", field)
			continue
		}
		var appErr *apperrors.AppError
		if !errors.As(u.TriggerError(), &appErr) || appErr.Code != apperrors.ErrUserOwnSecurityFields {
			t.Errorf("own %s: refused with %v, want %s", field, u.TriggerError(), apperrors.ErrUserOwnSecurityFields)
		}
	}
	// Change Password writes as the server
	err := trusted.Run(func() error {
		u, ok := own("CLERK", func(u *gtables.User) { u.Password_hash = types.NewText("$2a$10$changed") })
		if !ok {
			return u.TriggerError()
		}
		return nil
	})
	if err != nil {
		t.Errorf("the server's own password change was refused: %v", err)
	}

	// an administrator of themselves may
	as("ADMIN", true)
	if u, ok := own("ADMIN", func(u *gtables.User) { u.Api_only = true }); !ok {
		t.Errorf("a SUPER user changing their own API Only was refused: %v", u.TriggerError())
	}
}
