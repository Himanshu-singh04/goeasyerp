package tables

import (
	"strings"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// G/L budgets: the G/L Account's Budgeted Amount (codeunit 7 GLBudget-Open, entering a budgeted
// amount in the budget matrix); the tables' triggers are in glbudgetname.go and glbudgetentry.go

// GLBudgetOpen is codeunit 7 GLBudget-Open: the budget the account's Budget Filter names, else
// the first budget — DEFAULT created when there is none — goes into the Budget Filter
func GLBudgetOpen(rec *gtables.GLAccount) error {
	glBudget := gtables.NewGLBudgetName(rec)
	searchForName := false
	if rec.Budget_filter == "" {
		searchForName = true
	} else {
		glBudget.SetFilter("name", rec.Budget_filter)
		searchForName = !glBudget.FindFirst()
		glBudget.SetRange("name")
	}
	if searchForName {
		if !glBudget.FindFirst() {
			glBudget.Init()
			glBudget.Name = "DEFAULT"
			glBudget.Description = "Default Budget"
			err := glBudget.InsertOrError(false)
			if err != nil {
				return err
			}
		}
		return rec.SetFlowFilter("budget_filter", glBudget.Name.String())
	}
	return nil
}

// SetGLAccBudgetedAmount enters the account's Budgeted Amount in its FlowFilters (classic: a
// value typed into the FlowField): a G/L Budget Entry with the difference to the amount budgeted
// now, for the budget, business unit, dimension 1 and dimension 2 of the filters and the first date of the Date
// Filter. Each filter used must be one value (a blank business unit, dimension 1 or 2 filter: none).
func SetGLAccBudgetedAmount(rec *gtables.GLAccount, budgetedAmount types.Decimal) error {
	err := CheckGLAcc(rec)
	if err != nil {
		return err
	}
	budgetName, ok := oneFilterValue(rec.Budget_filter)
	if !ok {
		return apperrors.BudgetNotOneValue(gtables.GLAccountTableName, "budget_filter")
	}
	businessUnitCode, ok := oneFilterValue(rec.Business_unit_filter)
	if !ok {
		return apperrors.BudgetNotOneValue(gtables.GLAccountTableName, "business_unit_filter")
	}
	dimension1Code, ok := oneFilterValue(rec.Dimension_1_filter)
	if !ok {
		return apperrors.BudgetNotOneValue(gtables.GLAccountTableName, "dimension_1_filter")
	}
	dimension2Code, ok := oneFilterValue(rec.Dimension_2_filter)
	if !ok {
		return apperrors.BudgetNotOneValue(gtables.GLAccountTableName, "dimension_2_filter")
	}
	date, ok := dateFilterMin(rec.Date_filter)
	if !ok {
		return apperrors.BudgetNotOneValue(gtables.GLAccountTableName, "date_filter")
	}
	rec.CalcFields("budgeted_amount")
	if budgetedAmount.Equal(rec.Budgeted_amount) {
		return nil
	}
	glBudgetEntry := gtables.NewGLBudgetEntry(rec)
	glBudgetEntry.LockTable()
	entryNo := 1
	if glBudgetEntry.FindLast() {
		entryNo = glBudgetEntry.Entry_no + 1
	}
	glBudgetEntry.Init()
	glBudgetEntry.Entry_no = entryNo
	glBudgetEntry.Budget_name = types.Code(budgetName)
	glBudgetEntry.Gl_account_no = rec.No
	glBudgetEntry.Date = date
	glBudgetEntry.Business_unit_code = types.Code(businessUnitCode)
	glBudgetEntry.Dimension_1_code = types.Code(dimension1Code)
	glBudgetEntry.Dimension_2_code = types.Code(dimension2Code)
	glBudgetEntry.Amount = budgetedAmount.Sub(rec.Budgeted_amount)
	err = glBudgetEntry.InsertOrError(true)
	if err != nil {
		return err
	}
	rec.Budgeted_amount = budgetedAmount
	return nil
}

// oneFilterValue: the value of a filter on one value (blank: no filter, or ” — the blank
// value); false for a range, alternatives or wildcards
func oneFilterValue(filter string) (string, bool) {
	filter = strings.TrimSpace(filter)
	if filter == "''" {
		return "", true // the blank value
	}
	if strings.ContainsAny(filter, "|*<>&") || strings.Contains(filter, "..") {
		return "", false
	}
	return strings.ToUpper(filter), true
}

// dateFilterMin: the first date of a date filter (classic GETRANGEMIN): the date, or the start
// of a range a..b; false without a start (blank, ..b) or for other filters
func dateFilterMin(filter string) (types.Date, bool) {
	filter = strings.TrimSpace(filter)
	if strings.ContainsAny(filter, "|*<>&") {
		return types.Date{}, false
	}
	fromText, _, _ := strings.Cut(filter, "..")
	date, err := types.NewDateFromString(strings.TrimSpace(fromText))
	if err != nil || date.IsZero() {
		return types.Date{}, false
	}
	return date, true
}
