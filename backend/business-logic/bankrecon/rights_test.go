package bankrecon

import (
	"database/sql"
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
	"github.com/hansjlachmann/goeasyerp/internal/trusted/fortests"
	_ "github.com/mattn/go-sqlite3"
)

// The apply pages take their statement line from the page's parameters, which the browser sends:
// a user who may not read the lines gets a blank line, and toggling an entry changes a line only
// with Modify on the lines
func TestApplyPagesNeedRightsOnTheLine(t *testing.T) {
	fortests.Strict(t)
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	src := ftables.DBSource(db, "alpha", database.DBTypeSQLite)
	line := gtables.NewBankAccReconciliationLine(src)
	if err := line.CreateTableWithDBType(db, "alpha", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	line.Bank_account_no, line.Statement_no, line.Statement_line_no = "B010", "ST1", 10000
	line.Statement_amount = types.NewDecimalFromInt(500)
	if err := trusted.Run(func() error { return line.InsertOrError(false) }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fcodeunits.ClearCurrentContext)
	work := func(perms map[string]session.TablePermission) {
		fcodeunits.SetCurrentContext("KARI", "KARI", "alpha", "en-US")
		fcodeunits.SetCurrentAccess(&session.Session{UserID: "KARI", Company: "alpha", HasRoles: true, Permissions: perms})
		fcodeunits.SetCurrentPageParams(map[string]string{"bank_account_no": "B010", "statement_no": "ST1", "statement_line_no": "10000"})
	}
	work(map[string]session.TablePermission{"BANK_ACC_RECONCILIATION_LINE": {Read: true}})
	if got := paramStmtLine(src); !got.Statement_amount.Equal(types.NewDecimalFromInt(500)) {
		t.Fatalf("a reader of the lines: statement amount %s", got.Statement_amount)
	}
	work(map[string]session.TablePermission{"BANK_ACCOUNT_LEDGER_ENTRY": {Read: true, Modify: true}})
	if got := paramStmtLine(src); !got.Statement_amount.IsZero() {
		t.Errorf("a line read for a user without Read on the lines: %s", got.Statement_amount)
	}
	if _, err := toggleBankAccReconNo(gtables.NewBankAccountLedgerEntry(src)); err == nil {
		t.Error("toggled without Modify on the reconciliation lines")
	}
	if _, err := toggleCheckReconNo(gtables.NewCheckLedgerEntry(src)); err == nil {
		t.Error("toggled a check without Modify on the reconciliation lines")
	}
}
