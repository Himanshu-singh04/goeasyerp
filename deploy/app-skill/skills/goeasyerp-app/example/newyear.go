package loyalty

import (
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// newYearID is the routine Start Loyalty Year: every customer starts again from 0 points and
// keeps the tier — run from the main menu, or by the Job Queue once a year
const newYearID = 50200

func startLoyaltyYear(run *codeunits.RoutineRun) error {
	if run.Interactive() && !system.Confirm(run.Text("CONFIRM")) {
		return nil
	}
	return run.Transaction(func() error {
		changed := 0
		cust := gtables.NewCustomer(run)
		for found := cust.FindSet(); found; found = cust.Next() {
			if cust.Lx_points == 0 {
				continue
			}
			cust.Lx_points = 0
			err := cust.ModifyOrError(true)
			if err != nil {
				return err
			}
			changed++
		}
		run.Message(run.Text("DONE", changed))
		return nil
	})
}
