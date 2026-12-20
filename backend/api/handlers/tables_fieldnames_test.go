package handlers

import (
	"encoding/json"
	"net/url"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// hashSpellings are other ways to write a field name that find the same column: upper and mixed case
var hashSpellings = []string{"PASSWORD_HASH", "Password_Hash", "password_hasH"}

// A sensitive field is refused in filters, sorting and search however its name is written.
func TestSensitiveFieldNotQueryableInAnySpelling(t *testing.T) {
	app, _ := newUserTestApp(t)
	for _, name := range hashSpellings {
		for _, target := range []string{
			"/api/tables/User/list?filters=" + url.QueryEscape(`[{"field":"`+name+`","expression":"$2a$*"}]`),
			"/api/tables/User/list?fixed_filters=" + url.QueryEscape(`[{"field":"`+name+`","value":"x"}]`),
			"/api/tables/User/list?sort_by=" + name,
			"/api/tables/User/list?search=2a&search_fields=" + url.QueryEscape(`["`+name+`"]`),
			"/api/tables/User/ids?sort_by=" + name,
		} {
			status, out := getJSON(t, app, target)
			if status != 400 || out["success"] != false {
				t.Errorf("%s: status %d, want 400", target, status)
			}
		}
	}
}

// A sensitive field is never set through the API however its name is written.
func TestSensitiveFieldNotWritableInAnySpelling(t *testing.T) {
	app, db := newUserTestApp(t)
	app.Post("/api/tables/:table/insert-many", NewTablesHandler(db).InsertRecords)
	before := storedHash(t, db, "HANS")
	known, _ := bcrypt.GenerateFromPassword([]byte("another-one"), bcrypt.MinCost)

	for _, name := range hashSpellings {
		field := `"` + name + `":"` + string(known) + `"`
		_, _ = sendJSON(t, app, "PUT", "/api/tables/User/modify/HANS", `{`+field+`}`)
		_, _ = sendJSON(t, app, "PUT", "/api/tables/User/modify/HANS", `{"password_hash":null,`+field+`}`)
		_, _ = sendJSON(t, app, "POST", "/api/tables/User/insert-many", `{"replace":true,"records":[{"user_id":"HANS",`+field+`}]}`)
		if storedHash(t, db, "HANS") != before {
			t.Fatalf("%s: the hash was overwritten", name)
		}
		_, out := sendJSON(t, app, "POST", "/api/tables/User/insert", `{"user_id":"EVE",`+field+`}`)
		if out["success"] != false {
			t.Errorf("insert with %s accepted", name)
		}
		_, out = sendJSON(t, app, "POST", "/api/tables/User/validate", `{"field":"`+name+`","value":"x"}`)
		if out["success"] != false {
			t.Errorf("validate of %s accepted", name)
		}
	}
}

// A read-only field (editable: false) keeps its value however its name is written.
func TestReadOnlyFieldNotWritableInAnySpelling(t *testing.T) {
	app, db := newUserTestApp(t)
	stored := func() string {
		var value any
		if err := db.QueryRow(`SELECT sessions_valid_from FROM "User" WHERE user_id = 'HANS'`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(value)
		return string(raw)
	}
	before := stored()
	for _, name := range []string{"sessions_valid_from", "SESSIONS_VALID_FROM", "sess\u0130ons_valid_from"} {
		_, _ = sendJSON(t, app, "PUT", "/api/tables/User/modify/HANS", `{"`+name+`":"2001-01-01T00:00:00Z"}`)
		if got := stored(); got != before {
			t.Errorf("%s: sessions_valid_from changed from %s to %s", name, before, got)
		}
		_, out := sendJSON(t, app, "POST", "/api/tables/User/validate", `{"field":"`+name+`","value":"2001-01-01T00:00:00Z"}`)
		if out["success"] != false {
			t.Errorf("validate of %s accepted", name)
		}
	}
}

// Another spelling of an ordinary field still sets it; two spellings of one field in a record
// are refused, as nobody can say which value counts.
func TestFieldNameSpellingOfOrdinaryFields(t *testing.T) {
	app, _ := newUserTestApp(t)
	status, out := sendJSON(t, app, "PUT", "/api/tables/User/modify/HANS", `{"USER_NAME":"Hans L"}`)
	if status != 200 || out["data"].(map[string]interface{})["user_name"] != "Hans L" {
		t.Errorf("USER_NAME: status %d, %v", status, out)
	}
	status, _ = sendJSON(t, app, "PUT", "/api/tables/User/modify/HANS", `{"USER_NAME":"A","user_name":"B"}`)
	if status != 400 {
		t.Errorf("two spellings: status %d, want 400", status)
	}
}
