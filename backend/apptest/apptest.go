// Package apptest gives an extension app's Go tests a company to work in: every test gets its
// own database (pure-Go SQLite in a temporary file — no C compiler, no container, no network)
// with all the application's tables, the company record and, if asked for, the demo data of
// routine 901. The app's Register is installed once per test program, so its triggers run.
//
//	func TestTierFollowsPoints(t *testing.T) {
//		c := apptest.New(t, apptest.App(appID, Register))
//		cust := gtables.NewCustomer(c)
//		cust.No = "C1"
//		…
//	}
//
// The company is a record source (gtables.New<Table>(c)). The test's goroutine runs as the
// user TEST in the company (routines, UserId, WorkDate). Tests with different apps or options
// must not run in parallel (t.Parallel): the installed apps and the user context are the
// program's. Only for tests: the app audit refuses this package in an app's other code.
package apptest

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite" // the pure-Go SQLite driver ("sqlite")

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"  // the base application's page triggers
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables" // the base application's table logic
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/projectroot"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/reportlayout"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

const (
	// CompanyName: the company every test works in
	CompanyName = "test"
	// UserID: the user the test's goroutine runs as
	UserID = "TEST"
	// Language: the language of the test user's texts and messages
	Language = "en-US"
)

// useBaseFiles: the definitions, report layouts and translations are read from the base
// application this package belongs to — the merged one the app is tested with —, not from the
// app's folder, where its tests run. The app's own translations and report layouts are read
// over them, so one changed in the app counts without merging again.
var useBaseFiles = sync.OnceValue(func() error {
	_, file, _, ok := runtime.Caller(0)
	base := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if ok {
		_, err := os.Stat(filepath.Join(base, "backend", "definitions"))
		ok = err == nil
	}
	if !ok {
		return nil // built without source paths (-trimpath): the files are searched for as usual
	}
	projectroot.Set(base)
	own, err := projectroot.Nearest()
	if err != nil || own == base {
		return nil
	}
	reportlayout.SetOverlay(filepath.Join(own, "custom", "reports"))
	translations := filepath.Join(own, "translations")
	_, err = os.Stat(translations)
	if err != nil {
		return nil // an app without texts
	}
	return i18n.GetInstance().LoadDir(translations)
})

// Option sets up a test company (App, Demo, Today)
type Option func(*config)

type config struct {
	apps  []app
	demo  string
	today time.Time
}

type app struct {
	id       string
	register func()
}

// App installs an app (its id from application.yaml and its Register): its logic runs in the
// company. An app is installed once per test program; a test that does not name it runs with
// it disabled.
func App(id string, register func()) Option {
	return func(c *config) {
		c.apps = append(c.apps, app{strings.ToLower(id), register})
	}
}

// Demo fills the company with the demo data of routine 901 — "SMALL", "SMALL VAT", "LARGE" …,
// as its job parameter. Made once per test program (with the apps installed, so their
// triggers run on it, and per parameter and date) and copied for each test: the first test
// takes a few seconds, the others milliseconds.
func Demo(parameter string) Option {
	return func(c *config) {
		c.demo = strings.ToUpper(strings.TrimSpace(parameter))
	}
}

// Today sets the date the demo data is made around and the test user's work date; without it
// the current date (tests that check dates set it, so they do not depend on the day they run)
func Today(date time.Time) Option {
	return func(c *config) {
		c.today = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.Local)
	}
}

// Company is a test's company: a record source for the generated records
// (gtables.NewCustomer(c)) with its own database
type Company struct {
	db *sql.DB
}

// GetDB is the company's database (ftables.Source)
func (c *Company) GetDB() database.Executor { return c.db }

// GetCompany is the company's name (ftables.Source)
func (c *Company) GetCompany() string { return CompanyName }

// GetDBType is the database type, SQLite (ftables.Source)
func (c *Company) GetDBType() database.DBType { return database.DBTypeSQLite }

// DB is the company's database, for code that takes one (transactions, reports)
func (c *Company) DB() *sql.DB { return c.db }

// RunRoutine runs a routine as a page does, on the page's record (nil: none, as from the main
// menu). Nobody answers its questions: RoutineRun.Interactive is false. The message it ends with
// is result.Dialog.Message.
func (c *Company) RunRoutine(id int, record any) (fcodeunits.Result, error) {
	factory, ok := codeunits.Get(id)
	if !ok {
		return fcodeunits.Result{}, fmt.Errorf("routine %d is not registered", id)
	}
	if !codeunits.Enabled(id) {
		return fcodeunits.Result{}, apperrors.AppDisabled()
	}
	return factory(c.db, c.GetCompany(), c.GetDBType()).Run(record)
}

// RunJob runs a routine as a job of the Job Queue with this Parameter; the job (No. APPTEST) and
// its log entries are in the company's Job Queue
func (c *Company) RunJob(id int, parameter string) (fcodeunits.Result, error) {
	job := gtables.NewJobQueue(c)
	found := job.Get(types.Code(jobNo))
	job.No = jobNo
	job.Description = jobNo
	job.Object_type_to_run = gtables.JobQueue_Object_type_to_run.Codeunit
	job.Object_id_to_run = id
	job.Parameter = types.Text(parameter)
	var err error
	if found {
		err = job.ModifyOrError(true)
	} else {
		err = job.InsertOrError(true)
	}
	if err != nil {
		return fcodeunits.Result{}, err
	}
	return codeunits.RunJobQueue(job)
}

// OnAfterGetRecord runs the page's OnAfterGetRecord triggers for a record, as a page that shows
// it does, and returns the page: the calculated fields (Values) and the fields switched (States)
func (c *Company) OnAfterGetRecord(pageID int, rec ftables.Table) (*pages.Control, error) {
	return pages.RunAfterGetRecordControl(pageID, rec)
}

// OnNewRecord starts a new record on the page: rec gets its table's initial values, then the
// page's OnNewRecord triggers run. xRec is the record above it (nil: none).
func (c *Company) OnNewRecord(pageID int, rec, xRec ftables.Table) error {
	rec.InitRecord()
	below := xRec != nil
	if !below {
		var err error
		xRec, err = c.pageRecord(pageID)
		if err != nil {
			return err
		}
	}
	return pages.RunNewRecord(pageID, rec, xRec, below)
}

// OnOpenPage opens the page with these parameters (nil: none): its OnOpenPage triggers run, and
// the page has the parameters (Params), the filters (Filters) and the pick (Selection) they set
func (c *Company) OnOpenPage(pageID int, params map[string]string) (*pages.Open, error) {
	rec, err := c.pageRecord(pageID)
	if err != nil {
		return nil, err
	}
	return pages.RunOpenPage(pageID, rec, params)
}

// pageRecord is an empty record of the page's table
func (c *Company) pageRecord(pageID int) (ftables.Table, error) {
	page, err := pages.GetRegistry().GetPage(pageID)
	if err != nil {
		return nil, err
	}
	factory, ok := gtables.GetTableFactory(page.Page.SourceTable)
	if !ok {
		return nil, fmt.Errorf("page %d: no table %s", pageID, page.Page.SourceTable)
	}
	rec := factory()
	rec.InitWithDBType(c.db, c.GetCompany(), c.GetDBType())
	return rec, nil
}

// jobNo is the No. of the job RunJob runs
const jobNo = "APPTEST"

var (
	installMu sync.Mutex
	installed = map[string]bool{}

	templatesMu sync.Mutex
	templates   = map[string][]byte{}

	opened atomic.Int64
)

// New makes a test's company: a database of its own, removed when the test ends
func New(t testing.TB, opts ...Option) *Company {
	t.Helper()
	cfg := config{}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.today.IsZero() {
		Today(time.Now())(&cfg)
	}
	err := useBaseFiles()
	if err != nil {
		t.Fatalf("apptest: reading the app's translations: %v", err)
	}
	enableApps(cfg.apps)

	data, err := template(cfg)
	if err != nil {
		t.Fatalf("apptest: making the test company: %v", err)
	}
	path := filepath.Join(t.TempDir(), fmt.Sprintf("company%d.db", opened.Add(1)))
	err = os.WriteFile(path, data, 0o600)
	if err != nil {
		t.Fatalf("apptest: %v", err)
	}
	db, err := openDB(path)
	if err != nil {
		t.Fatalf("apptest: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	runAsTestUser()
	fcodeunits.SetCurrentWorkDate(types.NewDateFromTime(cfg.today))
	t.Cleanup(fcodeunits.ClearCurrentContext)
	return &Company{db: db}
}

// runAsTestUser: the goroutine runs as the test's user, who is SUPER in the company (with
// nobody logged in, what needs a permission is refused)
func runAsTestUser() {
	fcodeunits.SetCurrentContext(UserID, "Test User", CompanyName, Language)
	access := &session.Session{UserID: UserID, Company: CompanyName}
	access.SetPermissions(true, true, nil)
	fcodeunits.SetCurrentAccess(access)
}

// enableApps installs the test's apps not installed yet and disables the others installed
// before (an app is installed once per program)
func enableApps(apps []app) {
	installMu.Lock()
	defer installMu.Unlock()
	wanted := map[string]bool{}
	for _, a := range apps {
		wanted[a.id] = true
		if installed[a.id] {
			continue
		}
		extensions.Install(a.id, a.register)
		installed[a.id] = true
	}
	var off []string
	for id := range installed {
		if !wanted[id] {
			off = append(off, id)
		}
	}
	extensions.SetDisabled(off...)
}

// template returns the database file of a new company with these options, made once
func template(cfg config) ([]byte, error) {
	ids := make([]string, 0, len(cfg.apps))
	for _, a := range cfg.apps {
		ids = append(ids, a.id)
	}
	slices.Sort(ids)
	key := strings.Join(ids, ",") + "|" + cfg.demo
	if cfg.demo != "" {
		key += "|" + cfg.today.Format(time.DateOnly)
	}
	templatesMu.Lock()
	defer templatesMu.Unlock()
	data, ok := templates[key]
	if ok {
		return data, nil
	}
	data, err := makeTemplate(cfg)
	if err != nil {
		return nil, err
	}
	templates[key] = data
	return data, nil
}

// makeTemplate makes the company in a temporary file and returns the file
func makeTemplate(cfg config) ([]byte, error) {
	dir, err := os.MkdirTemp("", "apptest")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "template.db")
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	// the table sync and the demo log every table and total they make: not in the test output
	out := log.Writer()
	log.SetOutput(io.Discard)
	err = createCompany(db, cfg)
	log.SetOutput(out)
	closeErr := db.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return os.ReadFile(path)
}

// createCompany creates the global tables and the company's, the company record and the demo
func createCompany(db *sql.DB, cfg config) error {
	err := createTables(db)
	if err != nil {
		return err
	}
	company := gtables.NewCompany(&Company{db: db})
	company.Name = types.Text(CompanyName)
	company.Display_name = types.Text("Test Company")
	err = trusted.Run(func() error { return company.InsertOrError(false) })
	if err != nil {
		return err
	}
	if cfg.demo == "" {
		return nil
	}
	runAsTestUser()
	fcodeunits.SetCurrentWorkDate(types.NewDateFromTime(cfg.today))
	defer fcodeunits.ClearCurrentContext()
	_, err = codeunits.CreateDemoData(db, CompanyName, database.DBTypeSQLite, cfg.demo, cfg.today)
	if err != nil {
		return fmt.Errorf("demo data %s: %w", cfg.demo, err)
	}
	return nil
}

// createTables creates every table of the application: the global ones once, the company's
// with the company's name
func createTables(db *sql.DB) error {
	names := gtables.ListTableNames()
	slices.Sort(names)
	done := map[string]bool{}
	for _, name := range names {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			continue
		}
		table := factory()
		creator, ok := table.(interface {
			CreateTableWithDBType(db database.Executor, company string, dbType database.DBType) error
			IsGlobal() bool
		})
		if !ok || done[table.GetTableName()] {
			continue
		}
		done[table.GetTableName()] = true
		company := CompanyName
		if creator.IsGlobal() {
			company = ""
		}
		err := creator.CreateTableWithDBType(db, company, database.DBTypeSQLite)
		if err != nil {
			return fmt.Errorf("%s: %w", table.GetTableName(), err)
		}
	}
	return nil
}

// openDB opens a company's database file: one connection (SQLite writes one at a time), the
// journal in memory (rollbacks work) and no syncing to disk — a test's database is thrown away
func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(memory)&_pragma=synchronous(off)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}
