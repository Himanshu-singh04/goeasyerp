package tables

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/appaudit"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
	"github.com/hansjlachmann/goeasyerp/internal/trusted/fortests"
)

// protectedDB: a database with every protected table, and the checks as in production
func protectedDB(t *testing.T) *sql.DB {
	t.Helper()
	fortests.Strict(t)
	db := newTestDB(t)
	for id := range gtables.ProtectedTables() {
		rec, _ := gtables.NewRecordByID(id)
		err := rec.(interface {
			CreateTableWithDBType(database.Executor, string, database.DBType) error
		}).CreateTableWithDBType(db, "a", database.DBTypeSQLite)
		if err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// asUser: the test's goroutine works as the user in company a
func asUser(t *testing.T, id string, super bool, permissions map[string]session.TablePermission) {
	t.Helper()
	access := &session.Session{UserID: id, Company: "a"}
	access.SetPermissions(true, super, permissions)
	fcodeunits.SetCurrentContext(id, id, "a", "en-US")
	fcodeunits.SetCurrentAccess(access)
	t.Cleanup(fcodeunits.ClearCurrentContext)
}

// Every protected table refuses each kind of write without triggers — by code without a user and
// by a user without rights
func TestProtectedTablesRefuseWrites(t *testing.T) {
	db := protectedDB(t)
	check := func(who string) {
		t.Helper()
		for id, name := range gtables.ProtectedTables() {
			open := func() ftables.Table {
				rec, _ := gtables.NewRecordByID(id)
				rec.InitWithDBType(db, "a", database.DBTypeSQLite)
				if job, ok := rec.(*gtables.JobQueue); ok {
					job.Object_id_to_run = 902 // a job needs the right to run what it runs
				}
				return rec
			}
			if open().Insert(false) {
				t.Errorf("%s: %s: Insert(false) was allowed", who, name)
			}
			// a record is there: the other writes
			seed := open()
			if token, ok := seed.(*gtables.APIToken); ok {
				token.Expires_at = types.Today() // required: NOT NULL
			}
			if err := trusted.Run(func() error { return seed.InsertOrError(false) }); err != nil {
				t.Fatalf("%s: internal insert: %v", name, err)
			}
			all := open().(interface {
				ModifyAll(string, interface{}) int
				DeleteAll() int
				Count() int
			})
			field := seed.GetFields()[len(seed.GetFields())-1].Name
			if n := all.ModifyAll(field, nil); n != 0 {
				t.Errorf("%s: %s: ModifyAll changed %d", who, name, n)
			}
			if n := all.DeleteAll(); n != 0 || all.Count() != 1 {
				t.Errorf("%s: %s: DeleteAll deleted %d", who, name, n)
			}
			// the Job Queue's records are deleted by whoever may delete them (the table API)
			if name != "JobQueue" && seed.Delete(false) {
				t.Errorf("%s: %s: Delete(false) was allowed", who, name)
			}
			_ = trusted.Run(func() error { all.DeleteAll(); return nil })
		}
	}
	check("no user")
	asUser(t, "CLERK", false, nil)
	check("a user without rights")
}

// The app audit closes the same tables to apps
func TestProtectedTablesClosedToApps(t *testing.T) {
	var protected []string
	for _, name := range gtables.ProtectedTables() {
		protected = append(protected, name)
	}
	slices.Sort(protected)
	closed := appaudit.ClosedRecords()
	slices.Sort(closed)
	if !slices.Equal(protected, closed) {
		t.Errorf("protected tables %v\nclosed to apps %v (appaudit closedRecords)", protected, closed)
	}
}

// handledLogic: an app's logic that skips the base's triggers
type handledLogic struct{ ran *bool }

func (l handledLogic) OnBeforeInsert(_ *gtables.UserMember, handled *bool) error {
	*l.ran = true
	*handled = true
	return nil
}

// An app's logic does not run on a protected table, and skipping triggers skips no check
func TestProtectedTableAppLogic(t *testing.T) {
	db := protectedDB(t)
	ran := false
	extensions.Install("app-protected", func() { gtables.RegisterUserMemberLogic(handledLogic{&ran}) })
	asUser(t, "CLERK", false, nil)
	member := gtables.NewUserMember(ftables.DBSource(db, "", database.DBTypeSQLite))
	member.User_id, member.Role_id = "CLERK", "SUPER"
	if member.Insert(true) || ran {
		t.Errorf("inserted, or the app's logic ran (%v)", ran)
	}
	member.SetLogic(handledLogic{&ran})
	if member.Insert(true) {
		t.Error("handled skipped the check")
	}
	if err := member.TriggerError(); err == nil || !strings.Contains(err.Error(), "SUPER") {
		t.Errorf("error %v", err)
	}
}

// A user is changed by its number in the database, not by the record the code starts from
func TestUserChangedWithoutReading(t *testing.T) {
	db := protectedDB(t)
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	_ = trusted.Run(func() error {
		for _, m := range [][3]string{{"ADMIN", "SUPER", ""}, {"CSUPER", "SUPER", "a"}, {"VICTIM", "CLERK", "b"}} {
			user := gtables.NewUser(src)
			user.User_id = types.Code(m[0])
			member := gtables.NewUserMember(src)
			member.User_id, member.Role_id, member.Company = types.Code(m[0]), types.Code(m[1]), types.Text(m[2])
			if !user.Insert(false) || !member.Insert(false) {
				t.Fatal("setup")
			}
		}
		return nil
	})
	take := func() bool {
		user := gtables.NewUser(src) // not read: no old values
		user.User_id = "VICTIM"
		user.Password_hash = "mine"
		return user.Modify(false)
	}
	asUser(t, "CSUPER", true, nil)
	if take() {
		t.Error("a SUPER user of another company took the user over")
	}
	asUser(t, "ADMIN", true, nil)
	if !take() {
		t.Error("a SUPER user of all companies was refused")
	}
	// creating a user takes the permission
	create := func(id string) bool {
		user := gtables.NewUser(src)
		user.User_id = types.Code(id)
		return user.Insert(false)
	}
	asUser(t, "CLERK", false, nil)
	if create("NEW1") {
		t.Error("a user without the permission created a user")
	}
	asUser(t, "CLERK", false, map[string]session.TablePermission{"USER": {Insert: true}})
	if !create("NEW2") {
		t.Error("a user with the permission was refused")
	}
}

// A job always runs as the user who saved it, also written without triggers
func TestJobRunsAsItsSaver(t *testing.T) {
	db := protectedDB(t)
	src := ftables.DBSource(db, "a", database.DBTypeSQLite)
	asUser(t, "CLERK", false, map[string]session.TablePermission{"CODEUNIT 902": {Execute: true}})
	job := gtables.NewJobQueue(src)
	job.No, job.User_id, job.Object_id_to_run = "J1", "ADMIN", 902
	if err := job.InsertOrError(false); err != nil {
		t.Fatal(err)
	}
	if job.User_id != "CLERK" {
		t.Errorf("the job runs as %s", job.User_id)
	}
	job.User_id = "ADMIN"
	if err := job.ModifyOrError(false); err != nil {
		t.Fatal(err)
	}
	stored := gtables.NewJobQueue(src)
	if !stored.Get("J1") || stored.User_id != "CLERK" {
		t.Errorf("stored: the job runs as %s", stored.User_id)
	}
	job.Object_id_to_run = 901
	if job.Modify(false) {
		t.Error("a routine the user may not run was scheduled")
	}
}

// A company's name is checked at every write; the names there are stay
func TestCompanyNameChecked(t *testing.T) {
	db := protectedDB(t)
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	asUser(t, "ADMIN", true, nil)
	insert := func(name string) (*gtables.Company, bool) {
		rec := gtables.NewCompany(src)
		rec.Name = types.Text(name)
		return rec, rec.Insert(false)
	}
	for _, name := range []string{`x" ON "User" (user_id); --`, "a$b", "æøå", "x"} {
		if _, ok := insert(name); ok {
			t.Errorf("company %q was created", name)
		}
	}
	if rec, ok := insert("North"); !ok || rec.Name != "north" {
		t.Errorf("company %q: %v", rec.Name, rec.TriggerError())
	}
	old := gtables.NewCompany(src)
	old.Name = "Gammelt Selskap ÆØÅ"
	_ = trusted.Run(func() error { return old.InsertOrError(false) })
	old.Display_name = "New"
	if !old.Modify(true) {
		t.Errorf("a company named before the rule cannot be changed: %v", old.TriggerError())
	}
	old.Name = `y"`
	if old.Modify(false) {
		t.Error("renamed to an invalid name")
	}
	// an index is made for a name with a quote: the name stays one name
	if err := (&gtables.Customer{}).CreateTableWithDBType(db, `q"uote`, database.DBTypeSQLite); err != nil {
		t.Errorf("a quote in the company's name: %v", err)
	}
}
