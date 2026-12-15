package codeunits

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// An app's routine: the page's record, its transaction (saved, undone on an error and on a
// panic), its result, and as a job the parameter and the log entry
func TestRoutine(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	err = tables.CreateCompanyTables(db, "c1", database.DBTypeSQLite)
	if err != nil {
		t.Fatal(err)
	}
	src := ftables.DBSource(db, "c1", database.DBTypeSQLite)
	cust := gtables.NewCustomer(src)
	cust.No = "C1"
	err = cust.InsertOrError(false)
	if err != nil {
		t.Fatal(err)
	}

	var after func() error // what the routine does after its writes
	var parameter string
	RegisterRoutine(Routine{ID: 99960, Name: "Routine Test", Table: gtables.CustomerTableName, Run: func(run *RoutineRun) error {
		parameter = run.Parameter()
		if run.Interactive() {
			t.Error("interactive without a dialog")
		}
		err := run.Transaction(func() error {
			other := gtables.NewCustomer(run)
			other.No = "C2"
			err := other.InsertOrError(false)
			if err != nil {
				return err
			}
			rec, ok := run.Record().(*gtables.Customer)
			if ok {
				rec.Name = "Changed"
				err = rec.ModifyOrError(false)
				if err != nil {
					return err
				}
			}
			// a transaction inside is part of this one
			return run.Transaction(func() error { return after() })
		})
		if err != nil {
			return err
		}
		run.Message("done %1", 7)
		run.Refresh()
		run.OpenPage(&fcodeunits.PageLink{PageID: 21, Key: "C1"})
		return nil
	}})
	if List()[99960] != "Routine Test" {
		t.Errorf("listed as %q", List()[99960])
	}

	saved := func() bool {
		t.Helper()
		other := gtables.NewCustomer(src)
		stored := gtables.NewCustomer(src)
		if !stored.Get("C1") {
			t.Fatal("no C1")
		}
		both := other.Get("C2")
		if both != (stored.Name == "Changed") {
			t.Errorf("C2 saved %v, C1's name %q: not one unit", both, stored.Name)
		}
		return both
	}

	after = func() error { return errors.New("refused") }
	_, err = Run(99960, cust)
	if err == nil || err.Error() != "refused" || saved() {
		t.Errorf("error: %v, saved %v", err, saved())
	}
	after = func() error { panic("boom") }
	_, err = Run(99960, cust)
	if err == nil || !strings.Contains(err.Error(), "boom") || saved() {
		t.Errorf("panic: %v, saved %v", err, saved())
	}

	job := gtables.NewJobQueue(src)
	job.No = "JOB"
	job.Object_id_to_run = 99960
	job.Parameter = "KEEP=3"
	after = func() error { return apperrors.AppDisabled() }
	_, err = RunJobQueue(job)
	entry := gtables.NewJobQueueEntry(src)
	if err == nil || !entry.FindLast() || entry.Status != gtables.JobQueueEntry_Status.Error ||
		entry.Error_message != types.Text(apperrors.AppDisabled().Message("en-US")) {
		t.Errorf("failed job: %v, entry %v %q", err, entry.Status, entry.Error_message)
	}

	after = func() error { return nil }
	cust = gtables.NewCustomer(src)
	if !cust.Get("C1") {
		t.Fatal("no C1")
	}
	result, err := Run(99960, cust)
	if err != nil || result.Dialog == nil || result.Dialog.Message != "done 7" || !result.Refresh || result.OpenPage == nil || !saved() {
		t.Errorf("run: %+v, %v", result, err)
	}
	if parameter != "" {
		t.Errorf("parameter %q without a job", parameter)
	}
	if _, inDB := cust.GetDB().(*sql.DB); !inDB {
		t.Error("the page's record stays in the ended transaction")
	}

	other := gtables.NewCustomer(src)
	if !other.Get("C2") || !other.Delete(false) {
		t.Fatal("delete C2")
	}
	_, err = RunJobQueue(job)
	if err != nil || parameter != "KEEP=3" {
		t.Errorf("job: %v, parameter %q", err, parameter)
	}
	if !entry.FindLast() || entry.Entry_no != 2 || entry.Status != gtables.JobQueueEntry_Status.Success || entry.Job_queue_no != "JOB" {
		t.Errorf("job entry %d %v %q", entry.Entry_no, entry.Status, entry.Job_queue_no)
	}
}

// A routine without a function or with a number already taken stops the start
func TestRegisterRoutineChecks(t *testing.T) {
	for name, routine := range map[string]Routine{
		"no function": {ID: 99961, Name: "No Function"},
		"taken":       {ID: HelloWorldID, Name: "Taken", Run: func(*RoutineRun) error { return nil }},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: registered", name)
				}
			}()
			RegisterRoutine(routine)
		}()
	}
}
