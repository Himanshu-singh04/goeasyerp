package codeunits

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"runtime/debug"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Routine is a routine of an extension app: a function the user starts from the main menu or a
// page (run_object: "codeunit:<number>") or schedules in the Job Queue. The app registers it in
// its Register:
//
//	codeunits.RegisterRoutine(codeunits.Routine{ID: 50210, Name: "Expire Points", Run: expirePoints})
//
//	func expirePoints(run *codeunits.RoutineRun) error {
//		return run.Transaction(func() error {
//			cust := gtables.NewCustomer(run)
//			…
//			run.Message(run.Text("EXPIRED", count))
//			return nil
//		})
//	}
//
// Its caption and texts are in translations/<language>/codeunits.yaml: codeunits.<number>.caption
// and codeunits.<number>.texts.<key>.
type Routine struct {
	ID   int    // a number of the app's object series
	Name string // its English name, shown where the caption has no translation
	// Table: the routine works on a record of this table — run from a page of the table, its
	// RoutineRun.Record is the page's current record (blank: the routine takes no record)
	Table string
	// Run does the work; an error stops it and is shown to the user
	Run func(run *RoutineRun) error
}

// RegisterRoutine registers an app's routine; a number registered twice, or a routine without a
// number or function, is a programming error
func RegisterRoutine(routine Routine) {
	if routine.ID == 0 || routine.Run == nil {
		panic(fmt.Sprintf("routine %d %q needs a number and a Run function", routine.ID, routine.Name))
	}
	register(routine.ID, routine.Name, func(db database.Executor, company string, dbType database.DBType) fcodeunits.Codeunit {
		return &routineCodeunit{routine: routine, db: db, company: company, dbType: dbType}
	}, 1)
}

// RoutineRun is one run of an app's routine. It is a record source: gtables.NewCustomer(run)
// opens the customers in the run's company and, inside Transaction, in its transaction.
type RoutineRun struct {
	id        int
	db        database.Executor
	company   string
	dbType    database.DBType
	record    any
	parameter string
	message   string
	refresh   bool
	openPage  *fcodeunits.PageLink
}

// GetDB, GetCompany and GetDBType make the run a record source
func (r *RoutineRun) GetDB() database.Executor   { return r.db }
func (r *RoutineRun) GetCompany() string         { return r.company }
func (r *RoutineRun) GetDBType() database.DBType { return r.dbType }

// Interactive reports whether a user follows the run and can be asked (Confirm, StrMenu,
// RequestInput); false in a scheduled run
func (r *RoutineRun) Interactive() bool { return system.GuiAllowed() }

// Record is the record the routine runs on — a pointer to a record of its Table
// (run.Record().(*gtables.Customer)): the page's current record as it is stored, a blank one when
// the page has none or the routine was started from the main menu. nil without a Table, and when
// the Job Queue runs the routine.
func (r *RoutineRun) Record() any { return r.record }

// Parameter is the Parameter of the Job Queue's job ("" when a page or the menu ran the routine)
func (r *RoutineRun) Parameter() string { return r.parameter }

// Text is a text of the routine (codeunits.<number>.texts.<key>) in the user's language, filled
// in with StrSubstNo
func (r *RoutineRun) Text(key string, values ...any) string {
	text := i18n.GetInstance().Translate(fmt.Sprintf("codeunits.%d.texts.%s", r.id, key), fcodeunits.CurrentLanguage())
	return system.StrSubstNo(text, values...)
}

// Message sets the message shown when the routine is done (filled in with StrSubstNo; pass a
// translated text — Text gives the routine's own)
func (r *RoutineRun) Message(text string, values ...any) {
	r.message = system.StrSubstNo(text, values...)
}

// Refresh: the page the routine ran from reads its data again afterwards
func (r *RoutineRun) Refresh() { r.refresh = true }

// OpenPage: the browser opens this page when the routine is done
func (r *RoutineRun) OpenPage(link *fcodeunits.PageLink) { r.openPage = link }

// Transaction runs fn as one unit: everything it wrote is saved when it returns nil and undone
// when it returns an error (or panics). Open the records inside it, from the run; the run's Record
// works in the transaction too. Ask the user before it, never inside: what it changed stays locked
// for the others until it ends. Inside another transaction fn is part of that one.
func (r *RoutineRun) Transaction(fn func() error) error {
	if _, ok := r.db.(*sql.DB); !ok {
		return fn()
	}
	db := r.db
	tx, err := ftables.BeginTransaction(db)
	if err != nil {
		return err
	}
	r.db = tx
	rec, hasRecord := r.record.(interface{ SetDB(database.Executor) })
	if hasRecord {
		rec.SetDB(tx)
	}
	finished := false
	defer func() {
		if !finished { // fn panicked
			_ = ftables.Rollback(tx)
		}
		r.db = db
		if hasRecord {
			rec.SetDB(db)
		}
	}()
	err = fn()
	finished = true
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}

// routineCodeunit runs an app's routine as the base application's are run
type routineCodeunit struct {
	routine Routine
	db      database.Executor
	company string
	dbType  database.DBType
}

func (c *routineCodeunit) ID() int             { return c.routine.ID }
func (c *routineCodeunit) Name() string        { return c.routine.Name }
func (c *routineCodeunit) SourceTable() string { return c.routine.Table }
func (c *routineCodeunit) UsesProgress() bool  { return true } // it may ask and show its progress

// Run runs the routine on the page's record, or as a job of the Job Queue, whose run it logs
func (c *routineCodeunit) Run(record interface{}) (fcodeunits.Result, error) {
	run := &RoutineRun{id: c.routine.ID, db: c.db, company: c.company, dbType: c.dbType}
	job, fromJobQueue := record.(*gtables.JobQueue)
	if fromJobQueue && c.SourceTable() != gtables.JobQueueTableName {
		run.parameter = job.Parameter.String()
	} else {
		fromJobQueue = false
		run.record = record
	}
	start := types.Now()
	err := c.runSafely(run)
	if fromJobQueue {
		logErr := c.logJob(job, err, start)
		if err == nil && logErr != nil {
			return fcodeunits.Result{}, logErr
		}
	}
	if err != nil {
		return fcodeunits.Result{}, err
	}
	result := fcodeunits.Result{Success: true}
	if run.message != "" {
		result = fcodeunits.Message(run.message)
	}
	result.Refresh = run.refresh
	result.OpenPage = run.openPage
	return result, nil
}

// runSafely runs the routine; one that panics fails with an error, as any other
func (c *routineCodeunit) runSafely(run *RoutineRun) (err error) {
	defer func() {
		r := recover()
		if r != nil {
			log.Printf("routine %d %s panicked: %v\n%s", c.routine.ID, c.routine.Name, r, debug.Stack())
			err = fmt.Errorf("routine %d crashed: %v", c.routine.ID, r)
		}
	}()
	return c.routine.Run(run)
}

// logJob writes the job's log entry
func (c *routineCodeunit) logJob(job *gtables.JobQueue, runErr error, start types.DateTime) error {
	if runErr == nil {
		return CreateJobQueueEntry(c.db, c.company, c.dbType, job, gtables.JobQueueEntry_Status.Success, "", start)
	}
	message := runErr.Error()
	var appErr *apperrors.AppError
	if errors.As(runErr, &appErr) {
		message = appErr.Message(fcodeunits.CurrentLanguage())
	}
	return CreateJobQueueEntry(c.db, c.company, c.dbType, job, gtables.JobQueueEntry_Status.Error, system.CopyStr(message, 1, 250), start)
}
