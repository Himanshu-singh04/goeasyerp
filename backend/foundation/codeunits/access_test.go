package codeunits

import (
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// Code without a user has no permissions — a goroutine started by the user's code too, which does
// not have its context; internal work has them
func TestNoUserNoPermission(t *testing.T) {
	answers := func() map[string]bool {
		return map[string]bool{
			"CanExecute":       CanExecute(session.ObjectReport, 1),
			"CanRead":          CanRead("Customer"),
			"HasPermission":    HasPermission("Customer", session.PermInsert),
			"CanReadInCompany": CanReadInCompany(nil, database.DBTypeSQLite, "other", "Customer"),
			"IsSuper":          IsSuper(),
		}
	}
	want := func(what string, got map[string]bool, allowed bool) {
		t.Helper()
		for check, ok := range got {
			if ok != allowed {
				t.Errorf("%s: %s = %v", what, check, ok)
			}
		}
	}
	want("no context", answers(), false)

	SetCurrentContext("", "", "", "en-US")
	t.Cleanup(ClearCurrentContext)
	want("a context without permissions", answers(), false)
	_ = trusted.Run(func() error {
		want("internal work", answers(), true)
		return nil
	})

	access := &session.Session{UserID: "ADMIN"}
	access.SetPermissions(true, true, nil)
	SetCurrentAccess(access)
	if !IsSuper() || !CanRead("Customer") {
		t.Error("a SUPER user is refused")
	}
	other := make(chan map[string]bool)
	go func() { other <- answers() }()
	want("a goroutine of its own", <-other, false)
}
