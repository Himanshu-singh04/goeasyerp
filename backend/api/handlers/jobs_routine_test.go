package handlers

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// An app's routine started from a page runs on the stored record, asks the user, saves in its
// transaction and gives the page its message and the order to reload
func TestJobRunsAppRoutine(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	err = (&gtables.Customer{}).CreateTableWithDBType(db, "TEST", database.DBTypeSQLite)
	if err != nil {
		t.Fatal(err)
	}
	cust := &gtables.Customer{}
	cust.InitWithDBType(db, "TEST", database.DBTypeSQLite)
	cust.No, cust.Name = "C01", "Stored Name"
	if !cust.Insert(false) {
		t.Fatal("insert")
	}
	codeunits.RegisterRoutine(codeunits.Routine{ID: 99981, Name: "App Routine Test", Table: gtables.CustomerTableName,
		Run: func(run *codeunits.RoutineRun) error {
			if !run.Interactive() || !system.Confirm("Change it?") {
				return nil
			}
			return run.Transaction(func() error {
				rec := run.Record().(*gtables.Customer)
				rec.Name += " changed"
				run.Message("%1 is done", rec.No)
				run.Refresh()
				return rec.ModifyOrError(false)
			})
		}})
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("session", &session.Session{UserID: "ROUTINETEST", IsSuper: true, HasRoles: true, Company: "TEST", Language: "en-US"})
		return c.Next()
	})
	app.Post("/api/jobs/start", NewJobsHandlerWithDBType(db, database.DBTypeSQLite).StartJob)

	out := postJSON(t, app, "/api/jobs/start", `{"codeunit_id":99981,"record":{"no":"C01","name":"Sent Name"}}`)
	data, _ := out["data"].(map[string]interface{})
	dialog, ok := fcodeunits.GetJobRegistry().Get(fmt.Sprint(data["job_id"]))
	if !ok {
		t.Fatalf("no job: %v", out)
	}
	asked := false
	timeout := time.After(10 * time.Second)
	for done := false; !done; {
		select {
		case ev, open := <-dialog.Events():
			done = !open || ev.Completed
			if ev.EventType == "confirm" {
				asked = true
				dialog.RespondToConfirm(ev.ConfirmID, true)
			}
			if ev.Completed && (ev.Error != "" || ev.Message != "C01 is done" || ev.Data["refresh"] != true) {
				t.Errorf("end event: %+v", ev)
			}
		case <-timeout:
			t.Fatal("the routine did not end")
		}
	}
	if !asked {
		t.Error("the user was not asked")
	}
	if !cust.Get("C01") || cust.Name != "Stored Name changed" {
		t.Errorf("stored name %q", cust.Name)
	}
}
