package reports

import (
	"errors"
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A number a report loops to has a limit, also when it is larger than a whole number holds
func TestReportNumbersAreLimited(t *testing.T) {
	db := newTestDB(t)
	if err := (&gtables.AccountingPeriod{}).CreateTableWithDBType(db, "c1", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"401", "-401", "99999999999999999999"} {
		_, err := Execute(CreateFiscalYearID, db, "c1", database.DBTypeSQLite,
			RunOptions{Options: map[string]string{"starting_date": "2026-01-01", "no_of_periods": n, "period_length": "1D"}})
		if err == nil {
			t.Errorf("%s periods are accepted", n)
		}
	}
	run := &Run{options: map[string]string{"n": "99999999999999999999"}}
	if n := run.OptionInt("n"); n != 0 {
		t.Errorf("a number out of range is read as %d", n)
	}
}

// Every option for copies or periods has a limit
func TestLoopOptionsHaveALimit(t *testing.T) {
	for id, factory := range registry {
		for _, o := range factory().Definition().Options {
			if (o.Name == "no_of_copies" || o.Name == "no_of_periods") && o.Max == 0 {
				t.Errorf("report %d: option %s has no Max", id, o.Name)
			}
		}
	}
}

// Cancel ends a running report with an error, so nothing of it is committed
func TestCancelEndsTheReport(t *testing.T) {
	dialog := fcodeunits.OpenDialog("test")
	records := 0
	item := &DataItem{Name: "Loop", Table: IntegerTable,
		OnPreDataItem: Trigger(func(rec *Integer, _ *Run) error { rec.SetRange("number", 1, 1000); return nil }),
		OnAfterGetRecord: Trigger(func(_ *Integer, _ *Run) error {
			records++
			if records == 5 {
				dialog.Cancel()
			}
			return nil
		}),
	}
	err := runDataItem(&Run{cancelled: dialog.Cancelled}, item, nil)
	if !errors.Is(err, errCancelled) || records != 5 {
		t.Errorf("%d records after the cancel at 5, error %v", records, err)
	}
}
