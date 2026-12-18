package loyaltypoints

import (
	"errors"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/apptest"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// The ledger entries are written by the base's posting: the app's own code cannot insert,
// change (but the fields users may change), delete or post them outside a transaction. Its
// tests may write them to set up their data.
func TestLedgerEntriesOnlyThroughPosting(t *testing.T) {
	c := apptest.New(t, apptest.App(appID, Register))
	src := gtables.NewCustomer(c)

	// a test sets up its data
	custLedgEntry := gtables.NewCustomerLedgerEntry(c)
	custLedgEntry.Entry_no = 1
	custLedgEntry.Customer_no = "C1"
	custLedgEntry.Amount_lcy = types.MustDecimal("100")
	err := custLedgEntry.InsertOrError(false)
	if err != nil {
		t.Fatalf("a test's own entry: %v", err)
	}

	refused := func(what string, err error, code apperrors.ErrorCode) {
		t.Helper()
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) || appErr.Code != code {
			t.Errorf("%s: %v, want %s", what, err, code)
		}
	}
	refused("a G/L entry inserted by the app", insertGLEntry(src, 1, types.MustDecimal("100")), apperrors.ErrPostedTableApp)
	if gtables.NewGLEntry(c).Count() != 0 {
		t.Error("the app's G/L entry was written")
	}

	err = changeCustLedgEntry(src, 1, "HOLD", nil)
	if err != nil {
		t.Errorf("On Hold changed by the app: %v", err)
	}
	amount := types.MustDecimal("1")
	refused("Amount (LCY) changed by the app", changeCustLedgEntry(src, 1, "", &amount), apperrors.ErrPostedTableApp)
	err = custLedgEntry.GetOrError(1)
	if err != nil {
		t.Fatal(err)
	}
	if custLedgEntry.On_hold != "HOLD" || !custLedgEntry.Amount_lcy.Equal(types.MustDecimal("100")) {
		t.Errorf("the entry: On Hold %q, Amount (LCY) %s", custLedgEntry.On_hold, custLedgEntry.Amount_lcy)
	}

	if deleteCustLedgEntries(src) || gtables.NewCustomerLedgerEntry(c).Count() != 1 {
		t.Error("the app deleted the ledger entries")
	}

	refused("a posting outside a transaction", postGLLine(src), apperrors.ErrNotInTransaction)
	if gtables.NewGLEntry(c).Count() != 0 {
		t.Error("the posting outside a transaction wrote G/L entries")
	}
}
