package handlers

import (
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// writingCustomer is a customer whose Name trigger writes another record and whose City trigger
// refuses "Nowhere"
type writingCustomer struct {
	gtables.Customer
}

func (t *writingCustomer) InitWithDBType(db database.Executor, company string, dbType database.DBType) {
	t.Customer.InitWithDBType(db, company, dbType)
	t.SetLogic(writingLogic{})
}

type writingLogic struct{}

func (writingLogic) OnValidate_Name(rec *gtables.Customer) error {
	written := gtables.NewCustomer(rec)
	written.No = types.NewCode("WRITTEN")
	if !written.Insert(false) {
		return errors.New("the trigger's write failed")
	}
	return nil
}

func (writingLogic) OnValidate_City(rec *gtables.Customer) error {
	if rec.City.String() == "Nowhere" {
		return errors.New("no such city")
	}
	return nil
}

func init() {
	gtables.RegisterTableFactory("Test_TriggerWrites", 99002, func() ftables.Table {
		return &writingCustomer{}
	})
}

// A modify runs the field triggers in its transaction: what a trigger wrote is undone when a
// later field refuses the request
func TestModifyUndoesTriggerWritesWhenRefused(t *testing.T) {
	app := newTablesTestApp(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	c1 := gtables.NewCustomer(ftables.DBSource(db, "TEST", database.DBTypeSQLite))
	c1.No = types.NewCode("C1")
	c1.Name = types.NewText("Old")
	if !c1.Insert(false) {
		t.Fatal(c1.TriggerError())
	}
	modify := func(body string) int {
		req := httptest.NewRequest("PUT", "/api/tables/Test_TriggerWrites/modify/C1", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	exists := func(no string) (*gtables.Customer, bool) {
		rec := gtables.NewCustomer(ftables.DBSource(db, "TEST", database.DBTypeSQLite))
		return rec, rec.Get(types.NewCode(no))
	}

	if status := modify(`{"name":"New","city":"Nowhere"}`); status != 400 {
		t.Fatalf("a refused city: %d, want 400", status)
	}
	if _, found := exists("WRITTEN"); found {
		t.Error("the Name trigger's write stays after the request was refused")
	}
	if rec, _ := exists("C1"); rec.Name.String() != "Old" {
		t.Errorf("the refused request changed the name to %q", rec.Name)
	}

	if status := modify(`{"name":"New","city":"Oslo"}`); status != 200 {
		t.Fatalf("a good change: %d, want 200", status)
	}
	if _, found := exists("WRITTEN"); !found {
		t.Error("the Name trigger's write is lost when the request succeeds")
	}
	if rec, _ := exists("C1"); rec.Name.String() != "New" || rec.City.String() != "Oslo" {
		t.Errorf("the change was not saved: %q, %q", rec.Name, rec.City)
	}
}
