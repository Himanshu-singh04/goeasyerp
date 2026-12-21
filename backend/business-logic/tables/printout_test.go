package tables

import (
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
	"github.com/hansjlachmann/goeasyerp/internal/trusted/fortests"
)

// Show Printout shows what a report printed: only to a user who may run that report (a printout
// from before the report was recorded: SUPER only)
func TestShowPrintoutNeedsTheReport(t *testing.T) {
	fortests.Strict(t)
	db := newTestDB(t)
	src := ftables.DBSource(db, "alpha", database.DBTypeSQLite)
	entry := gtables.NewJobQueueEntry(src)
	if err := entry.CreateTableWithDBType(db, "alpha", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	for no, report := range map[int]int{1: 6, 2: 0} {
		e := gtables.NewJobQueueEntry(src)
		e.Entry_no, e.Printout, e.Printout_file_name, e.Printout_report_id = no, []byte("%PDF-1.7"), types.NewText("x.pdf"), report
		err := trusted.Run(func() error { return e.InsertOrError(false) })
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(fcodeunits.ClearCurrentContext)
	show := func(perms map[string]session.TablePermission, super bool, no int) error {
		fcodeunits.SetCurrentContext("KARI", "KARI", "alpha", "en-US")
		fcodeunits.SetCurrentAccess(&session.Session{UserID: "KARI", Company: "alpha", HasRoles: true, IsSuper: super, Permissions: perms})
		e := gtables.NewJobQueueEntry(src)
		e.Entry_no = no
		_, err := JobQueueEntryShowPrintout(e)
		return err
	}
	reader := map[string]session.TablePermission{"JOB_QUEUE_ENTRY": {Read: true, Modify: true}}
	if show(reader, false, 1) == nil {
		t.Error("a user without Execute on report 6 saw its printout")
	}
	runner := map[string]session.TablePermission{"JOB_QUEUE_ENTRY": {Read: true, Modify: true}, session.ObjectKey(session.ObjectReport, 6): {Execute: true}}
	if err := show(runner, false, 1); err != nil {
		t.Errorf("a user with Execute on report 6: %v", err)
	}
	if show(runner, false, 2) == nil {
		t.Error("a printout without its report shown to a user who is not SUPER")
	}
	if err := show(nil, true, 2); err != nil {
		t.Errorf("SUPER, a printout without its report: %v", err)
	}
}
