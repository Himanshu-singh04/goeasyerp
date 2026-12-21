package errors

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/debugbreak"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
)

// ErrorCode represents a unique error identifier for translation lookup
type ErrorCode string

// Error codes - these map to translation keys in errors.yaml
const (
	// Record operations
	ErrDuplicateRecord  ErrorCode = "ERR_DUPLICATE_RECORD"
	ErrRecordNotFound   ErrorCode = "ERR_RECORD_NOT_FOUND"
	ErrValidationFailed ErrorCode = "ERR_VALIDATION_FAILED"
	ErrRequiredField    ErrorCode = "ERR_REQUIRED_FIELD"
	ErrInvalidValue     ErrorCode = "ERR_INVALID_VALUE"
	// Field validation (table triggers): %1 is the field's caption
	ErrFieldTooLong             ErrorCode = "ERR_FIELD_TOO_LONG"
	ErrFieldTooShort            ErrorCode = "ERR_FIELD_TOO_SHORT"
	ErrFieldOutOfRange          ErrorCode = "ERR_FIELD_OUT_OF_RANGE"
	ErrFieldBelowMin            ErrorCode = "ERR_FIELD_BELOW_MIN"
	ErrFieldAboveMax            ErrorCode = "ERR_FIELD_ABOVE_MAX"
	ErrFieldFormat              ErrorCode = "ERR_FIELD_FORMAT"
	ErrRelatedNotFound          ErrorCode = "ERR_RELATED_NOT_FOUND"
	ErrRelatedInactive          ErrorCode = "ERR_RELATED_INACTIVE"
	ErrFieldMustBe              ErrorCode = "ERR_FIELD_MUST_BE"
	ErrFieldError               ErrorCode = "ERR_FIELD_ERROR"
	ErrEmailInvalid             ErrorCode = "ERR_EMAIL_INVALID"
	ErrDateFormulaInvalid       ErrorCode = "ERR_DATE_FORMULA_INVALID"
	ErrEmailDuplicate           ErrorCode = "ERR_EMAIL_DUPLICATE"
	ErrThemeWrongMode           ErrorCode = "ERR_THEME_WRONG_MODE"
	ErrFilterInvalid            ErrorCode = "ERR_FILTER_INVALID"
	ErrDeleteTooMany            ErrorCode = "ERR_DELETE_TOO_MANY"
	ErrDeleteTypeKey            ErrorCode = "ERR_DELETE_TYPE_KEY"
	ErrDeleteOneAtATime         ErrorCode = "ERR_DELETE_ONE_AT_A_TIME"
	ErrDeleteTypeCount          ErrorCode = "ERR_DELETE_TYPE_COUNT"
	ErrDeleteCountChanged       ErrorCode = "ERR_DELETE_COUNT_CHANGED"
	ErrCompanyDeleteSuper       ErrorCode = "ERR_COMPANY_DELETE_SUPER_ONLY"
	ErrCompanySuperOnly         ErrorCode = "ERR_COMPANY_SUPER_ONLY"
	ErrOwnUserRowsOnly          ErrorCode = "ERR_OWN_USER_ROWS_ONLY"
	ErrNoCompanyAccess          ErrorCode = "ERR_NO_COMPANY_ACCESS"
	ErrAppAuditSuperOnly        ErrorCode = "ERR_APP_AUDIT_SUPER_ONLY"
	ErrAppAuditCannotExcept     ErrorCode = "ERR_APP_AUDIT_CANNOT_EXCEPT"
	ErrAPITokenSuperOnly        ErrorCode = "ERR_API_TOKEN_SUPER_ONLY"
	ErrAPITokenInvalid          ErrorCode = "ERR_API_TOKEN_INVALID"
	ErrAPITokenSuperUser        ErrorCode = "ERR_API_TOKEN_SUPER_USER"
	ErrAPITokenUserInactive     ErrorCode = "ERR_API_TOKEN_USER_INACTIVE"
	ErrAPITokenExpiry           ErrorCode = "ERR_API_TOKEN_EXPIRY"
	ErrAPITokenRevoked          ErrorCode = "ERR_API_TOKEN_REVOKED"
	ErrAPITokenNotHere          ErrorCode = "ERR_API_TOKEN_NOT_HERE"
	ErrSMTPSetupSuperOnly       ErrorCode = "ERR_SMTP_SETUP_SUPER_ONLY"
	ErrSMTPServerNotAllowed     ErrorCode = "ERR_SMTP_SERVER_NOT_ALLOWED"
	ErrAISuperOnly              ErrorCode = "ERR_AI_SUPER_ONLY"
	ErrAIBaseURLHTTPS           ErrorCode = "ERR_AI_BASE_URL_HTTPS"
	ErrAIBaseURLNotAllowed      ErrorCode = "ERR_AI_BASE_URL_NOT_ALLOWED"
	ErrAIProviderNoAPIKey       ErrorCode = "ERR_AI_PROVIDER_NO_API_KEY"
	ErrAIProviderTestFailed     ErrorCode = "ERR_AI_PROVIDER_TEST_FAILED"
	ErrAIAgentSuper             ErrorCode = "ERR_AI_AGENT_SUPER"
	ErrAIAgentNoPassword        ErrorCode = "ERR_AI_AGENT_NO_PASSWORD"
	ErrAIAgentKindChange        ErrorCode = "ERR_AI_AGENT_KIND_CHANGE"
	ErrAIAgentNoRole            ErrorCode = "ERR_AI_AGENT_NO_ROLE"
	ErrAIAgentActiveNeeds       ErrorCode = "ERR_AI_AGENT_ACTIVE_NEEDS"
	ErrAIAgentNoSkill           ErrorCode = "ERR_AI_AGENT_NO_SKILL"
	ErrAIAgentSender            ErrorCode = "ERR_AI_AGENT_SENDER"
	ErrAIAgentServerNotAllowed  ErrorCode = "ERR_AI_AGENT_SERVER_NOT_ALLOWED"
	ErrAPITokenAIAgent          ErrorCode = "ERR_API_TOKEN_AI_AGENT"
	ErrAISkillUnknownTable      ErrorCode = "ERR_AI_SKILL_UNKNOWN_TABLE"
	ErrAISkillTableNotAllowed   ErrorCode = "ERR_AI_SKILL_TABLE_NOT_ALLOWED"
	ErrAISkillWriteNotRead      ErrorCode = "ERR_AI_SKILL_WRITE_NOT_READ"
	ErrAISkillUnknownRoutine    ErrorCode = "ERR_AI_SKILL_UNKNOWN_ROUTINE"
	ErrAISkillRoutineNotAllowed ErrorCode = "ERR_AI_SKILL_ROUTINE_NOT_ALLOWED"
	ErrAISkillBuiltInDelete     ErrorCode = "ERR_AI_SKILL_BUILT_IN_DELETE"
	ErrAISkillNotBuiltIn        ErrorCode = "ERR_AI_SKILL_NOT_BUILT_IN"
	ErrAIAgentRunSuper          ErrorCode = "ERR_AI_AGENT_RUN_SUPER"
	ErrAIAgentUserInactive      ErrorCode = "ERR_AI_AGENT_USER_INACTIVE"
	ErrAIAgentProviderBlocked   ErrorCode = "ERR_AI_AGENT_PROVIDER_BLOCKED"
	ErrAIAgentDayLimit          ErrorCode = "ERR_AI_AGENT_DAY_LIMIT"
	ErrAIAgentWrongCompany      ErrorCode = "ERR_AI_AGENT_WRONG_COMPANY"
	ErrAIAgentNoInput           ErrorCode = "ERR_AI_AGENT_NO_INPUT"
	ErrAIAgentEngineOff         ErrorCode = "ERR_AI_AGENT_ENGINE_OFF"
	ErrAIAgentRunStatus         ErrorCode = "ERR_AI_AGENT_RUN_STATUS"
	ErrAIAgentRunNoSource       ErrorCode = "ERR_AI_AGENT_RUN_NO_SOURCE"
	ErrAIAgentRunNoDocument     ErrorCode = "ERR_AI_AGENT_RUN_NO_DOCUMENT"
	ErrAIAgentNotActive         ErrorCode = "ERR_AI_AGENT_NOT_ACTIVE"
	ErrAIAgentMailboxMissing    ErrorCode = "ERR_AI_AGENT_MAILBOX_MISSING"
	ErrAIAgentMailboxLogin      ErrorCode = "ERR_AI_AGENT_MAILBOX_LOGIN"
	ErrAIAgentMailboxFailed     ErrorCode = "ERR_AI_AGENT_MAILBOX_FAILED"
	ErrAIAgentBatchStopped      ErrorCode = "ERR_AI_AGENT_BATCH_STOPPED"
	ErrAIAgentStartSuper        ErrorCode = "ERR_AI_AGENT_START_SUPER"
	ErrAIAgentParameter         ErrorCode = "ERR_AI_AGENT_PARAMETER"
	ErrAIAgentCleanupParameter  ErrorCode = "ERR_AI_AGENT_CLEANUP_PARAMETER"
	ErrAIAgentRunRetry          ErrorCode = "ERR_AI_AGENT_RUN_RETRY"
	ErrChangeLogSuperOnly       ErrorCode = "ERR_CHANGE_LOG_SUPER_ONLY"
	ErrChangeLogFieldUnknown    ErrorCode = "ERR_CHANGE_LOG_FIELD_UNKNOWN"
	ErrRolesSuperOnly           ErrorCode = "ERR_ROLES_SUPER_ONLY"
	ErrMemberSuperOnly          ErrorCode = "ERR_MEMBER_SUPER_ONLY"
	ErrMemberAllSuperOnly       ErrorCode = "ERR_MEMBER_ALL_SUPER_ONLY"
	ErrUserSuperOnly            ErrorCode = "ERR_USER_SUPER_ONLY"
	ErrReportNotScheduled       ErrorCode = "ERR_REPORT_NOT_SCHEDULED"
	ErrDateComprGLFilter        ErrorCode = "ERR_DATE_COMPR_GL_FILTER"
	ErrDeleteRecordFailed       ErrorCode = "ERR_DELETE_RECORD_FAILED"
	ErrCopyTooMany              ErrorCode = "ERR_COPY_TOO_MANY"
	ErrExportTooMany            ErrorCode = "ERR_EXPORT_TOO_MANY"
	ErrExportTooLarge           ErrorCode = "ERR_EXPORT_TOO_LARGE"
	ErrTooManyPreferences       ErrorCode = "ERR_TOO_MANY_PREFERENCES"
	ErrDatabaseLocked           ErrorCode = "ERR_DATABASE_LOCKED"
	ErrUserOwnSecurityFields    ErrorCode = "ERR_USER_OWN_SECURITY_FIELDS"
	ErrJobUserInactive          ErrorCode = "ERR_JOB_USER_INACTIVE"
	ErrSelectionTooMany         ErrorCode = "ERR_SELECTION_TOO_MANY"
	ErrTooManyRequests          ErrorCode = "ERR_TOO_MANY_REQUESTS"
	ErrCrossSiteRequest         ErrorCode = "ERR_CROSS_SITE_REQUEST"
	ErrTooManyJobs              ErrorCode = "ERR_TOO_MANY_JOBS"
	ErrInconsistent             ErrorCode = "ERR_INCONSISTENT"
	ErrPostedTable              ErrorCode = "ERR_POSTED_TABLE"
	ErrNotInTransaction         ErrorCode = "ERR_NOT_IN_TRANSACTION"
	ErrPostedTableApp           ErrorCode = "ERR_POSTED_TABLE_APP"
	ErrRecordSourceApp          ErrorCode = "ERR_RECORD_SOURCE_APP"
	ErrProtectedTable           ErrorCode = "ERR_PROTECTED_TABLE"
	ErrGLNotBalanced            ErrorCode = "ERR_GL_NOT_BALANCED"
	ErrGLCheckFailed            ErrorCode = "ERR_GL_CHECK_FAILED"
	ErrSecurityEventsFound      ErrorCode = "ERR_SECURITY_EVENTS_FOUND"
	ErrSecurityAlertParameter   ErrorCode = "ERR_SECURITY_ALERT_PARAMETER"
	ErrSecurityAlertKeepDays    ErrorCode = "ERR_SECURITY_ALERT_KEEP_DAYS"
	ErrPreviewExpired           ErrorCode = "ERR_PREVIEW_EXPIRED"
	ErrFieldNotEditable         ErrorCode = "ERR_FIELD_NOT_EDITABLE"
	ErrMustBeRoundedTo          ErrorCode = "ERR_MUST_BE_ROUNDED_TO"
	ErrDecimalPlaces            ErrorCode = "ERR_DECIMAL_PLACES_FORMAT"
	ErrSameCurrency             ErrorCode = "ERR_SAME_CURRENCY"
	ErrNoExchangeRate           ErrorCode = "ERR_NO_EXCHANGE_RATE"
	ErrFieldMustNotBe           ErrorCode = "ERR_FIELD_MUST_NOT_BE"
	ErrEndTotalNoBegin          ErrorCode = "ERR_END_TOTAL_NO_BEGIN"
	ErrPasteRecordFailed        ErrorCode = "ERR_PASTE_RECORD_FAILED"
	ErrDeleteFailed             ErrorCode = "ERR_DELETE_FAILED"
	ErrInsertFailed             ErrorCode = "ERR_INSERT_FAILED"
	ErrModifyFailed             ErrorCode = "ERR_MODIFY_FAILED"
	ErrEmptyPrimaryKey          ErrorCode = "ERR_EMPTY_PRIMARY_KEY"
	ErrTableNotFound            ErrorCode = "ERR_TABLE_NOT_FOUND"

	// Number series (codeunit NoSeriesManagement)
	ErrNoSeriesManual       ErrorCode = "ERR_NO_SERIES_MANUAL"
	ErrNoSeriesDefault      ErrorCode = "ERR_NO_SERIES_DEFAULT"
	ErrNoSeriesNoLineOnDate ErrorCode = "ERR_NO_SERIES_NO_LINE_ON_DATE"
	ErrNoSeriesNoLine       ErrorCode = "ERR_NO_SERIES_NO_LINE"
	ErrNoSeriesDateOrder    ErrorCode = "ERR_NO_SERIES_DATE_ORDER"
	ErrNoSeriesEndingNo     ErrorCode = "ERR_NO_SERIES_ENDING_NO"
	ErrNoSeriesNoNumber     ErrorCode = "ERR_NO_SERIES_NO_NUMBER"
	ErrNoSeriesNumberFormat ErrorCode = "ERR_NO_SERIES_NUMBER_FORMAT"
	ErrNoSeriesTooLong      ErrorCode = "ERR_NO_SERIES_TOO_LONG"

	// Deleting master records with ledger entries (MoveEntries)
	ErrDeleteHasEntries     ErrorCode = "ERR_DELETE_HAS_ENTRIES"
	ErrDeleteOpenEntries    ErrorCode = "ERR_DELETE_OPEN_ENTRIES"
	ErrDeleteInUse          ErrorCode = "ERR_DELETE_IN_USE"
	ErrDeleteBalanceNotZero ErrorCode = "ERR_DELETE_BALANCE_NOT_ZERO"
	// Fixed assets (classic FA messages)
	ErrFAMainAssetDelete ErrorCode = "ERR_FA_MAIN_ASSET_DELETE"
	ErrFAHasDeprBooks    ErrorCode = "ERR_FA_HAS_DEPR_BOOKS"
	ErrFANotDisposed     ErrorCode = "ERR_FA_NOT_DISPOSED"
	ErrFADeleteEntries   ErrorCode = "ERR_FA_DELETE_ENTRIES"
	ErrFABudgetEntries   ErrorCode = "ERR_FA_BUDGET_ENTRIES"
	ErrFABudgetInsurance ErrorCode = "ERR_FA_BUDGET_INSURANCE"
	ErrFAIsA             ErrorCode = "ERR_FA_IS_A"
	ErrFAIsNotA          ErrorCode = "ERR_FA_IS_NOT_A"
	ErrDeprBookInUse     ErrorCode = "ERR_DEPR_BOOK_IN_USE"
	ErrDeprBookInsurance ErrorCode = "ERR_DEPR_BOOK_INSURANCE"
	ErrRenameNotAllowed  ErrorCode = "ERR_RENAME_NOT_ALLOWED"
	ErrDateLater         ErrorCode = "ERR_DATE_LATER"
	// A field cannot change while the record has open ledger entries (Bank Account Currency Code)
	ErrChangeOpenEntries ErrorCode = "ERR_CHANGE_OPEN_ENTRIES"

	// Session/Auth
	ErrNoActiveSession    ErrorCode = "ERR_NO_ACTIVE_SESSION"
	ErrNotLoggedIn        ErrorCode = "ERR_NOT_LOGGED_IN"
	ErrInvalidCredentials ErrorCode = "ERR_INVALID_CREDENTIALS"
	ErrUserInactive       ErrorCode = "ERR_USER_INACTIVE"
	ErrUserNotFound       ErrorCode = "ERR_USER_NOT_FOUND"
	ErrUserRequired       ErrorCode = "ERR_USER_REQUIRED"
	ErrUsersExist         ErrorCode = "ERR_USERS_EXIST"
	ErrCreateUserFailed   ErrorCode = "ERR_CREATE_USER_FAILED"
	// ErrSetupTokenInvalid: the first user needs the installation's setup token (S37)
	ErrSetupTokenInvalid ErrorCode = "ERR_SETUP_TOKEN_INVALID"
	// Passwords (S38)
	ErrPasswordTooCommon      ErrorCode = "ERR_PASSWORD_TOO_COMMON"
	ErrPasswordHasUserID      ErrorCode = "ERR_PASSWORD_HAS_USER_ID"
	ErrPasswordCurrentInvalid ErrorCode = "ERR_PASSWORD_CURRENT_INVALID"

	// Request/Input
	ErrInvalidRequestBody  ErrorCode = "ERR_INVALID_REQUEST_BODY"
	ErrInvalidFields       ErrorCode = "ERR_INVALID_FIELDS"
	ErrUnknownField        ErrorCode = "ERR_UNKNOWN_FIELD"
	ErrInvalidFilters      ErrorCode = "ERR_INVALID_FILTERS"
	ErrInvalidSortField    ErrorCode = "ERR_INVALID_SORT_FIELD"
	ErrInvalidPageID       ErrorCode = "ERR_INVALID_PAGE_ID"
	ErrLanguageRequired    ErrorCode = "ERR_LANGUAGE_REQUIRED"
	ErrUnsupportedLanguage ErrorCode = "ERR_UNSUPPORTED_LANGUAGE"

	// Company
	ErrCompanyNotFound      ErrorCode = "ERR_COMPANY_NOT_FOUND"
	ErrCompanyVerifyFailed  ErrorCode = "ERR_COMPANY_VERIFY_FAILED"
	ErrCompanyRequired      ErrorCode = "ERR_COMPANY_REQUIRED"
	ErrCompanyInvalidName   ErrorCode = "ERR_COMPANY_INVALID_NAME"
	ErrCompanyNameLength    ErrorCode = "ERR_COMPANY_NAME_LENGTH"
	ErrCompanyListFailed    ErrorCode = "ERR_COMPANY_LIST_FAILED"
	ErrCompanyAlreadyExists ErrorCode = "ERR_COMPANY_ALREADY_EXISTS"
	ErrCompanyCreateFailed  ErrorCode = "ERR_COMPANY_CREATE_FAILED"
	ErrCompanyAccessDenied  ErrorCode = "ERR_COMPANY_ACCESS_DENIED"

	// Preferences
	ErrPreferenceNotFound     ErrorCode = "ERR_PREFERENCE_NOT_FOUND"
	ErrPreferenceSerialize    ErrorCode = "ERR_PREFERENCE_SERIALIZE"
	ErrPreferenceUpdateFailed ErrorCode = "ERR_PREFERENCE_UPDATE_FAILED"
	ErrPreferenceSaveFailed   ErrorCode = "ERR_PREFERENCE_SAVE_FAILED"
	ErrPreferenceDeleteFailed ErrorCode = "ERR_PREFERENCE_DELETE_FAILED"

	// Permissions
	ErrPermissionDenied ErrorCode = "ERR_PERMISSION_DENIED"
	// No Execute permission on a codeunit or report (id, name); a scheduled job's user (user, id)
	ErrNoPermissionCodeunit  ErrorCode = "ERR_NO_PERMISSION_CODEUNIT"
	ErrNoPermissionReport    ErrorCode = "ERR_NO_PERMISSION_REPORT"
	ErrAppDisabled           ErrorCode = "ERR_APP_DISABLED"
	ErrJobNoPermission       ErrorCode = "ERR_JOB_NO_PERMISSION"
	ErrJobNoReportPermission ErrorCode = "ERR_JOB_NO_REPORT_PERMISSION"

	// Menu/Pages
	ErrMenuNotFound ErrorCode = "ERR_MENU_NOT_FOUND"
	ErrPageNotFound ErrorCode = "ERR_PAGE_NOT_FOUND"
)

// AppError represents an application error with translation support
type AppError struct {
	Code   ErrorCode
	Params []string // %1, %2, %3 replacements
	// Table and Field name a table field the error is about: its caption in the message's
	// language becomes %1 (Params follow as %2, %3, ...)
	Table, Field string
	// Field2 (optional) is another field of Table: its caption follows Field's
	Field2 string
	// WithTableCaption puts Table's caption after the field captions
	WithTableCaption bool
	// Table2 (optional) is another table: its caption follows Table's
	Table2 string
	// Value (optional) is the last parameter, shown in the message's language: a boolean as
	// Yes/No, an option of the table field as its caption
	Value any
	// Values (optional) follow Value, each shown like it (several option values of Field)
	Values []any
	// Details (optional): what lies behind the error, shown on request (Show Entries)
	Details *Details
}

// raised: every AppError is made through it, so the debugger's breakOnError stops where an
// error is raised (foundation/debugbreak; nothing happens without the debugger)
func raised(e *AppError) *AppError {
	debugbreak.Error(e)
	return e
}

// Error implements the error interface
func (e *AppError) Error() string {
	return e.Message("en-US")
}

// Message returns the translated, formatted error message
func (e *AppError) Message(language string) string {
	ts := i18n.GetInstance()
	key := "errors." + string(e.Code)
	template := ts.Translate(key, language)

	var params []string
	var captions []string
	if e.Field != "" {
		captions = append(captions, ts.FieldCaption(e.Table, e.Field, language))
	}
	if e.Field2 != "" {
		captions = append(captions, ts.FieldCaption(e.Table, e.Field2, language))
	}
	if e.WithTableCaption {
		captions = append(captions, ts.TableCaption(e.Table, language))
	}
	if e.Table2 != "" {
		captions = append(captions, ts.TableCaption(e.Table2, language))
	}
	params = append(captions, e.Params...)
	if e.Value != nil {
		params = append(params, e.formatValue(language))
	}
	for _, v := range e.Values {
		params = append(params, (raised(&AppError{Table: e.Table, Field: e.Field, Value: v})).formatValue(language))
	}

	// Replace placeholders %1, %2, %3, etc. with params
	result := template
	for i, param := range params {
		placeholder := "%" + string(rune('1'+i))
		result = strings.ReplaceAll(result, placeholder, param)
	}

	return result
}

// Helper constructors for common errors

// DuplicateRecord creates an error for duplicate record insertion
func DuplicateRecord(tableName, value string) *AppError {
	return raised(&AppError{
		Code:   ErrDuplicateRecord,
		Params: []string{tableName, value},
	})
}

// RecordNotFound creates an error for record not found
func RecordNotFound(tableName, value string) *AppError {
	return raised(&AppError{
		Code:   ErrRecordNotFound,
		Params: []string{tableName, value},
	})
}

// ValidationFailed creates an error for validation failure
func ValidationFailed(fieldName, reason string) *AppError {
	return raised(&AppError{
		Code:   ErrValidationFailed,
		Params: []string{fieldName, reason},
	})
}

// RequiredField creates an error for missing required field
func RequiredField(fieldName string) *AppError {
	return raised(&AppError{
		Code:   ErrRequiredField,
		Params: []string{fieldName},
	})
}

// InvalidValue creates an error for invalid field value
func InvalidValue(fieldName, value string) *AppError {
	return raised(&AppError{
		Code:   ErrInvalidValue,
		Params: []string{fieldName, value},
	})
}

// FieldRequired: a table field that must have a value is empty
func FieldRequired(table, field string) *AppError {
	return raised(&AppError{Code: ErrRequiredField, Table: table, Field: field})
}

// FieldTooLong: a table field's value has more than max characters
func FieldTooLong(table, field string, max int) *AppError {
	return raised(&AppError{Code: ErrFieldTooLong, Table: table, Field: field, Params: []string{strconv.Itoa(max)}})
}

// FieldTooShort: a table field's value has fewer than min characters
func FieldTooShort(table, field string, min int) *AppError {
	return raised(&AppError{Code: ErrFieldTooShort, Table: table, Field: field, Params: []string{strconv.Itoa(min)}})
}

// FieldBelowMin: a table field's value is below its minimum (a range with only a lower bound)
func FieldBelowMin(table, field, min string) *AppError {
	return raised(&AppError{Code: ErrFieldBelowMin, Table: table, Field: field, Params: []string{min}})
}

// FieldAboveMax: a table field's value is above its maximum (a range with only an upper bound)
func FieldAboveMax(table, field, max string) *AppError {
	return raised(&AppError{Code: ErrFieldAboveMax, Table: table, Field: field, Params: []string{max}})
}

// FieldOutOfRange: a table field's value is outside min..max
func FieldOutOfRange(table, field, min, max string) *AppError {
	return raised(&AppError{Code: ErrFieldOutOfRange, Table: table, Field: field, Params: []string{min, max}})
}

// FieldFormat: a table field's value does not have the expected format (e.g. "xx-XX")
func FieldFormat(table, field, format string) *AppError {
	return raised(&AppError{Code: ErrFieldFormat, Table: table, Field: field, Params: []string{format}})
}

// RelatedNotFound: a table field refers to a record (value) that does not exist
func RelatedNotFound(table, field, value string) *AppError {
	return raised(&AppError{Code: ErrRelatedNotFound, Table: table, Field: field, Params: []string{value}})
}

// formatValue is Value in the language: Yes/No, an option's caption, otherwise as printed
func (e *AppError) formatValue(language string) string {
	ts := i18n.GetInstance()
	switch v := e.Value.(type) {
	case bool:
		key := "terms.no"
		if v {
			key = "terms.yes"
		}
		return ts.CommonTranslation(key, language)
	case interface{ IsValid() bool }:
		// an option (its String() is the English option value)
		name := fmt.Sprint(v)
		if caption := ts.OptionCaption(e.Table, e.Field, i18n.Key(name), language); !strings.HasPrefix(caption, "tables.") {
			return caption
		}
		return name
	}
	return fmt.Sprint(e.Value)
}

// NoSeriesManual: numbers of a series may not be entered manually (field Manual Nos. of
// table No. Series, series code)
func NoSeriesManual(table, field, series string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesManual, Table: table, Field: field, WithTableCaption: true, Params: []string{series}})
}

// NoSeriesDefault: a series does not assign numbers automatically (field Default Nos.)
func NoSeriesDefault(table, field, series string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesDefault, Table: table, Field: field, WithTableCaption: true, Params: []string{series}})
}

// NoSeriesNoLineOnDate: a series has lines but none open on the date
func NoSeriesNoLineOnDate(series, date string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesNoLineOnDate, Params: []string{series, date}})
}

// NoSeriesNoLine: a series has no lines
func NoSeriesNoLine(series string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesNoLine, Params: []string{series}})
}

// NoSeriesDateOrder: a series in date order cannot give a number on a date before its last
// date used
func NoSeriesDateOrder(series, lastDate string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesDateOrder, Params: []string{series, lastDate}})
}

// NoSeriesEndingNo: a series has no numbers after its ending number (also the warning
// when the warning number is reached)
func NoSeriesEndingNo(endingNo, series string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesEndingNo, Params: []string{endingNo, series}})
}

// NoSeriesNoNumber: a number series field (e.g. Starting No.) holds a value without a number
func NoSeriesNoNumber(table, field string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesNoNumber, Table: table, Field: field})
}

// NoSeriesNumberFormat: a number series field's number format differs from Last No. Used's
func NoSeriesNumberFormat(table, field, lastNoUsedField string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesNumberFormat, Table: table, Field: field, Field2: lastNoUsedField})
}

// NoSeriesTooLong: a number would become longer than 20 characters
func NoSeriesTooLong(no string) *AppError {
	return raised(&AppError{Code: ErrNoSeriesTooLong, Params: []string{no}})
}

// DeleteHasEntries: a record (table, key) cannot be deleted while it has ledger entries in a
// fiscal year that is not closed
func DeleteHasEntries(table, key string) *AppError {
	return raised(&AppError{Code: ErrDeleteHasEntries, Table: table, WithTableCaption: true, Params: []string{key}})
}

// DeleteOpenEntries: a record (table, key) cannot be deleted while it has open ledger entries
func DeleteOpenEntries(table, key string) *AppError {
	return raised(&AppError{Code: ErrDeleteOpenEntries, Table: table, WithTableCaption: true, Params: []string{key}})
}

// DeleteInUse: a record (table, key) cannot be deleted while a field of another table's record
// refers to it
func DeleteInUse(table, key, usedByTable, usedByField string) *AppError {
	return raised(&AppError{Code: ErrDeleteInUse, Table: usedByTable, Field: usedByField, WithTableCaption: true, Table2: table, Params: []string{key}})
}

// DeleteBalanceNotZero: a record (table, key) cannot be deleted while its ledger entries have a
// balance
func DeleteBalanceNotZero(table, key string) *AppError {
	return raised(&AppError{Code: ErrDeleteBalanceNotZero, Table: table, WithTableCaption: true, Params: []string{key}})
}

// FAMainAssetDelete: a main asset cannot be deleted
func FAMainAssetDelete() *AppError { return raised(&AppError{Code: ErrFAMainAssetDelete}) }

// FAHasDeprBooks: a fixed asset (key) still has depreciation books with entries
func FAHasDeprBooks(table, key string) *AppError {
	return raised(&AppError{Code: ErrFAHasDeprBooks, Table: table, WithTableCaption: true, Params: []string{key}})
}

// FANotDisposed: only disposed fixed assets with entries can be deleted
func FANotDisposed() *AppError { return raised(&AppError{Code: ErrFANotDisposed}) }

// FADeleteEntries: a fixed asset has ledger entries in a fiscal year that is not closed
func FADeleteEntries() *AppError { return raised(&AppError{Code: ErrFADeleteEntries}) }

// FABudgetEntries: Budgeted Asset cannot change for a fixed asset with ledger entries
func FABudgetEntries(table, field string) *AppError {
	return raised(&AppError{Code: ErrFABudgetEntries, Table: table, Field: field})
}

// FABudgetInsurance: Budgeted Asset cannot change for a fixed asset with insurance coverage
func FABudgetInsurance(table, field string) *AppError {
	return raised(&AppError{Code: ErrFABudgetInsurance, Table: table, Field: field})
}

// FAIsA / FAIsNotA: a fixed asset (key) is / is not a main asset or component (value: the
// option of field Main Asset/Component)
func FAIsA(table, field, key string, value any) *AppError {
	return raised(&AppError{Code: ErrFAIsA, Table: table, Field: field, WithTableCaption: true, Params: []string{key}, Value: value})
}

func FAIsNotA(table, field, key string, value any) *AppError {
	return raised(&AppError{Code: ErrFAIsNotA, Table: table, Field: field, WithTableCaption: true, Params: []string{key}, Value: value})
}

// DeprBookInUse: a depreciation book has fixed assets
func DeprBookInUse() *AppError { return raised(&AppError{Code: ErrDeprBookInUse}) }

// DeprBookInsurance: a depreciation book is the insurance book of a setup table's field
func DeprBookInsurance(table, field, book string) *AppError {
	return raised(&AppError{Code: ErrDeprBookInsurance, Table: table, Field: field, WithTableCaption: true, Params: []string{book}})
}

// RenameNotAllowed: records of a table cannot be renamed
func RenameNotAllowed(table string) *AppError {
	return raised(&AppError{Code: ErrRenameNotAllowed, Table: table, WithTableCaption: true})
}

// DateLater: a date field is later than another (field2)
func DateLater(table, field, field2 string) *AppError {
	return raised(&AppError{Code: ErrDateLater, Table: table, Field: field, Field2: field2})
}

// ChangeOpenEntries: a field of a bank account cannot change while it has open ledger entries
func ChangeOpenEntries(table, field string) *AppError {
	return raised(&AppError{Code: ErrChangeOpenEntries, Table: table, Field: field})
}

// TableRecordExists: a record of a table (key: its key values) exists already — the table's
// caption in the user's language ("Customer C00010 already exists"), e.g. a number a number
// series gave that is taken
func TableRecordExists(table, key string) *AppError {
	return raised(&AppError{Code: ErrDuplicateRecord, Table: table, WithTableCaption: true, Params: []string{key}})
}

// TableInsertFailed, TableModifyFailed, TableDeleteFailed: a record could not be written for
// another reason than a trigger or a taken key (a database error) — the table's caption in the
// user's language
func TableInsertFailed(table string) *AppError {
	return raised(&AppError{Code: ErrInsertFailed, Table: table, WithTableCaption: true})
}

func TableModifyFailed(table, key string) *AppError {
	return raised(&AppError{Code: ErrModifyFailed, Table: table, WithTableCaption: true, Params: []string{key}})
}

func TableDeleteFailed(table, key string) *AppError {
	return raised(&AppError{Code: ErrDeleteFailed, Table: table, WithTableCaption: true, Params: []string{key}})
}

// TableRecordNotFound: a record of a table (key: its key values) does not exist — the
// table's caption in the user's language (Get without IF)
func TableRecordNotFound(table, key string) *AppError {
	return raised(&AppError{Code: ErrRecordNotFound, Table: table, WithTableCaption: true, Params: []string{key}})
}

// FieldMustBeValue: a table field must have a certain value (TestField with a value); the
// value is shown in the user's language (Yes/No, option captions)
func FieldMustBeValue(table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFieldMustBe, Table: table, Field: field, Value: value})
}

// FieldMustBe: a table field must have a certain value (TestField with a value)
func FieldMustBe(table, field, value string) *AppError {
	return raised(&AppError{Code: ErrFieldMustBe, Table: table, Field: field, Params: []string{value}})
}

// FieldErrorText: an error about a table field with a translated text (FieldError)
func FieldErrorText(table, field, text string) *AppError {
	return raised(&AppError{Code: ErrFieldError, Table: table, Field: field, Params: []string{text}})
}

// RelatedInactive: a table field refers to a record (value) that may not be used
func RelatedInactive(table, field, value string) *AppError {
	return raised(&AppError{Code: ErrRelatedInactive, Table: table, Field: field, Params: []string{value}})
}

// DateFormulaInvalid: a date formula field holds a value (formula) that is not a date formula
func DateFormulaInvalid(table, field, formula string) *AppError {
	return raised(&AppError{Code: ErrDateFormulaInvalid, Table: table, Field: field, Params: []string{formula}})
}

// EmailInvalid: a table field's e-mail address list holds an item (address) that is not
// an e-mail address
func EmailInvalid(table, field, address string) *AppError {
	return raised(&AppError{Code: ErrEmailInvalid, Table: table, Field: field, Params: []string{address}})
}

// ThemeWrongMode: a theme slot (light/dark theme) holds a theme made for the other mode
func ThemeWrongMode(table, field, theme string) *AppError {
	return raised(&AppError{Code: ErrThemeWrongMode, Table: table, Field: field, Params: []string{theme}})
}

// EmailDuplicate: a table field's e-mail address list holds an address twice
func EmailDuplicate(table, field, address string) *AppError {
	return raised(&AppError{Code: ErrEmailDuplicate, Table: table, Field: field, Params: []string{address}})
}

// FilterInvalid: a filter expression the user typed for a field is not valid for its type
func FilterInvalid(table, field, expr string) *AppError {
	return raised(&AppError{Code: ErrFilterInvalid, Table: table, Field: field, Params: []string{expr}})
}

// DeleteTooMany: a bulk delete selected more records than one delete may remove
func DeleteTooMany(max int) *AppError {
	return raised(&AppError{Code: ErrDeleteTooMany, Params: []string{strconv.Itoa(max)}})
}

// DeleteTypeKey: a record whose delete must name it (type_to_delete) was deleted without its key
// typed by the user
func DeleteTypeKey(tableCaption, key string) *AppError {
	return raised(&AppError{Code: ErrDeleteTypeKey, Params: []string{tableCaption, key}})
}

// DeleteOneAtATime: records whose delete must name them (type_to_delete) are deleted one at a
// time
func DeleteOneAtATime(tableCaption string) *AppError {
	return raised(&AppError{Code: ErrDeleteOneAtATime, Params: []string{tableCaption}})
}

// DeleteTypeCount: a bulk delete of more than a few records without their number typed by the
// user
func DeleteTypeCount(count int) *AppError {
	return raised(&AppError{Code: ErrDeleteTypeCount, Params: []string{strconv.Itoa(count)}})
}

// DeleteCountChanged: the list holds another number of records than the user confirmed (records
// were added or deleted since): nothing was deleted
func DeleteCountChanged(now, confirmed int) *AppError {
	return raised(&AppError{Code: ErrDeleteCountChanged, Params: []string{strconv.Itoa(now), strconv.Itoa(confirmed)}})
}

// ReportNotScheduled: a report that deletes entries for good (date compression) runs only from
// its page, after its question — never as a scheduled job
func ReportNotScheduled(reportID int) *AppError {
	return raised(&AppError{Code: ErrReportNotScheduled, Params: []string{strconv.Itoa(reportID)}})
}

// DateComprGLFilter: the G/L date compression takes no filters (an account filter would move
// one side of each transaction to another date)
func DateComprGLFilter(filter string) *AppError {
	return raised(&AppError{Code: ErrDateComprGLFilter, Params: []string{filter}})
}

// AppAuditSuperOnly: only a SUPER user approves a finding of the app audit (S55)
func AppAuditSuperOnly() *AppError {
	return raised(&AppError{Code: ErrAppAuditSuperOnly})
}

// AppAuditCannotExcept: a finding of the rule cannot be approved — the audit could not read the
// file
func AppAuditCannotExcept(rule string) *AppError {
	return raised(&AppError{Code: ErrAppAuditCannotExcept, Params: []string{rule}})
}

// APITokenSuperOnly: only a SUPER user makes, revokes or changes API tokens
func APITokenSuperOnly() *AppError {
	return raised(&AppError{Code: ErrAPITokenSuperOnly})
}

// APITokenInvalid: a bearer token that is refused (one message whatever the reason, so the
// answer does not tell an outsider which tokens exist; the reason is in the security event)
func APITokenInvalid() *AppError {
	return raised(&AppError{Code: ErrAPITokenInvalid})
}

// APITokenSuperUser: no API token for a user with the role SUPER (a token is for an
// integration, not for administration)
func APITokenSuperUser(userID string) *AppError {
	return raised(&AppError{Code: ErrAPITokenSuperUser, Params: []string{userID}})
}

// APITokenUserInactive: no API token for a user that is not active
func APITokenUserInactive(userID string) *AppError {
	return raised(&AppError{Code: ErrAPITokenUserInactive, Params: []string{userID}})
}

// APITokenExpiry: a token's last day must be after today
func APITokenExpiry() *AppError {
	return raised(&AppError{Code: ErrAPITokenExpiry})
}

// APITokenRevoked: the token is revoked already
func APITokenRevoked(tokenID string) *AppError {
	return raised(&AppError{Code: ErrAPITokenRevoked, Params: []string{tokenID}})
}

// APITokenNotHere: a request with an API token cannot switch company, log out or change a
// password (the token is bound to its company and the user has no browser session)
func APITokenNotHere() *AppError {
	return raised(&AppError{Code: ErrAPITokenNotHere})
}

// SMTPSetupSuperOnly: only a SUPER user changes where the server sends mail (S49)
func SMTPSetupSuperOnly() *AppError {
	return raised(&AppError{Code: ErrSMTPSetupSuperOnly})
}

// SMTPServerNotAllowed: the SMTP server entered is an address the server does not connect to
// (loopback, link-local …; the reason in English)
func SMTPServerNotAllowed(server, reason string) *AppError {
	return raised(&AppError{Code: ErrSMTPServerNotAllowed, Params: []string{server, reason}})
}

// AISuperOnly: only a SUPER user sets up the AI providers and agents
func AISuperOnly() *AppError {
	return raised(&AppError{Code: ErrAISuperOnly})
}

// AIProviderBaseURLHTTPS: an AI provider's Base URL must be an https address
func AIProviderBaseURLHTTPS(address string) *AppError {
	return raised(&AppError{Code: ErrAIBaseURLHTTPS, Params: []string{address}})
}

// AIProviderBaseURLNotAllowed: the Base URL's host is an address the server does not connect to
// (loopback, link-local …; the reason in English)
func AIProviderBaseURLNotAllowed(address, reason string) *AppError {
	return raised(&AppError{Code: ErrAIBaseURLNotAllowed, Params: []string{address, reason}})
}

// AIProviderNoAPIKey: the provider has no API key
func AIProviderNoAPIKey(provider string) *AppError {
	return raised(&AppError{Code: ErrAIProviderNoAPIKey, Params: []string{provider}})
}

// AIProviderTestFailed: Test Connection got no answer, or a refusal (the service's message)
func AIProviderTestFailed(provider, message string) *AppError {
	return raised(&AppError{Code: ErrAIProviderTestFailed, Params: []string{provider, message}})
}

// AIAgentSuper: an AI agent's user never has the role SUPER
func AIAgentSuper(userID string) *AppError {
	return raised(&AppError{Code: ErrAIAgentSuper, Params: []string{userID}})
}

// AIAgentNoPassword: an AI agent's user has no password
func AIAgentNoPassword(userID string) *AppError {
	return raised(&AppError{Code: ErrAIAgentNoPassword, Params: []string{userID}})
}

// AIAgentKindChange: a user with an AI Agent record stays of kind AI Agent
func AIAgentKindChange(userID string) *AppError {
	return raised(&AppError{Code: ErrAIAgentKindChange, Params: []string{userID}})
}

// AIAgentNoRole: the agent's user has no role in the agent's company
func AIAgentNoRole(userID, company string) *AppError {
	return raised(&AppError{Code: ErrAIAgentNoRole, Params: []string{userID, company}})
}

// AIAgentActiveNeeds: an active agent needs the field filled in (the field's caption first)
func AIAgentActiveNeeds(table, field, userID string) *AppError {
	return raised(&AppError{Code: ErrAIAgentActiveNeeds, Table: table, Field: field, Params: []string{userID}})
}

// AIAgentNoSkill: an active agent needs a skill
func AIAgentNoSkill(userID string) *AppError {
	return raised(&AppError{Code: ErrAIAgentNoSkill, Params: []string{userID}})
}

// AIAgentSender: an Allowed Senders entry is neither an e-mail address nor @domain
func AIAgentSender(entry string) *AppError {
	return raised(&AppError{Code: ErrAIAgentSender, Params: []string{entry}})
}

// AIAgentServerNotAllowed: the mailbox server is an address the server does not connect to
// (the reason in English)
func AIAgentServerNotAllowed(server, reason string) *AppError {
	return raised(&AppError{Code: ErrAIAgentServerNotAllowed, Params: []string{server, reason}})
}

// APITokenAIAgent: no API token for an AI agent's user
func APITokenAIAgent(userID string) *AppError {
	return raised(&AppError{Code: ErrAPITokenAIAgent, Params: []string{userID}})
}

// AISkillUnknownTable: a skill names a table that does not exist
func AISkillUnknownTable(table string) *AppError {
	return raised(&AppError{Code: ErrAISkillUnknownTable, Params: []string{table}})
}

// AISkillTableNotAllowed: a skill names a table an agent may not use that way (security,
// setup, posted entries)
func AISkillTableNotAllowed(table string) *AppError {
	return raised(&AppError{Code: ErrAISkillTableNotAllowed, Params: []string{table}})
}

// AISkillWriteNotRead: a table in Write Tables is not in Read Tables
func AISkillWriteNotRead(table string) *AppError {
	return raised(&AppError{Code: ErrAISkillWriteNotRead, Params: []string{table}})
}

// AISkillUnknownRoutine: a skill names a routine, report or function that does not exist
func AISkillUnknownRoutine(routine string) *AppError {
	return raised(&AppError{Code: ErrAISkillUnknownRoutine, Params: []string{routine}})
}

// AISkillRoutineNotAllowed: a skill names a posting or administration routine
func AISkillRoutineNotAllowed(routine string) *AppError {
	return raised(&AppError{Code: ErrAISkillRoutineNotAllowed, Params: []string{routine}})
}

// AISkillBuiltInDelete: a built-in skill is not deleted
func AISkillBuiltInDelete(code string) *AppError {
	return raised(&AppError{Code: ErrAISkillBuiltInDelete, Params: []string{code}})
}

// AISkillNotBuiltIn: Reset to Default on a skill that is not built in
func AISkillNotBuiltIn(code string) *AppError {
	return raised(&AppError{Code: ErrAISkillNotBuiltIn, Params: []string{code}})
}

// AIAgentRunSuper: an agent whose user is SUPER in a company does not run
func AIAgentRunSuper(agent string) *AppError {
	return raised(&AppError{Code: ErrAIAgentRunSuper, Params: []string{agent}})
}

// AIAgentUserInactive: the agent's user is not active
func AIAgentUserInactive(agent string) *AppError {
	return raised(&AppError{Code: ErrAIAgentUserInactive, Params: []string{agent}})
}

// AIAgentProviderBlocked: the agent's provider is blocked or missing
func AIAgentProviderBlocked(agent, provider string) *AppError {
	return raised(&AppError{Code: ErrAIAgentProviderBlocked, Params: []string{agent, provider}})
}

// AIAgentDayLimit: the agent's runs of today cost its Max Cost per Day
func AIAgentDayLimit(agent, limit string) *AppError {
	return raised(&AppError{Code: ErrAIAgentDayLimit, Params: []string{agent, limit}})
}

// AIAgentWrongCompany: an agent runs only in its own company
func AIAgentWrongCompany(agent, company string) *AppError {
	return raised(&AppError{Code: ErrAIAgentWrongCompany, Params: []string{agent, company}})
}

// AIAgentNoInput: a Try needs a text or a file
func AIAgentNoInput() *AppError {
	return raised(&AppError{Code: ErrAIAgentNoInput})
}

// AIAgentEngineOff: no engine (code run outside the server)
func AIAgentEngineOff() *AppError {
	return raised(&AppError{Code: ErrAIAgentEngineOff})
}

// AIAgentRunStatus: a run's status only goes to Reviewed, from Done, Needs Review or Failed
func AIAgentRunStatus(run, status string) *AppError {
	return raised(&AppError{Code: ErrAIAgentRunStatus, Params: []string{run, status}})
}

// AIAgentRunNoSource: the run's source file is gone (or there was none)
func AIAgentRunNoSource(run string) *AppError {
	return raised(&AppError{Code: ErrAIAgentRunNoSource, Params: []string{run}})
}

// AIAgentRunNoDocument: the run inserted no record
func AIAgentRunNoDocument(run string) *AppError {
	return raised(&AppError{Code: ErrAIAgentRunNoDocument, Params: []string{run}})
}

// AIAgentNotActive: only an active agent reads its mailbox
func AIAgentNotActive(agent string) *AppError {
	return raised(&AppError{Code: ErrAIAgentNotActive, Params: []string{agent}})
}

// AIAgentMailboxMissing: the agent's mailbox is not filled in
func AIAgentMailboxMissing(agent string) *AppError {
	return raised(&AppError{Code: ErrAIAgentMailboxMissing, Params: []string{agent}})
}

// AIAgentMailboxLogin: the mail server refused the agent's login
func AIAgentMailboxLogin(agent string) *AppError {
	return raised(&AppError{Code: ErrAIAgentMailboxLogin, Params: []string{agent}})
}

// AIAgentMailboxFailed: the agent's mailbox could not be read
func AIAgentMailboxFailed(agent, reason string) *AppError {
	return raised(&AppError{Code: ErrAIAgentMailboxFailed, Params: []string{agent, reason}})
}

// AIAgentBatchStopped: the batch stopped before the inbox was done (the e-mails left wait for the next one)
func AIAgentBatchStopped(agent, reason string) *AppError {
	return raised(&AppError{Code: ErrAIAgentBatchStopped, Params: []string{agent, reason}})
}

// AIAgentStartSuper: only a SUPER user starts an agent or schedules it
func AIAgentStartSuper() *AppError {
	return raised(&AppError{Code: ErrAIAgentStartSuper})
}

// AIAgentParameter: routine 911's Parameter names no AI agent
func AIAgentParameter(parameter string) *AppError {
	return raised(&AppError{Code: ErrAIAgentParameter, Params: []string{parameter}})
}

// AIAgentCleanupParameter: routine 912 takes KEEP_DAYS=<days>, at least 1
func AIAgentCleanupParameter(parameter string) *AppError {
	return raised(&AppError{Code: ErrAIAgentCleanupParameter, Params: []string{parameter}})
}

// AIAgentRunRetry: only a run that needs review or failed is run again
func AIAgentRunRetry(run, status string) *AppError {
	return raised(&AppError{Code: ErrAIAgentRunRetry, Params: []string{run, status}})
}

// ChangeLogSetupSuperOnly: only a SUPER user changes what the change log records (S47)
func ChangeLogSetupSuperOnly() *AppError {
	return raised(&AppError{Code: ErrChangeLogSuperOnly})
}

// ChangeLogFieldUnknown: Change Log Setup (Field) names a field the table does not have
func ChangeLogFieldUnknown(tableNo, fieldNo string) *AppError {
	return raised(&AppError{Code: ErrChangeLogFieldUnknown, Params: []string{fieldNo, tableNo}})
}

// CompanyDeleteSuperOnly: only a SUPER user deletes a company (with all its data)
func CompanyDeleteSuperOnly(name string) *AppError {
	return raised(&AppError{Code: ErrCompanyDeleteSuper, Params: []string{name}})
}

// NoCompanyAccess: the user has roles in no existing company
func NoCompanyAccess(userID string) *AppError {
	return raised(&AppError{Code: ErrNoCompanyAccess, Params: []string{userID}})
}

// OwnUserRowsOnly: a per-user table's rows of another user are changed by a SUPER user only
func OwnUserRowsOnly(table, userID string) *AppError {
	return raised(&AppError{Code: ErrOwnUserRowsOnly, Params: []string{table, userID}})
}

// CompanySuperOnly: only a SUPER user creates or renames a company
func CompanySuperOnly() *AppError {
	return raised(&AppError{Code: ErrCompanySuperOnly})
}

// RolesSuperOnly: roles and their permissions hold for every company, so only a user who is
// SUPER in all companies changes them
func RolesSuperOnly() *AppError {
	return raised(&AppError{Code: ErrRolesSuperOnly})
}

// MemberSuperOnly: a role in a company is given or removed only by a user who is SUPER there
// (blank company: in all companies)
func MemberSuperOnly(company string) *AppError {
	if company == "" {
		return raised(&AppError{Code: ErrMemberAllSuperOnly})
	}
	return raised(&AppError{Code: ErrMemberSuperOnly, Params: []string{company}})
}

// UserSuperOnly: another user is changed only by a user who is SUPER wherever that user has
// roles
func UserSuperOnly(userID string) *AppError {
	return raised(&AppError{Code: ErrUserSuperOnly, Params: []string{userID}})
}

// DeleteRecordFailed: a record of a bulk delete could not be deleted (reason: its trigger's
// message); nothing was deleted
func DeleteRecordFailed(tableCaption, key, reason string) *AppError {
	return raised(&AppError{Code: ErrDeleteRecordFailed, Params: []string{tableCaption, key, sentence(reason)}})
}

// MustBeRoundedTo: a precision field is not a multiple of another precision
func MustBeRoundedTo(table, field, precision string) *AppError {
	return raised(&AppError{Code: ErrMustBeRoundedTo, Table: table, Field: field, Params: []string{precision}})
}

// DecimalPlacesFormat: a decimal places setting is not "n" or "min:max" (0–9)
func DecimalPlacesFormat(table, field string) *AppError {
	return raised(&AppError{Code: ErrDecimalPlaces, Table: table, Field: field})
}

// SameCurrency: an exchange rate's currency and relational currency are the same
func SameCurrency(table, field string) *AppError {
	return raised(&AppError{Code: ErrSameCurrency, Table: table, Field: field})
}

// NoExchangeRate: a currency has no exchange rate on or before a date
func NoExchangeRate(currency, date string) *AppError {
	return raised(&AppError{Code: ErrNoExchangeRate, Params: []string{currency, date}})
}

// FieldMustNotBeValue: as FieldMustNotBe, with the value in the user's language (an option's
// caption, Yes/No)
func FieldMustNotBeValue(table, field string, value any) *AppError {
	return raised(&AppError{Code: ErrFieldMustNotBe, Table: table, Field: field, Value: value})
}

// FieldMustNotBe: a table field has a value that does not allow the change (FieldError without
// text: "Account Type must not be Posting")
func FieldMustNotBe(table, field, value string) *AppError {
	return raised(&AppError{Code: ErrFieldMustNotBe, Table: table, Field: field, Params: []string{value}})
}

// EndTotalWithoutBeginTotal: indenting the chart of accounts found an End-Total account
// without a Begin-Total before it
func EndTotalWithoutBeginTotal(account string) *AppError {
	return raised(&AppError{Code: ErrEndTotalNoBegin, Params: []string{account}})
}

// FieldNotEditable: a page tried to change a read-only field (editable: false)
func FieldNotEditable(table, field string) *AppError {
	return raised(&AppError{Code: ErrFieldNotEditable, Table: table, Field: field})
}

// Inconsistent: a transaction cannot be committed while tables are inconsistent (Consistent)
func Inconsistent(tables string) *AppError {
	return raised(&AppError{Code: ErrInconsistent, Params: []string{tables}})
}

// GLNotBalanced: a transaction's G/L entries do not balance on a posting date — the document,
// the date and the difference, formatted for the user; nothing was saved
func GLNotBalanced(documentNo, postingDate, difference string) *AppError {
	return raised(&AppError{Code: ErrGLNotBalanced, Params: []string{documentNo, postingDate, difference}})
}

// GLCheckFailed: the G/L check (codeunit 904) found posting dates and transactions that do not
// balance, gaps in the entry numbers or register problems (the counts)
func GLCheckFailed(dates, transactions, gaps, registers string) *AppError {
	return raised(&AppError{Code: ErrGLCheckFailed, Params: []string{dates, transactions, gaps, registers}})
}

// SecurityEventsFound: routine 909 Security Event Alerts found events to report — events
// reported one by one, users with many refused requests, failed logins (0: not too many)
func SecurityEventsFound(events, users, failedLogins string) *AppError {
	return raised(&AppError{Code: ErrSecurityEventsFound, Params: []string{events, users, failedLogins}})
}

// SecurityAlertKeepDays: routine 909 keeps the security events at least minimum days (0: all)
func SecurityAlertKeepDays(days, minimum int) *AppError {
	return raised(&AppError{Code: ErrSecurityAlertKeepDays, Params: []string{fmt.Sprint(days), fmt.Sprint(minimum)}})
}

// SecurityAlertParameter: a part of routine 909's parameter it does not understand
func SecurityAlertParameter(part string) *AppError {
	return raised(&AppError{Code: ErrSecurityAlertParameter, Params: []string{part}})
}

// PreviewExpired: a posting preview that is no longer kept (or not the user's)
func PreviewExpired() *AppError {
	return raised(&AppError{Code: ErrPreviewExpired})
}

// ProtectedTable: a security or system table (protected: true) written by code that may not —
// without a user who may, or many records at once
func ProtectedTable(table string) *AppError {
	return raised(&AppError{Code: ErrProtectedTable, Table: table, WithTableCaption: true})
}

// PostedTable: the records of a posted table (ledger entries, registers) are written by posting
// only — the table API cannot insert, delete or rename them (tableCaption: translated)
func PostedTable(tableCaption string) *AppError {
	return raised(&AppError{Code: ErrPostedTable, Params: []string{tableCaption}})
}

// PostedTableApp: an extension app's code wrote a posted table (ledger entries, registers)
// itself instead of posting (table: its name; the caption is shown)
func PostedTableApp(table string) *AppError {
	return raised(&AppError{Code: ErrPostedTableApp, Table: table, WithTableCaption: true})
}

// RecordSourceApp: an app opened a record from a record source of its own (S68; table: its
// name, the caption is shown)
func RecordSourceApp(table string) *AppError {
	return raised(&AppError{Code: ErrRecordSourceApp, Table: table, WithTableCaption: true})
}

// NotInTransaction: a posting (or a table marked inconsistent) outside a database transaction,
// where a refused posting could not be undone (table: its name; the caption is shown)
func NotInTransaction(table string) *AppError {
	return raised(&AppError{Code: ErrNotInTransaction, Table: table, WithTableCaption: true})
}

// SelectionTooMany: more records are selected than a codeunit may be run on (max)
func SelectionTooMany(max int) *AppError {
	return raised(&AppError{Code: ErrSelectionTooMany, Params: []string{strconv.Itoa(max)}})
}

// CopyTooMany: a copy or paste holds more records than one copy/paste may (max)
func CopyTooMany(max int) *AppError {
	return raised(&AppError{Code: ErrCopyTooMany, Params: []string{strconv.Itoa(max)}})
}

// ExportTooMany: a list export of more records than may be exported at once (filter the list)
func ExportTooMany(count, max int) *AppError {
	return raised(&AppError{Code: ErrExportTooMany, Params: []string{strconv.Itoa(count), strconv.Itoa(max)}})
}

// ExportTooLarge: a list export whose file grew over the limit (megabytes): fewer columns or
// records
func ExportTooLarge(maxMB int) *AppError {
	return raised(&AppError{Code: ErrExportTooLarge, Params: []string{strconv.Itoa(maxMB)}})
}

// TooManyPreferences: a user saving more layouts or presets of one kind than are kept
func TooManyPreferences(max int) *AppError {
	return raised(&AppError{Code: ErrTooManyPreferences, Params: []string{strconv.Itoa(max)}})
}

// UserOwnSecurityFields: a user changing their own Kind, API Only, Active or password through
// the record
func UserOwnSecurityFields() *AppError {
	return raised(&AppError{Code: ErrUserOwnSecurityFields})
}

// JobUserInactive: a scheduled job whose user no longer exists or is not active
func JobUserInactive(userID string) *AppError {
	return raised(&AppError{Code: ErrJobUserInactive, Params: []string{userID}})
}

// DatabaseLocked: the database waited too long for records another user's work holds
func DatabaseLocked() *AppError {
	return raised(&AppError{Code: ErrDatabaseLocked})
}

// PasteRecordFailed: record n of total of a paste could not be inserted (reason: the
// insert's message, naming the record); nothing was pasted
func PasteRecordFailed(n, total int, reason string) *AppError {
	return raised(&AppError{Code: ErrPasteRecordFailed, Params: []string{strconv.Itoa(n), strconv.Itoa(total), sentence(reason)}})
}

// sentence ends a message that is followed by another sentence with a full stop
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") || strings.HasSuffix(s, "!") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
}

// DeleteFailed creates an error for failed delete operation
func DeleteFailed(tableName, value string) *AppError {
	return raised(&AppError{
		Code:   ErrDeleteFailed,
		Params: []string{tableName, value},
	})
}

// InsertFailed creates an error for failed insert operation
func InsertFailed(tableName string) *AppError {
	return raised(&AppError{
		Code:   ErrInsertFailed,
		Params: []string{tableName},
	})
}

// ModifyFailed creates an error for failed modify operation
func ModifyFailed(tableName, value string) *AppError {
	return raised(&AppError{
		Code:   ErrModifyFailed,
		Params: []string{tableName, value},
	})
}

// NoActiveSession creates an error for missing session
func NoActiveSession() *AppError {
	return raised(&AppError{
		Code:   ErrNoActiveSession,
		Params: []string{},
	})
}

// TableNotFound creates an error for unknown table
func TableNotFound(tableName string) *AppError {
	return raised(&AppError{
		Code:   ErrTableNotFound,
		Params: []string{tableName},
	})
}

// EmptyPrimaryKey creates an error for empty primary key value
func EmptyPrimaryKey(tableName string) *AppError {
	return raised(&AppError{
		Code:   ErrEmptyPrimaryKey,
		Params: []string{tableName},
	})
}

// NotLoggedIn creates an error for no user logged in
func NotLoggedIn() *AppError {
	return raised(&AppError{Code: ErrNotLoggedIn})
}

// InvalidCredentials creates an error for invalid login credentials
func InvalidCredentials() *AppError {
	return raised(&AppError{Code: ErrInvalidCredentials})
}

// UserInactive creates an error for inactive user account
func UserInactive() *AppError {
	return raised(&AppError{Code: ErrUserInactive})
}

// UserNotFound creates an error for user not found
func UserNotFound() *AppError {
	return raised(&AppError{Code: ErrUserNotFound})
}

// UserRequired creates an error for missing user ID/password
func UserRequired() *AppError {
	return raised(&AppError{Code: ErrUserRequired})
}

// UsersExist creates an error when trying to create first user but users already exist
func UsersExist() *AppError {
	return raised(&AppError{Code: ErrUsersExist})
}

// SetupTokenInvalid: the setup token given for the first user is missing or wrong
func SetupTokenInvalid() *AppError {
	return raised(&AppError{Code: ErrSetupTokenInvalid})
}

// PasswordTooCommon: the password is one of the commonly used passwords
func PasswordTooCommon() *AppError {
	return raised(&AppError{Code: ErrPasswordTooCommon})
}

// PasswordHasUserID: the password contains the user's user ID
func PasswordHasUserID() *AppError {
	return raised(&AppError{Code: ErrPasswordHasUserID})
}

// PasswordCurrentInvalid: the current password given to change it is wrong
func PasswordCurrentInvalid() *AppError {
	return raised(&AppError{Code: ErrPasswordCurrentInvalid})
}

// CreateUserFailed creates an error for failed user creation
func CreateUserFailed() *AppError {
	return raised(&AppError{Code: ErrCreateUserFailed})
}

// InvalidRequestBody creates an error for invalid JSON body
func InvalidRequestBody() *AppError {
	return raised(&AppError{Code: ErrInvalidRequestBody})
}

// InvalidFields creates an error for invalid fields parameter
func InvalidFields() *AppError {
	return raised(&AppError{Code: ErrInvalidFields})
}

// UnknownField: a field named in a request (compact fields) that the table does not have, or
// one it never sends (sensitive)
func UnknownField(field, tableCaption string) *AppError {
	return raised(&AppError{Code: ErrUnknownField, Params: []string{field, tableCaption}})
}

// InvalidFilters creates an error for invalid filters parameter
func InvalidFilters() *AppError {
	return raised(&AppError{Code: ErrInvalidFilters})
}

// InvalidSortField creates an error for a sort_by field that is not a column of the table
func InvalidSortField() *AppError {
	return raised(&AppError{Code: ErrInvalidSortField})
}

// InvalidPageID creates an error for invalid page ID
func InvalidPageID() *AppError {
	return raised(&AppError{Code: ErrInvalidPageID})
}

// LanguageRequired creates an error for missing language
func LanguageRequired() *AppError {
	return raised(&AppError{Code: ErrLanguageRequired})
}

// UnsupportedLanguage creates an error for unsupported language code
func UnsupportedLanguage(languageCode string) *AppError {
	return raised(&AppError{
		Code:   ErrUnsupportedLanguage,
		Params: []string{languageCode},
	})
}

// CompanyNotFound creates an error for company not found
func CompanyNotFound() *AppError {
	return raised(&AppError{Code: ErrCompanyNotFound})
}

// CompanyVerifyFailed creates an error for failed company verification
func CompanyVerifyFailed() *AppError {
	return raised(&AppError{Code: ErrCompanyVerifyFailed})
}

// CompanyRequired creates an error for missing company name
func CompanyRequired() *AppError {
	return raised(&AppError{Code: ErrCompanyRequired})
}

// CompanyInvalidName creates an error for invalid company name characters
func CompanyInvalidName() *AppError {
	return raised(&AppError{Code: ErrCompanyInvalidName})
}

// CompanyNameLength creates an error for invalid company name length
func CompanyNameLength() *AppError {
	return raised(&AppError{Code: ErrCompanyNameLength})
}

// CompanyListFailed creates an error for failed company listing
func CompanyListFailed() *AppError {
	return raised(&AppError{Code: ErrCompanyListFailed})
}

// CompanyAlreadyExists creates an error for company already exists
func CompanyAlreadyExists(companyName string) *AppError {
	return raised(&AppError{
		Code:   ErrCompanyAlreadyExists,
		Params: []string{companyName},
	})
}

// CompanyCreateFailed creates an error for failed company creation
func CompanyCreateFailed() *AppError {
	return raised(&AppError{Code: ErrCompanyCreateFailed})
}

// CompanyAccessDenied creates an error when user is not allowed to access a company
func CompanyAccessDenied(companyName string) *AppError {
	return raised(&AppError{
		Code:   ErrCompanyAccessDenied,
		Params: []string{companyName},
	})
}

// PreferenceNotFound creates an error for preference not found
func PreferenceNotFound() *AppError {
	return raised(&AppError{Code: ErrPreferenceNotFound})
}

// PreferenceSerialize creates an error for failed preference serialization
func PreferenceSerialize() *AppError {
	return raised(&AppError{Code: ErrPreferenceSerialize})
}

// PreferenceUpdateFailed creates an error for failed preference update
func PreferenceUpdateFailed() *AppError {
	return raised(&AppError{Code: ErrPreferenceUpdateFailed})
}

// PreferenceSaveFailed creates an error for failed preference save
func PreferenceSaveFailed() *AppError {
	return raised(&AppError{Code: ErrPreferenceSaveFailed})
}

// PreferenceDeleteFailed creates an error for failed preference deletion
func PreferenceDeleteFailed() *AppError {
	return raised(&AppError{Code: ErrPreferenceDeleteFailed})
}

// PermissionDenied creates an error for permission denied on a table operation
// NoPermissionCodeunit: the user may not run the codeunit (no Execute permission)
func NoPermissionCodeunit(id int, name string) *AppError {
	return raised(&AppError{Code: ErrNoPermissionCodeunit, Params: []string{fmt.Sprint(id), name}})
}

// NoPermissionReport: the user may not run the report (no Execute permission)
func NoPermissionReport(id int, name string) *AppError {
	return raised(&AppError{Code: ErrNoPermissionReport, Params: []string{fmt.Sprint(id), name}})
}

// AppDisabled: the object or function belongs to an extension app that is disabled
func AppDisabled() *AppError {
	return raised(&AppError{Code: ErrAppDisabled})
}

// JobNoPermission: a Job Queue entry's user may not run its codeunit
func JobNoPermission(userID string, id int) *AppError {
	return raised(&AppError{Code: ErrJobNoPermission, Params: []string{userID, fmt.Sprint(id)}})
}

// JobNoReportPermission: the job's user may not run its report (Execute permission)
func JobNoReportPermission(userID string, id int) *AppError {
	return raised(&AppError{Code: ErrJobNoReportPermission, Params: []string{userID, fmt.Sprint(id)}})
}

func PermissionDenied(operation, tableName string) *AppError {
	return raised(&AppError{
		Code:   ErrPermissionDenied,
		Params: []string{operation, tableName},
	})
}

// MenuNotFound creates an error for menu not found
func MenuNotFound() *AppError {
	return raised(&AppError{Code: ErrMenuNotFound})
}

// PageNotFound creates an error for page not found
func PageNotFound(pageID string) *AppError {
	return raised(&AppError{
		Code:   ErrPageNotFound,
		Params: []string{pageID},
	})
}

// TooManyRequests: a client sent more requests than the rate limit allows
func TooManyRequests() *AppError {
	return raised(&AppError{Code: ErrTooManyRequests})
}

// CrossSiteRequest: a change sent from another site (a form or script of another web site
// acting with the user's session), refused
func CrossSiteRequest() *AppError {
	return raised(&AppError{Code: ErrCrossSiteRequest})
}

// TooManyJobs: the user already runs as many routines and reports (limit) as one user may at once
func TooManyJobs(limit int) *AppError {
	return raised(&AppError{Code: ErrTooManyJobs, Params: []string{strconv.Itoa(limit)}})
}
