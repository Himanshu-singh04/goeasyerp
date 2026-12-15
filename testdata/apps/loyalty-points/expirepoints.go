package loyaltypoints

import (
	"strconv"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// expirePointsID is the routine Expire Points: customers with few points lose them — every
// customer (the main menu, the Job Queue), or the one whose card it is run from
const expirePointsID = 50010

// defaultMinPoints: fewer points than this expire; a job's Parameter gives another number
const defaultMinPoints = 50

func expirePoints(run *codeunits.RoutineRun) error {
	minPoints := defaultMinPoints
	if run.Parameter() != "" {
		n, err := strconv.Atoi(run.Parameter())
		if err != nil {
			return system.Error(run.Text("NOT_A_NUMBER", run.Parameter()))
		}
		minPoints = n
	}
	if run.Interactive() && !system.Confirm(run.Text("CONFIRM", minPoints)) {
		return nil
	}
	return run.Transaction(func() error {
		expired := 0
		cust := gtables.NewCustomer(run)
		page, ok := run.Record().(*gtables.Customer)
		if ok && page.No != "" {
			cust.SetRange("no", page.No)
		}
		for found := cust.FindSet(); found; found = cust.Next() {
			if cust.Lp_loyalty_points == 0 || cust.Lp_loyalty_points >= minPoints {
				continue
			}
			cust.Lp_loyalty_points = 0
			err := cust.ModifyOrError(true)
			if err != nil {
				return err
			}
			expired++
		}
		run.Message(run.Text("EXPIRED", expired))
		run.Refresh()
		return nil
	})
}
