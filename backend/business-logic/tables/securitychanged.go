package tables

import (
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// The cached sessions are checked again after a change to users, roles or permissions — once
// the change is committed: a session made in between reads the old rights, and must not be
// taken for one made after the change. (The triggers say it too, before the write.)
func init() {
	always := func(ftables.Written) (string, func()) {
		return "security", session.SecurityChanged
	}
	ftables.OnWritten(gtables.UserMemberTableID, always)
	ftables.OnWritten(gtables.UserRoleTableID, always)
	ftables.OnWritten(gtables.PermissionTableID, always)
	// a user's every login writes Last Login: only what a session depends on counts
	ftables.OnWritten(gtables.UserTableID, func(w ftables.Written) (string, func()) {
		if w.Changed("user_id") || w.Changed("active") || w.Changed("sessions_valid_from") || w.Changed("kind") {
			return "security", session.SecurityChanged
		}
		return "", nil
	})
}
