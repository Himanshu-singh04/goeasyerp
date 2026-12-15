package scheduler

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// funcCodeunit runs a function
type funcCodeunit struct{ run func() }

func (funcCodeunit) ID() int             { return 0 }
func (funcCodeunit) Name() string        { return "func" }
func (funcCodeunit) SourceTable() string { return "" }
func (funcCodeunit) UsesProgress() bool  { return false }
func (c funcCodeunit) Run(interface{}) (fcodeunits.Result, error) {
	c.run()
	return fcodeunits.Result{Success: true}, nil
}

func registerFunc(id int, name string, run func()) {
	codeunits.Register(id, name, func(database.Executor, string, database.DBType) fcodeunits.Codeunit {
		return funcCodeunit{run}
	})
}

// crashReport writes a customer in its transaction and panics
type crashReport struct{}

func (crashReport) Definition() *reports.Definition {
	return &reports.Definition{Transaction: true, OnPreReport: func(run *reports.Run) error {
		cust := gtables.NewCustomer(run)
		cust.No = "CRASH"
		err := cust.InsertOrError(false)
		if err != nil {
			return err
		}
		panic("report crash")
	}}
}

func newCompanyDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	err = tables.CreateCompanyTables(db, testCompany, database.DBTypeSQLite)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// seedObjectJob inserts a due job of an object; jobs run in the order of their numbers
func seedObjectJob(t *testing.T, db *sql.DB, no string, objectType gtables.JobQueueObject_type_to_run, id int) {
	t.Helper()
	seedJob(t, db, no, gtables.JobQueue_Recurrence.Hourly, 0)
	job := getJob(t, db, no)
	job.Object_type_to_run = objectType
	job.Object_id_to_run = id
	if !job.Modify(false) {
		t.Fatalf("modify %s", no)
	}
}

// errorEntry is the message of the job's last log entry, which must be an error
func errorEntry(t *testing.T, db *sql.DB, no string) string {
	t.Helper()
	entry := gtables.NewJobQueueEntry(ftables.DBSource(db, testCompany, database.DBTypeSQLite))
	entry.SetRange("job_queue_no", types.Code(no))
	if !entry.FindLast() {
		t.Errorf("%s: no log entry", no)
		return ""
	}
	if entry.Status != gtables.JobQueueEntry_Status.Error {
		t.Errorf("%s: log entry status %v", no, entry.Status)
	}
	return entry.Error_message.String()
}

// A job that panics goes to Error with a log entry, its transaction is rolled back, and the jobs
// after it run in the same pass
func TestCrashingJobGoesToError(t *testing.T) {
	db := newCompanyDB(t)
	ran := 0
	registerFunc(99970, "crash-test", func() { panic("boom") })
	registerFunc(99971, "after-crash-test", func() { ran++ })
	reports.Register(99970, "crash-test", func() reports.Report { return crashReport{} })
	objectType := gtables.JobQueue_Object_type_to_run
	seedObjectJob(t, db, "A-CRASH", objectType.Codeunit, 99970)
	seedObjectJob(t, db, "B-REPORT", objectType.Report, 99970)
	seedObjectJob(t, db, "C-AFTER", objectType.Codeunit, 99971)

	s := &Scheduler{db: db, dbType: database.DBTypeSQLite, mailer: &mockSender{}}
	s.processCompany(testCompany)

	for no, want := range map[string]string{"A-CRASH": "boom", "B-REPORT": "report crash"} {
		job := getJob(t, db, no)
		if job.Status != gtables.JobQueue_Status.Error {
			t.Errorf("%s: status %v, want Error", no, job.Status)
		}
		message := errorEntry(t, db, no)
		if !strings.Contains(message, want) {
			t.Errorf("%s: logged %q, want %q in it", no, message, want)
		}
	}
	after := getJob(t, db, "C-AFTER")
	if ran != 1 || after.Status != gtables.JobQueue_Status.Ready {
		t.Errorf("the job after the crash ran %d times, status %v", ran, after.Status)
	}
	cust := gtables.NewCustomer(ftables.DBSource(db, testCompany, database.DBTypeSQLite))
	if cust.Get("CRASH") {
		t.Error("the crashed report's customer was saved")
	}
}

// The routines and reports of a disabled app do not run from the Job Queue: the job goes to
// Error and its log says why; Run on the page refuses them too. Enabled again, they run.
func TestDisabledAppsJobsDoNotRun(t *testing.T) {
	db := newCompanyDB(t)
	const appID = "scheduler-test-app"
	ran := 0
	extensions.Install(appID, func() {
		registerFunc(99972, "app-routine-test", func() { ran++ })
		reports.Register(99972, "app-report-test", func() reports.Report { return countReport{&ran} })
	})
	extensions.SetDisabled(appID)
	t.Cleanup(func() { extensions.SetDisabled() })
	objectType := gtables.JobQueue_Object_type_to_run
	seedObjectJob(t, db, "ROUTINE", objectType.Codeunit, 99972)
	seedObjectJob(t, db, "REPORT", objectType.Report, 99972)

	s := &Scheduler{db: db, dbType: database.DBTypeSQLite, mailer: &mockSender{}}
	s.processCompany(testCompany)
	for _, no := range []string{"ROUTINE", "REPORT"} {
		job := getJob(t, db, no)
		if job.Status != gtables.JobQueue_Status.Error {
			t.Errorf("%s: status %v, want Error", no, job.Status)
		}
		message := errorEntry(t, db, no)
		if !strings.Contains(message, "disabled") {
			t.Errorf("%s: logged %q", no, message)
		}
		_, err := codeunits.RunJobQueue(&job)
		if err == nil {
			t.Errorf("%s: Run was not refused", no)
		}
	}
	if ran != 0 {
		t.Fatalf("a disabled app's jobs ran %d times", ran)
	}

	extensions.SetDisabled()
	for _, no := range []string{"ROUTINE", "REPORT"} {
		job := getJob(t, db, no)
		s.runJob(testCompany, &job)
	}
	if ran != 2 {
		t.Errorf("enabled again: %d runs, want 2", ran)
	}
}

type countReport struct{ ran *int }

func (r countReport) Definition() *reports.Definition {
	return &reports.Definition{OnPreReport: func(*reports.Run) error { *r.ran++; return nil }}
}
