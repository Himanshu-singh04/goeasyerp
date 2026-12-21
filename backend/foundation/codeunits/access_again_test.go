package codeunits

import (
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// A job that waited for its user (a question, a page, a request page) goes on with the user's
// rights as they are then: an Execute right removed meanwhile no longer counts, and a user
// deactivated or deleted meanwhile ends the job
func TestJobReadsRightsAgainAfterWaiting(t *testing.T) {
	type rights struct {
		ok    bool
		perms map[string]session.TablePermission
	}
	now := rights{ok: true, perms: map[string]session.TablePermission{"CODEUNIT 6": {Execute: true}}}
	SetAccessReader(func(userID, company string) (bool, bool, map[string]session.TablePermission, bool) {
		return true, false, now.perms, now.ok
	})
	t.Cleanup(func() { SetAccessReader(nil) })

	ask := func() bool {
		d := OpenDialog("")
		defer d.Close()
		answered := make(chan bool, 1)
		go func() {
			ev := <-d.Events()
			for !d.RespondToConfirm(ev.ConfirmID, true) {
			}
		}()
		go func() {
			SetCurrentContext("KARI", "KARI", "alpha", "en-US")
			defer ClearCurrentContext()
			access := &session.Session{UserID: "KARI", Company: "alpha"}
			access.SetPermissions(true, false, map[string]session.TablePermission{"CODEUNIT 6": {Execute: true}})
			SetCurrentAccess(access)
			yes := d.Confirm("Go on?")
			answered <- yes && CanExecute(session.ObjectCodeunit, 6)
		}()
		return <-answered
	}

	if !ask() {
		t.Fatal("a job whose user keeps the right does not go on")
	}
	now = rights{ok: true, perms: map[string]session.TablePermission{}}
	if ask() {
		t.Error("a job goes on with an Execute right removed while it waited")
	}
	now = rights{ok: false}
	if ask() {
		t.Error("a job goes on for a user deactivated while it waited")
	}
}
