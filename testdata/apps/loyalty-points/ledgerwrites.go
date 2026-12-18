package loyaltypoints

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/genjnl"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// What an app's code may not do with the ledger entries: the test app keeps these so its tests
// (ledgerwrites_test.go) show that the base refuses them. Nothing calls them in the app.

// insertGLEntry writes a G/L entry itself, without posting
func insertGLEntry(src *gtables.Customer, entryNo int, amount types.Decimal) error {
	glEntry := gtables.NewGLEntry(src)
	glEntry.Entry_no = entryNo
	glEntry.Gl_account_no = "9999"
	glEntry.Amount = amount
	return glEntry.InsertOrError(false)
}

// changeCustLedgEntry changes a customer ledger entry's On Hold (users may change it) and, with
// amount set, its Amount (LCY) (posting's alone)
func changeCustLedgEntry(src *gtables.Customer, entryNo int, onHold types.Code, amount *types.Decimal) error {
	custLedgEntry := gtables.NewCustomerLedgerEntry(src)
	err := custLedgEntry.GetOrError(entryNo)
	if err != nil {
		return err
	}
	custLedgEntry.On_hold = onHold
	if amount != nil {
		custLedgEntry.Amount_lcy = *amount
	}
	return custLedgEntry.ModifyOrError(false)
}

// deleteCustLedgEntries deletes the customer ledger entries
func deleteCustLedgEntries(src *gtables.Customer) bool {
	custLedgEntry := gtables.NewCustomerLedgerEntry(src)
	return custLedgEntry.DeleteAll() > 0
}

// postGLLine posts a journal line through the base's G/L posting in the record's database —
// outside a transaction
func postGLLine(src *gtables.Customer) error {
	genJnlLine := gtables.NewGenJournalLine(src)
	genJnlLine.Account_no = "9999"
	genJnlLine.Document_no = "X1"
	genJnlLine.Amount = types.MustDecimal("100")
	return genjnl.NewGenJnlPostLine(src).RunWithoutCheck(genJnlLine)
}
