package handlers

import (
	"database/sql"
	"net/url"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Zoom returns every field of one record in field-number order: stored fields, FlowFields
// calculated with the request's FlowFilters, FlowFilter fields with their filter, a picture as
// Yes/No; a record that does not exist is 404
func TestZoomShowsEveryFieldOfTheRecord(t *testing.T) {
	app := newTablesTestApp(t)
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var cle gtables.CustomerLedgerEntry
	if err := cle.CreateTableWithDBType(db, "TEST", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	postJSON(t, app, "/api/tables/Customer/insert", `{"no":"C01","name":"Fjord Test AS"}`)
	for i, e := range []struct{ date, amount string }{{"2026-01-10", "100"}, {"2026-03-10", "50.5"}} {
		var entry gtables.CustomerLedgerEntry
		entry.InitWithDBType(db, "TEST", database.DBTypeSQLite)
		entry.Entry_no = i + 1
		entry.Customer_no = types.NewCode("C01")
		entry.Posting_date = types.MustDate(e.date)
		entry.Amount_lcy = types.MustDecimal(e.amount)
		if !entry.Insert(false) {
			t.Fatal("insert entry")
		}
	}

	flow := url.QueryEscape(`[{"field":"date_filter","expression":"2026-01-01..2026-01-31"}]`)
	status, out := getJSON(t, app, "/api/tables/Customer/zoom/C01?flow_filters="+flow)
	if status != 200 || out["success"] != true {
		t.Fatalf("status %d: %v", status, out)
	}
	data := out["data"].(map[string]interface{})
	fields := data["fields"].([]interface{})
	byName := map[string]map[string]interface{}{}
	last := 0
	for _, raw := range fields {
		f := raw.(map[string]interface{})
		no := int(f["no"].(float64))
		if no < last {
			t.Errorf("field %v (no. %d) after no. %d: not in field-number order", f["name"], no, last)
		}
		last = no
		byName[f["name"].(string)] = f
	}
	check := func(name string, no int, class string, value interface{}) {
		t.Helper()
		f, ok := byName[name]
		if !ok {
			t.Fatalf("field %s missing", name)
		}
		if int(f["no"].(float64)) != no || (f["class"] == nil && class != "") || (class != "" && f["class"] != class) {
			t.Errorf("%s: no %v class %v, want %d %q", name, f["no"], f["class"], no, class)
		}
		if value != nil && f["value"] != value {
			t.Errorf("%s = %v, want %v", name, f["value"], value)
		}
		if f["caption"] == "" {
			t.Errorf("%s has no caption", name)
		}
	}
	check("no", 1, "", "C01")
	check("name", 2, "", "Fjord Test AS")
	check("date_filter", 55, "flow_filter", "2026-01-01..2026-01-31")
	check("picture", 89, "", false) // a picture: Yes/No, never its bytes
	// the FlowField with the Date Filter: only January's entry
	balance, ok := byName["net_change_lcy"]
	if !ok {
		t.Fatal("net_change_lcy missing")
	}
	if balance["class"] != "flow_field" || balance["value"] != "100" {
		t.Errorf("net_change_lcy = %v (%v), want 100 as a FlowField", balance["value"], balance["class"])
	}
	if data["table"] == "" {
		t.Error("no table caption")
	}

	if status, _ := getJSON(t, app, "/api/tables/Customer/zoom/NOPE"); status != 404 {
		t.Errorf("unknown record: status %d, want 404", status)
	}
}
