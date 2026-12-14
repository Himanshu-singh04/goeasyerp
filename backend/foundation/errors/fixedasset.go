package errors

// Fixed asset posting errors (FA journals, codeunits 5600, 5606, 5631–5633). The messages about
// an asset name it and its depreciation book (classic FAName): their first two parameters.
const (
	ErrFAMustBeIdentical    ErrorCode = "ERR_FA_MUST_BE_IDENTICAL"
	ErrFAPostInGenJnl       ErrorCode = "ERR_FA_POST_IN_GEN_JNL"
	ErrFAPostInFAJnl        ErrorCode = "ERR_FA_POST_IN_FA_JNL"
	ErrFADeprGLIntegration  ErrorCode = "ERR_FA_DEPR_GL_INTEGRATION"
	ErrFANotTogetherWith    ErrorCode = "ERR_FA_NOT_TOGETHER_WITH"
	ErrFANotWithErrorEntry  ErrorCode = "ERR_FA_NOT_WITH_ERROR_ENTRY"
	ErrFANotDifferentThan   ErrorCode = "ERR_FA_NOT_DIFFERENT_THAN"
	ErrFAMainAssetPosting   ErrorCode = "ERR_FA_MAIN_ASSET_POSTING"
	ErrFAFirstAcquisition   ErrorCode = "ERR_FA_FIRST_ACQUISITION"
	ErrFADisposed           ErrorCode = "ERR_FA_DISPOSED"
	ErrFAMustNotBePositive  ErrorCode = "ERR_FA_MUST_NOT_BE_POSITIVE"
	ErrFAMustNotBeNegative  ErrorCode = "ERR_FA_MUST_NOT_BE_NEGATIVE"
	ErrFABookValueNegative  ErrorCode = "ERR_FA_BOOK_VALUE_NEGATIVE"
	ErrFADeprBasisNegative  ErrorCode = "ERR_FA_DEPR_BASIS_NEGATIVE"
	ErrFAErrorEntryNotFound ErrorCode = "ERR_FA_ERROR_ENTRY_NOT_FOUND"
	ErrFAErrorEntryNoMatch  ErrorCode = "ERR_FA_ERROR_ENTRY_NO_MATCH"
)

// FAMustBeIdentical: a date must be the same as another (the book's Use Same FA+G/L Posting
// Dates)
func FAMustBeIdentical(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrFAMustBeIdentical, Table: table, Field: field, Field2: field2})
}

// FAPostInGenJnl: the posting type is G/L-integrated in the book: it is posted in the general
// journal (value: the posting type)
func FAPostInGenJnl(table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFAPostInGenJnl, Table: table, Field: field, Value: value})
}

// FAPostInFAJnl: the posting type is not G/L-integrated in the book: it is posted in the FA
// journal (value: the posting type)
func FAPostInFAJnl(table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFAPostInFAJnl, Table: table, Field: field, Value: value})
}

// FADeprGLIntegration: a field must not be used when the book's G/L Integration - Depreciation
// is (or is not) on
func FADeprGLIntegration(table, field, deprBookCode string, integration bool) *AppError {
	return raised(&AppError{Code: ErrFADeprGLIntegration, Table: table, Field: field, Params: []string{deprBookCode}, Value: integration})
}

// FANotTogetherWith: a field must not be filled in with the line's posting type (field2 = the
// posting type field, value: its value)
func FANotTogetherWith(table, field, field2 string, value any) *AppError {
	return raised(&AppError{Code: ErrFANotTogetherWith, Table: table, Field: field, Field2: field2, Value: value})
}

// FANotWithErrorEntry: a field must not be filled in on a line that cancels an entry (FA Error
// Entry No.)
func FANotWithErrorEntry(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrFANotWithErrorEntry, Table: table, Field: field, Field2: field2})
}

// FANotDifferentThan: a field must differ from another (Duplicate in Depreciation Book)
func FANotDifferentThan(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrFANotDifferentThan, Table: table, Field: field, Field2: field2})
}

// FAMainAssetPosting: a main asset cannot be posted to without the FA Setup's Allow Posting to
// Main Assets
func FAMainAssetPosting(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAMainAssetPosting, Params: []string{faNo, deprBookCode}})
}

// FAFirstAcquisition: an asset's first entry in a book must be an acquisition cost
func FAFirstAcquisition(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAFirstAcquisition, Params: []string{faNo, deprBookCode}})
}

// FADisposed: the asset is disposed in the book
func FADisposed(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFADisposed, Params: []string{faNo, deprBookCode}})
}

// FAMustNotBeSigned: the posting type's total (accumulated: depreciation) must not become
// positive / negative on a date (table/field: the FA ledger entry's posting type, value: the
// type)
func FAMustNotBeSigned(positive bool, faNo, deprBookCode, date string, table, field string, value any) *AppError {
	code := ErrFAMustNotBeNegative
	if positive {
		code = ErrFAMustNotBePositive
	}
	return raised(&AppError{Code: code, Table: table, Field: field, Params: []string{faNo, deprBookCode, date}, Value: value})
}

// FABookValueNegative: the book value must not be negative or less than the salvage value
func FABookValueNegative(faNo, deprBookCode, date string) *AppError {
	return raised(&AppError{Code: ErrFABookValueNegative, Params: []string{faNo, deprBookCode, date}})
}

// FADeprBasisNegative: the depreciable basis must not be negative
func FADeprBasisNegative(faNo, deprBookCode, date string) *AppError {
	return raised(&AppError{Code: ErrFADeprBasisNegative, Params: []string{faNo, deprBookCode, date}})
}

// FAErrorEntryNotFound: the entry a line cancels does not exist
func FAErrorEntryNotFound(faNo, deprBookCode, entryNo string) *AppError {
	return raised(&AppError{Code: ErrFAErrorEntryNotFound, Params: []string{faNo, deprBookCode, entryNo}})
}

// FAErrorEntryNoMatch: the entry a line cancels is not its opposite (asset, book, posting type,
// amount, date)
func FAErrorEntryNoMatch(faNo, deprBookCode, entryNo string) *AppError {
	return raised(&AppError{Code: ErrFAErrorEntryNoMatch, Params: []string{faNo, deprBookCode, entryNo}})
}

// ErrFANoSpaceForBalAccounts: Insert FA Bal. Account finds no free line numbers below the line
const ErrFANoSpaceForBalAccounts ErrorCode = "ERR_FA_NO_SPACE_FOR_BAL_ACCOUNTS"

// FANoSpaceForBalAccounts: there is not enough space to insert the balancing accounts
func FANoSpaceForBalAccounts() *AppError {
	return raised(&AppError{Code: ErrFANoSpaceForBalAccounts})
}

// Depreciation errors (codeunits 5611–5618, report 5692)
const (
	ErrFAForceDaysLastEntry      ErrorCode = "ERR_FA_FORCE_DAYS_LAST_ENTRY"
	ErrFADBPercent100            ErrorCode = "ERR_FA_DB_PERCENT_100"
	ErrFAMethodStraightLine      ErrorCode = "ERR_FA_METHOD_STRAIGHT_LINE"
	ErrFADateNotLater            ErrorCode = "ERR_FA_DATE_NOT_LATER"
	ErrFANewFiscalYearLater      ErrorCode = "ERR_FA_NEW_FISCAL_YEAR_LATER"
	ErrFANoFiscalYear            ErrorCode = "ERR_FA_NO_FISCAL_YEAR"
	ErrFADeprTableNoLines        ErrorCode = "ERR_FA_DEPR_TABLE_NO_LINES"
	ErrFADeprTableFirstDate      ErrorCode = "ERR_FA_DEPR_TABLE_FIRST_DATE"
	ErrFADeprTablePeriodMissing  ErrorCode = "ERR_FA_DEPR_TABLE_PERIOD_MISSING"
	ErrFADeprTablePeriodTooShort ErrorCode = "ERR_FA_DEPR_TABLE_PERIOD_TOO_SHORT"
	ErrFACustom1EntryOnDate      ErrorCode = "ERR_FA_CUSTOM1_ENTRY_ON_DATE"
	ErrFACustom1BookValuePos     ErrorCode = "ERR_FA_CUSTOM1_BOOK_VALUE_POSITIVE"
)

// FAForceDaysLastEntry: Force No. of Days only with the book's Periodic Depr. Date Calc. = Last
// Entry (value)
func FAForceDaysLastEntry(table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFAForceDaysLastEntry, Table: table, Field: field, Value: value})
}

// FADBPercent100: the Declining-Balance % must be less than 100
func FADBPercent100(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFADBPercent100, Params: []string{faNo, deprBookCode}})
}

// FAMethodStraightLine: with the book's Periodic Depr. Date Calc. = Last Depr. Entry only
// straight-line
func FAMethodStraightLine(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAMethodStraightLine, Params: []string{faNo, deprBookCode}})
}

// FADateNotLater: a date of the FA depreciation book must not be later than another
func FADateNotLater(table, field, field2, faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFADateNotLater, Table: table, Field: field, Field2: field2, Params: []string{faNo, deprBookCode}})
}

// FANewFiscalYearLater: the book's New Fiscal Year Starting Date is later than the FA posting date
func FANewFiscalYearLater(table, field string) *AppError {
	return raised(&AppError{Code: ErrFANewFiscalYearLater, Table: table, Field: field})
}

// FANoFiscalYear: no accounting period starts a fiscal year before the date
func FANoFiscalYear() *AppError {
	return raised(&AppError{Code: ErrFANoFiscalYear})
}

// FADeprTableNoLines: the depreciation table has no lines
func FADeprTableNoLines(code string) *AppError {
	return raised(&AppError{Code: ErrFADeprTableNoLines, Params: []string{code}})
}

// FADeprTableFirstDate: the First User-Defined Depr. Date must start an accounting period
func FADeprTableFirstDate(date, periodDate string) *AppError {
	return raised(&AppError{Code: ErrFADeprTableFirstDate, Params: []string{date, periodDate}})
}

// FADeprTablePeriodMissing / FADeprTablePeriodTooShort: the accounting periods of a table by
// periods
func FADeprTablePeriodMissing() *AppError {
	return raised(&AppError{Code: ErrFADeprTablePeriodMissing})
}

func FADeprTablePeriodTooShort() *AppError {
	return raised(&AppError{Code: ErrFADeprTablePeriodTooShort})
}

// FACustom1EntryOnDate: a depreciation must be posted on the Depr. Ending Date (Custom 1) first
func FACustom1EntryOnDate(faNo, deprBookCode, date string) *AppError {
	return raised(&AppError{Code: ErrFACustom1EntryOnDate, Params: []string{faNo, deprBookCode, date}})
}

// FACustom1BookValuePositive: the book value is positive on the Depr. Ending Date (Custom 1)
func FACustom1BookValuePositive(faNo, deprBookCode, date string) *AppError {
	return raised(&AppError{Code: ErrFACustom1BookValuePos, Params: []string{faNo, deprBookCode, date}})
}

// Disposal errors (codeunits 5632, 5606)
const (
	ErrFADisposalMethodChanged ErrorCode = "ERR_FA_DISPOSAL_METHOD_CHANGED"
	ErrFADisposalCancelFirst   ErrorCode = "ERR_FA_DISPOSAL_CANCEL_FIRST"
	ErrFADisposalLastDate      ErrorCode = "ERR_FA_DISPOSAL_LAST_DATE"
)

// FADisposalMethodChanged: the book's Disposal Calculation Method (table/field, value) differs
// from the one of the asset's earlier disposal
func FADisposalMethodChanged(faNo, deprBookCode, table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFADisposalMethodChanged, Table: table, Field: field, Params: []string{faNo, deprBookCode}, Value: value})
}

// FADisposalCancelFirst: the last disposal must be cancelled first
func FADisposalCancelFirst(faNo, deprBookCode, disposalEntryNo string) *AppError {
	return raised(&AppError{Code: ErrFADisposalCancelFirst, Params: []string{faNo, deprBookCode, disposalEntryNo}})
}

// FADisposalLastDate: the disposal date must be the asset's last date in the book
func FADisposalLastDate(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFADisposalLastDate, Params: []string{faNo, deprBookCode}})
}

// ErrFADuplicateCurrentJnl: duplication would put the line in the journal it comes from
const ErrFADuplicateCurrentJnl ErrorCode = "ERR_FA_DUPLICATE_CURRENT_JNL"

// FADuplicateCurrentJnl: you cannot duplicate using the current journal (check FA Journal Setup)
func FADuplicateCurrentJnl(table string) *AppError {
	return raised(&AppError{Code: ErrFADuplicateCurrentJnl, Table: table, WithTableCaption: true})
}

// Cancel FA Entries errors (codeunit 5624)
const (
	ErrFACancelSameBook   ErrorCode = "ERR_FA_CANCEL_SAME_BOOK"
	ErrFAAlreadyCanceled  ErrorCode = "ERR_FA_ALREADY_CANCELED"
	ErrFACannotBeCanceled ErrorCode = "ERR_FA_CANNOT_BE_CANCELED"
)

// FACancelSameBook: the canceled entries must all be in one depreciation book
func FACancelSameBook(table string) *AppError {
	return raised(&AppError{Code: ErrFACancelSameBook, Table: table, Field: "depreciation_book_code"})
}

// FAAlreadyCanceled: the entry has been canceled (its FA No. is blank)
func FAAlreadyCanceled(entryNo string) *AppError {
	return raised(&AppError{Code: ErrFAAlreadyCanceled, Params: []string{entryNo}})
}

// FACannotBeCanceled: a disposal entry is canceled by a disposal line (FA Posting Type, value)
func FACannotBeCanceled(table, entryNo string, value any) *AppError {
	return raised(&AppError{Code: ErrFACannotBeCanceled, Table: table, Field: "fa_posting_type", Params: []string{entryNo}, Value: value})
}

// FA reclassification errors (codeunits 5641, 5642)
const (
	ErrFAReclassSameBook       ErrorCode = "ERR_FA_RECLASS_SAME_BOOK"
	ErrFAReclassBudgeted       ErrorCode = "ERR_FA_RECLASS_BUDGETED"
	ErrFAMustNotBeBudgeted     ErrorCode = "ERR_FA_MUST_NOT_BE_BUDGETED"
	ErrFANotWhenBudgeted       ErrorCode = "ERR_FA_NOT_WHEN_BUDGETED"
	ErrFANotABudgetedAsset     ErrorCode = "ERR_FA_NOT_A_BUDGETED_ASSET"
	ErrFABudgetCustom1         ErrorCode = "ERR_FA_BUDGET_CUSTOM_1"
	ErrFAReclassSameAsset      ErrorCode = "ERR_FA_RECLASS_SAME_ASSET"
	ErrFAReclassDisposed       ErrorCode = "ERR_FA_RECLASS_DISPOSED"
	ErrFAReclassNoAcqCost      ErrorCode = "ERR_FA_RECLASS_NO_ACQ_COST"
	ErrFAReclassAmountTooLarge ErrorCode = "ERR_FA_RECLASS_AMOUNT_TOO_LARGE"
)

// FAReclassSameBook: the lines of a reclassification are all in one depreciation book
func FAReclassSameBook(table string) *AppError {
	return raised(&AppError{Code: ErrFAReclassSameBook, Table: table, Field: "depreciation_book_code"})
}

// FAReclassBudgeted: one asset is budgeted and the other is not (the budgeted one's field first)
func FAReclassBudgeted(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrFAReclassBudgeted, Table: table, Field: field, Field2: field2})
}

// FAReclassSameAsset: FA No. and New FA No. are the same asset
func FAReclassSameAsset(table string) *AppError {
	return raised(&AppError{Code: ErrFAReclassSameAsset, Table: table, Field: "fa_no", Field2: "new_fa_no"})
}

// FAReclassDisposed: the asset is disposed in the book
func FAReclassDisposed(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAReclassDisposed, Params: []string{faNo, deprBookCode}})
}

// FAReclassNoAcqCost: the asset has no acquisition cost in the book
func FAReclassNoAcqCost(faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAReclassNoAcqCost, Params: []string{faNo, deprBookCode}})
}

// FAReclassAmountTooLarge: Reclassify Acq. Cost Amount is above the asset's acquisition cost
func FAReclassAmountTooLarge(table, faNo, deprBookCode string) *AppError {
	return raised(&AppError{Code: ErrFAReclassAmountTooLarge, Table: table, Field: "reclassify_acq_cost_amount", Params: []string{faNo, deprBookCode}})
}

// FAMustNotBeBudgeted: a general journal line's fixed asset (field) must not be a budgeted asset
func FAMustNotBeBudgeted(table, field string) *AppError {
	return raised(&AppError{Code: ErrFAMustNotBeBudgeted, Table: table, Field: field})
}

// FANotWhenBudgeted: a field (Budgeted FA No.) must not be filled in when the line's asset (field2)
// is a budgeted asset
func FANotWhenBudgeted(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrFANotWhenBudgeted, Table: table, Field: field, Field2: field2})
}

// FANotABudgetedAsset: the asset a line's Budgeted FA No. names is not a budgeted asset
func FANotABudgetedAsset(faNo string) *AppError {
	return raised(&AppError{Code: ErrFANotABudgetedAsset, Params: []string{faNo}})
}

// FABudgetCustom1: a budget report cannot calculate a book with Use Custom 1 Depreciation
func FABudgetCustom1(table, field string) *AppError {
	return raised(&AppError{Code: ErrFABudgetCustom1, Table: table, Field: field})
}
