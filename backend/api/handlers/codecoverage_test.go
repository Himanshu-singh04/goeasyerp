package handlers

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/coverdata"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// codeCoverageTestApp: the Code Coverage routes and one other route behind the request hold;
// the session comes from the X-Test-User header (ADMIN is SUPER)
func codeCoverageTestApp(t *testing.T, development bool) (*fiber.App, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, rec := range []interface {
		CreateTableWithDBType(database.Executor, string, database.DBType) error
	}{&gtables.CodeCoverageObject{}, &gtables.CodeCoverageLine{}, &gtables.CodeCoverageRecording{}, &gtables.Object{}, &gtables.UserMember{}} {
		if err := rec.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
			t.Fatal(err)
		}
	}
	// ADMIN is SUPER in all companies, LOCAL in main only
	if _, err := db.Exec(`INSERT INTO "User_Member" (user_id, role_id, company) VALUES ('ADMIN', 'SUPER', ''), ('LOCAL', 'SUPER', 'main')`); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	api := app.Group("/api", func(c *fiber.Ctx) error {
		user := strings.Clone(c.Get("X-Test-User"))
		c.Locals("session", &session.Session{UserID: user, Company: "main", Language: "en-US", HasRoles: true, IsSuper: user == "ADMIN" || user == "LOCAL"})
		return c.Next()
	}, middleware.CodeCoverageHold(), middleware.UserContext())
	h := NewCodeCoverageHandler(db, database.DBTypeSQLite)
	h.development = func() (bool, string) { return development, "the database has 40 users" }
	h.Register(api)
	api.Get("/session", func(c *fiber.Ctx) error { return c.JSON(fiber.Map{"success": true}) })
	return app, db
}

func codeCoverageRequest(t *testing.T, app *fiber.App, method, path, user string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-Test-User", user)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	var out map[string]interface{}
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out
}

// A SUPER user records: start, others are held, stop stores the objects and lines
func TestCodeCoverageRecording(t *testing.T) {
	// the file the base application's Customer logic noted (a coverage build uses the same
	// names: -trimpath both); an extension app built in may register Customer logic too
	file := ""
	for _, source := range objects.Sources() {
		if source.Type == objects.TypeTable && source.Table == "Customer" && !source.Weak && strings.HasSuffix(source.File, "backend/business-logic/tables/customer.go") {
			file = source.File
		}
	}
	if file == "" {
		t.Fatal("the Customer logic noted no file")
	}
	restore := codecoverage.ForTests([]coverdata.Func{{
		Package: codecoverage.BaseModule + "/backend/business-logic/tables", Name: "OnInsert", File: file,
		Blocks: []coverdata.Block{{StartLine: 1, EndLine: 1, Statements: 1, Count: 2}, {StartLine: 3, EndLine: 3, Statements: 1, Count: 0}},
	}})
	defer restore()
	app, db := codeCoverageTestApp(t, true)

	if status, _ := codeCoverageRequest(t, app, "POST", "/api/code-coverage/start", "ANNA"); status != fiber.StatusForbidden {
		t.Errorf("a user without SUPER starts: %d", status)
	}
	status, out := codeCoverageRequest(t, app, "POST", "/api/code-coverage/start", "ADMIN")
	data, _ := out["data"].(map[string]interface{})
	if status != fiber.StatusOK || data["recording"] != true || data["mine"] != true {
		t.Fatalf("start: %d %v", status, out)
	}

	// another user waits; the recorder works; logging in and the status stay open
	status, out = codeCoverageRequest(t, app, "GET", "/api/session", "ANNA")
	if status != fiber.StatusServiceUnavailable || !strings.Contains(out["error"].(string), "ADMIN") {
		t.Errorf("another user while recording: %d %v", status, out)
	}
	if status, _ := codeCoverageRequest(t, app, "GET", "/api/session", "ADMIN"); status != fiber.StatusOK {
		t.Errorf("the recorder: %d", status)
	}
	if status, _ := codeCoverageRequest(t, app, "GET", "/api/code-coverage/status", "ANNA"); status != fiber.StatusForbidden {
		t.Errorf("the status for a user without SUPER: %d (SUPER only, not held)", status)
	}
	status, out = codeCoverageRequest(t, app, "GET", "/api/code-coverage/status", "ADMIN")
	data, _ = out["data"].(map[string]interface{})
	if status != fiber.StatusOK || data["refused"] != float64(1) {
		t.Errorf("status: %d %v", status, out)
	}

	status, out = codeCoverageRequest(t, app, "POST", "/api/code-coverage/stop", "ADMIN")
	data, _ = out["data"].(map[string]interface{})
	last, _ := data["last"].(map[string]interface{})
	if status != fiber.StatusOK || data["recording"] != false || last == nil || last["objects"] != float64(1) || last["lines"] != float64(2) || last["refused"] != float64(1) {
		t.Fatalf("stop: %d %v", status, out)
	}
	if status, _ := codeCoverageRequest(t, app, "GET", "/api/session", "ANNA"); status != fiber.StatusOK {
		t.Errorf("another user after the recording: %d", status)
	}

	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	obj := gtables.NewCodeCoverageObject(src)
	if !obj.FindFirst() || obj.Object_name.String() != "Customer" || obj.No_of_lines != 2 || obj.Lines_hit != 1 || obj.Coverage_pct.String() != "50" {
		t.Errorf("object: %+v", obj)
	}
	line := gtables.NewCodeCoverageLine(src)
	if line.Count() != 2 {
		t.Errorf("lines: %d", line.Count())
	}
	line.SetRange("line_no", 1)
	if !line.FindFirst() || !line.Hit || line.Hits != 2 || line.File.String() != "backend/business-logic/tables/customer.go" || line.Code.String() == "" {
		t.Errorf("line 1: %+v", line)
	}

	if status, _ := codeCoverageRequest(t, app, "POST", "/api/code-coverage/stop", "ADMIN"); status != fiber.StatusConflict {
		t.Errorf("stop without a recording: %d", status)
	}
}

// A database that looks like production, or a normal build, cannot record
func TestCodeCoverageOnlyOnDevelopment(t *testing.T) {
	restore := codecoverage.ForTests(nil)
	defer restore()
	app, _ := codeCoverageTestApp(t, false)
	status, out := codeCoverageRequest(t, app, "GET", "/api/code-coverage/status", "ADMIN")
	data, _ := out["data"].(map[string]interface{})
	if status != fiber.StatusOK || data["available"] != false || !strings.Contains(data["reason"].(string), "40 users") {
		t.Errorf("status: %d %v", status, out)
	}
	if status, _ := codeCoverageRequest(t, app, "POST", "/api/code-coverage/start", "ADMIN"); status != fiber.StatusConflict {
		t.Errorf("start on a production-like database: %d", status)
	}
	if codecoverage.Recording() {
		t.Error("recording")
	}
}

// A recording holds the users of every company, so only a SUPER of all companies starts one
func TestCodeCoverageSuperOfAllCompanies(t *testing.T) {
	restore := codecoverage.ForTests(nil)
	defer restore()
	app, _ := codeCoverageTestApp(t, true)
	if status, _ := codeCoverageRequest(t, app, "POST", "/api/code-coverage/start", "LOCAL"); status != fiber.StatusForbidden {
		t.Errorf("SUPER of one company starts a recording: %d, want 403", status)
	}
	if codecoverage.Recording() {
		t.Error("recording")
	}
}
