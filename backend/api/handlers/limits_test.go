package handlers

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

func limitsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := tables.CreateCompanyTables(db, "TEST", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	return db
}

// Period grids and matrices answer whatever step they are sent, and refuse a filter with too
// many values
func TestPeriodRequestsAreLimited(t *testing.T) {
	if err := pages.GetRegistry().LoadPages(); err != nil {
		t.Skipf("pages: %v", err)
	}
	db := limitsDB(t)
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("session", &session.Session{IsSuper: true, HasRoles: true, Company: "TEST", Language: "en-US"})
		return c.Next()
	})
	h := NewPageTriggersHandler(db, database.DBTypeSQLite)
	app.Post("/api/pages/:id/period-grid", h.PeriodGrid)
	app.Post("/api/pages/:id/matrix", h.Matrix)
	const step = `"view_by":0,"date":"2026-01-15","step":9223372036854775807`
	for path, body := range map[string]string{
		"/api/pages/157/period-grid": `{"section":"Periods","record":{"no":"1000"},"rows":1,` + step + `}`,
		"/api/pages/491/matrix":      `{"section":"",` + step + `}`,
		"/api/pages/113/matrix":      `{"section":"",` + step + `}`,
	} {
		if status, out := sendJSON(t, app, "POST", path, body); status >= 500 {
			t.Errorf("%s: %d %v", path, status, out)
		}
	}
	many := strings.Repeat("A|", 2000) + "A"
	status, _ := sendJSON(t, app, "POST", "/api/pages/157/period-grid",
		`{"section":"Periods","record":{"no":"1000"},"rows":1,"view_by":0,"date":"2026-01-15","filters":[{"field":"location_filter","expression":"`+many+`"}]}`)
	if status != 400 {
		t.Errorf("a filter of 2001 values: %d, want 400", status)
	}
}

// A value checked against its related table is taken as it is, not as a filter
func TestRelatedValueIsNoFilter(t *testing.T) {
	db := limitsDB(t)
	src := ftables.DBSource(db, "TEST", database.DBTypeSQLite)
	glAcc := gtables.NewGLAccount(src)
	glAcc.No, glAcc.Name = "3000", "Sales"
	glAcc.Direct_posting = true
	if err := glAcc.InsertOrError(false); err != nil {
		t.Fatal(err)
	}
	check := func(no string) error {
		line := gtables.NewSalesLine(src)
		line.Type = gtables.SalesLine_Type.GLAccount
		line.No = types.NewCode(no)
		return ftables.CheckRelation(line, db, "TEST", database.DBTypeSQLite, "no")
	}
	if err := check("3000"); err != nil {
		t.Errorf("3000: %v", err)
	}
	for _, no := range []string{"30*", "1|3000", "1..9", "<>1"} {
		if check(no) == nil {
			t.Errorf("%s is accepted as a G/L account", no)
		}
	}
}

func TestListFilterIsLimited(t *testing.T) {
	db := limitsDB(t)
	cust := gtables.NewCustomer(ftables.DBSource(db, "TEST", database.DBTypeSQLite))
	for _, field := range []string{"city", "balance_lcy", "dimension_1_filter"} {
		if ftables.ApplyFilter(cust, ftables.FieldFilter{Field: field, Expression: strings.Repeat("1|", 2000) + "1"}) == nil {
			t.Errorf("2001 values on %s are accepted", field)
		}
	}
}
