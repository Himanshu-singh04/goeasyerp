package handlers

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Copy leaves pictures out and copies a record once, however often its key is sent
func TestCopyLeavesOutPicturesAndRepeats(t *testing.T) {
	app, db := pictureApp(t)
	app.Post("/api/tables/:table/copy", NewTablesHandler(db).CopyRecords)
	if status, body, _ := do(t, app, "PUT", "/api/tables/Item/blob/picture/1000", pngImage(t, 40, 30)); status != 200 {
		t.Fatalf("upload: %d %s", status, body)
	}
	keys := strings.TrimSuffix(strings.Repeat(`"1000",`, 500), ",")
	out := postJSON(t, app, "/api/tables/Item/copy", `{"keys":[`+keys+`]}`)
	records, _ := out["data"].(map[string]interface{})["records"].([]interface{})
	if len(records) != 1 {
		t.Fatalf("500 times the same key: %d records", len(records))
	}
	if _, ok := records[0].(map[string]interface{})["picture"]; ok {
		t.Error("the copied record has its picture")
	}
}

// An export writes each column and each record once, and stops at its size limit
func TestExportRepeatsAndSize(t *testing.T) {
	app := newTablesTestApp(t)
	postJSON(t, app, "/api/tables/Customer/insert", `{"no":"C01","name":"Anna"}`)
	columns := strings.TrimSuffix(strings.Repeat(`{"field":"name","caption":"Name"},`, 300), ",")
	keys := strings.TrimSuffix(strings.Repeat(`"C01",`, 300), ",")
	status, _, data := postExport(t, app, "/api/tables/Customer/export", `{"format":"csv","keys":[`+keys+`],"columns":[`+columns+`]}`)
	if status != 200 || string(data) != "\ufeffName\r\nAnna\r\n" {
		t.Errorf("repeated columns and keys: %d %q", status, data)
	}
	w := &limitedWriter{w: &bytes.Buffer{}, left: 10}
	if _, err := w.Write([]byte("12345")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("123456")); !errors.Is(err, errExportTooLarge) {
		t.Errorf("past the limit: %v", err)
	}
}

// A user keeps a limited number of preferences of one page and kind; a read returns no more
func TestPreferencesAreLimited(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := (&gtables.UserPreferences{}).CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	h := NewPreferencesHandlerWithDBType(db, database.DBTypeSQLite)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("session", &session.Session{IsSuper: true, HasRoles: true, UserID: "HANS", Company: "main", Language: "en-US"})
		return c.Next()
	})
	app.Get("/api/preferences/:page_id/:type", h.GetPreferences)
	app.Post("/api/preferences/:page_id/:type", h.SavePreference)
	save := func(name string) map[string]interface{} {
		return postJSON(t, app, "/api/preferences/22/FILTER", fmt.Sprintf(`{"preference_name":%q,"preference_data":{"x":1}}`, name))
	}
	for i := range maxPreferences {
		if r := save(fmt.Sprintf("P%d", i)); r["success"] != true {
			t.Fatalf("preference %d: %v", i, r)
		}
	}
	if r := save("ONE MORE"); r["success"] == true {
		t.Error("a preference over the limit was saved")
	}
	if r := save("P7"); r["success"] != true {
		t.Errorf("changing a saved one: %v", r)
	}
	if r := postJSON(t, app, "/api/preferences/21/FILTER", `{"preference_name":"P0","preference_data":{"x":1}}`); r["success"] != true {
		t.Errorf("another page: %v", r)
	}
	_, out := getJSON(t, app, "/api/preferences/22/FILTER")
	if list, _ := out["data"].([]interface{}); len(list) != maxPreferences {
		t.Errorf("read %d preferences", len(list))
	}
}
