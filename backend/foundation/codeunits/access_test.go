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

// A session limited to one company (an API token, an AI agent) reads no other company, whatever
// roles its user has there
func TestOneCompanyReadsNoOtherCompany(t *testing.T) {
	SetCurrentContext("N8N", "N8N", "alpha", "en-US")
	t.Cleanup(ClearCurrentContext)
	SetCurrentAccess(&session.Session{UserID: "N8N", Company: "alpha", HasRoles: true, IsSuper: false, OneCompany: true})
	// the database is never asked: nil would fail if it were
	if CanReadInCompany(nil, database.DBTypeSQLite, "beta", "G/L Entry") {
		t.Error("a token session of alpha reads company beta")
	}
	// a job's access read again keeps the limit
	access := CurrentAccess()
	fresh := *access
	if !fresh.OneCompany {
		t.Error("the copy lost the limit")
	}
}
