package handlers

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"

	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/periods"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// matrixMaxRows / matrixMaxColumns: the most rows and periods a matrix returns at once
const (
	matrixMaxRows    = 1000
	matrixMaxColumns = 24
)

// matrixColumn is a period of a matrix
type matrixColumn struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Name  string `json:"name,omitempty"`
}

// matrixRow is a record of a matrix: its key, the row fields, the value its drilldown filters
// on and the cells (one per column, as text like the record's decimals)
type matrixRow struct {
	Key       string                 `json:"key"`
	Fields    map[string]interface{} `json:"fields"`
	Drilldown string                 `json:"drilldown,omitempty"`
	Values    []string               `json:"values"`
	// Record: what the row's actions need of its record (as stored, not as shown) — its primary
	// key and the fields their filters and page parameters take; only with row actions
	Record map[string]interface{} `json:"record,omitempty"`
}

// matrixRequest is what both matrix endpoints take: the card section, the card's record, the
// user's filters and the view
type matrixRequest struct {
	Section string                 `json:"section"`
	Record  map[string]interface{} `json:"record"`
	Filters []ftables.FieldFilter  `json:"filters"`
	ViewBy  int                    `json:"view_by"`
	ViewAs  int                    `json:"view_as"` // 0 Net Change, 1 Balance at Date
	// Matrix: the first column contains Date (blank: the work date), after moving Step periods;
	// Columns periods
	Date    string `json:"date"`
	Step    int    `json:"step"`
	Columns int    `json:"columns"`
	// Validate: the cell of row Key in the period Start..End takes Value (a number as typed,
	// multiplied by the rounding factor's 1000 / 1000000)
	Key            string `json:"key"`
	Start          string `json:"start"`
	End            string `json:"end"`
	Value          string `json:"value"`
	RoundingFactor int    `json:"rounding_factor"` // 0 None, 1 "1", 2 "1000", 3 "1000000"
	// ColumnFilters: a calculated matrix's column — its own filters (MatrixColumn.DrilldownFilters)
	ColumnFilters map[string]string `json:"column_filters"`
	// ClosingEntries: 0 Include, 1 Exclude (a matrix with closing_entries)
	ClosingEntries int `json:"closing_entries"`
	// Column: the cell's column of a calculated matrix's drilldown (row Key, the period of Date)
	Column int `json:"column"`
}

// matrixContext is a matrix request checked: the section, the rows' table and a record of it
// with the card record's and the user's FlowFilters set
type matrixContext struct {
	pageID   int
	page     *pages.PageDefinition
	matrix   *pages.Matrix
	req      matrixRequest
	language string
	sess     *session.Session
	src      ftables.Source
}

// openMatrix reads and checks a matrix request (the section exists, the user may read the card's
// and the rows' tables)
func (h *PageTriggersHandler) openMatrix(c *fiber.Ctx) (*matrixContext, error) {
	sess := getSession(c)
	if sess == nil {
		return nil, c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	language := sess.GetLanguage()
	pageID, err := strconv.Atoi(c.Params("id"))
	if err != nil {
		return nil, c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.InvalidPageID().Message(language)))
	}
	page, err := pages.GetRegistry().GetPage(pageID)
	if err != nil {
		return nil, c.Status(fiber.StatusNotFound).JSON(apitypes.NewErrorResponse(apperrors.PageNotFound(c.Params("id")).Message(language)))
	}
	var req matrixRequest
	if err := c.BodyParser(&req); err != nil {
		return nil, c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message(language)))
	}
	var matrix *pages.Matrix
	for _, s := range page.Page.Layout.Sections {
		if s.Name == req.Section && s.Matrix != nil {
			matrix = s.Matrix
		}
	}
	if req.Section == "" {
		matrix = page.Page.Layout.Matrix // a matrix page
	}
	if matrix == nil {
		return nil, c.Status(fiber.StatusNotFound).JSON(apitypes.NewErrorResponse(apperrors.InvalidFields().Message(language)))
	}
	for _, table := range []string{page.Page.SourceTable, matrix.Table} {
		if !sess.IsSuper && !sess.HasPermission(table, session.PermRead) {
			return nil, c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(apperrors.PermissionDenied(string(session.PermRead), table).Message(language)))
		}
	}
	if _, ok := gtables.GetTableFactory(matrix.Table); !ok {
		return nil, c.Status(fiber.StatusNotFound).JSON(apitypes.NewErrorResponse(apperrors.TableNotFound(matrix.Table).Message(language)))
	}
	return &matrixContext{pageID: pageID, page: page, matrix: matrix, req: req, language: language, sess: sess,
		src: ftables.DBSource(h.db, sess.GetCompany(), h.dbType)}, nil
}

// rowRecord: a record of the rows' table in db with the card record's and the user's FlowFilters
func (m *matrixContext) rowRecord(db ftables.Source) (ftables.Table, error) {
	factory, _ := gtables.GetTableFactory(m.matrix.Table)
	rec := factory()
	rec.InitWithDBType(db.GetDB(), db.GetCompany(), db.GetDBType())
	for rowField, recordField := range m.matrix.RowFilters {
		if !ftables.SetExactFilter(rec, rowField, fmt.Sprint(m.req.Record[recordField])) {
			return nil, apperrors.InvalidFilters()
		}
	}
	for rowField, recordField := range m.matrix.RecordFilters {
		value := fmt.Sprint(m.req.Record[recordField])
		if m.req.Record[recordField] == nil || value == "" {
			continue
		}
		if err := rec.SetFlowFilter(rowField, value); err != nil {
			return nil, err
		}
	}
	if m.matrix.CardDateFilter == "" {
		if err := m.setUserFilters(rec); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

// setUserFilters puts the filters the user set above the matrix (those the matrix offers) into
// the record's FlowFilters
func (m *matrixContext) setUserFilters(rec ftables.Table) error {
	allowed := map[string]bool{}
	for _, f := range m.matrix.Filters {
		allowed[f.Source] = true
	}
	for _, f := range m.req.Filters {
		if !allowed[f.Field] || f.Expression == "" {
			continue
		}
		if err := rec.SetFlowFilter(f.Field, f.Expression); err != nil {
			return err
		}
	}
	return nil
}

// cardRecord is the card's record as the page sent it; a matrix with a CardDateFilter puts the
// period (dateFilter) and the user's filters into its FlowFilters
func (m *matrixContext) cardRecord(src ftables.Source, dateFilter string) (ftables.Table, error) {
	factory, _ := gtables.GetTableFactory(m.page.Page.SourceTable)
	card := factory()
	card.InitWithDBType(src.GetDB(), src.GetCompany(), src.GetDBType())
	card.FromMap(m.req.Record)
	if m.matrix.CardDateFilter != "" {
		err := card.SetFlowFilter(m.matrix.CardDateFilter, dateFilter)
		if err != nil {
			return nil, err
		}
		err = m.setUserFilters(card)
		if err != nil {
			return nil, err
		}
	}
	return card, nil
}

// calculatedDateFilter: a calculated matrix's period as its date filter — Net Change the period,
// Balance at Date (a matrix with view_as) up to its end
func (m *matrixContext) calculatedDateFilter(period periods.Period) string {
	if m.matrix.ClosingEntries {
		return periods.ClosingEntriesDateFilter(m.src, period, m.matrix.ViewAs && m.req.ViewAs == 1, periods.ClosingEntries(m.req.ClosingEntries))
	}
	if m.matrix.ViewAs {
		return m.dateFilter(period.Start.String(), period.End.String())
	}
	return period.Start.String() + ".." + period.End.String()
}

// dateFilter: a column's period as the date filter of the view (Balance at Date: up to its end)
func (m *matrixContext) dateFilter(start, end string) string {
	if m.matrix.ClosingEntries {
		startDate, _ := types.NewDateFromString(start)
		endDate, _ := types.NewDateFromString(end)
		return periods.ClosingEntriesDateFilter(m.src, periods.Period{Start: startDate, End: endDate}, m.req.ViewAs == 1, periods.ClosingEntries(m.req.ClosingEntries))
	}
	if m.req.ViewAs == 1 {
		return ".." + end
	}
	if start == end {
		return start
	}
	return start + ".." + end
}

// Matrix calculates a card's matrix section (classic matrix forms, G/L Budget by Periods): body
// {"section", "record", "filters": [{field, expression}], "view_by" (0 Day … 5 Accounting
// Period), "view_as" (0 Net Change, 1 Balance at Date), "date" (the first column contains it;
// blank: the work date, by month/quarter/accounting period the start of its year), "step" (periods to move first), "columns"}. It returns {"columns":
// [{start, end, name}], "rows": [{key, fields, drilldown, values}], "date": the first column's
// start}.
// POST /api/pages/:id/matrix
func (h *PageTriggersHandler) Matrix(c *fiber.Ctx) error {
	m, err := h.openMatrix(c)
	if m == nil {
		return err
	}
	fcodeunits.SetCurrentContext(m.sess.GetUserID(), m.sess.GetUserName(), m.sess.GetCompany(), m.language)
	fcodeunits.SetCurrentAccess(m.sess) // the triggers' permission checks see the user's
	defer fcodeunits.ClearCurrentContext()
	if m.matrix.Calculated {
		return m.calculated(c)
	}

	// the columns: the periods from the date
	viewBy := periods.PeriodType(m.req.ViewBy)
	if viewBy < periods.Day || viewBy > periods.AccountingPeriod {
		viewBy = periods.Month
	}
	columnCount := m.req.Columns
	if columnCount <= 0 || columnCount > matrixMaxColumns {
		columnCount = 12
	}
	// without a date: from the work date — months, quarters and accounting periods from the
	// start of its year (a budget's year)
	date, _ := types.NewDateFromString(m.req.Date)
	if date.IsZero() {
		workDate := system.WorkDate()
		date = workDate
		switch viewBy {
		case periods.Month, periods.Quarter, periods.AccountingPeriod:
			date = types.NewDate(workDate.Year(), time.January, 1)
		}
	}
	columns := []matrixColumn{}
	period, found := periods.FindDate(m.src, "", date, viewBy)
	if found && m.req.Step != 0 {
		period, _ = periods.NextDate(m.src, m.req.Step, period, viewBy)
	}
	for found && len(columns) < columnCount {
		columns = append(columns, matrixColumn{Start: period.Start.String(), End: period.End.String(), Name: period.Name})
		next, steps := periods.NextDate(m.src, 1, period, viewBy)
		if steps == 0 {
			break
		}
		period = next
	}

	// the rows: the records of the table in its key order
	rec, err := m.rowRecord(m.src)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	var records []map[string]interface{}
	var keys []string
	var actionRecords []map[string]interface{}
	actionFields := m.rowActionFields(rec)
	for found := rec.FindSet(); found && len(records) < matrixMaxRows; found = rec.Next() {
		records = append(records, rec.ToMap())
		keys = append(keys, ftables.KeyString(rec)) // all key fields: rows of a composite key differ
		actionRecords = append(actionRecords, pickFields(rec, actionFields))
	}
	// option fields are shown by their caption in the user's language
	options := optionCaptions(m.matrix.Table, rec, m.language)
	rows := make([]matrixRow, len(records))
	for i, data := range records {
		fields := map[string]interface{}{}
		public := map[string]interface{}{}
		for k, v := range data {
			public[k] = v
		}
		for _, f := range m.matrix.Fields {
			fields[f.Source] = public[f.Source]
			captions, isOption := options[f.Source]
			if isOption {
				fields[f.Source] = captions[fmt.Sprint(public[f.Source])]
			}
			if f.IndentField != "" {
				fields[f.IndentField] = public[f.IndentField]
			}
			if f.StyleExpr != nil {
				fields[f.StyleExpr.Field] = public[f.StyleExpr.Field]
			}
		}
		drilldown := ""
		if m.matrix.DrilldownRowValue != "" {
			drilldown = fmt.Sprint(public[m.matrix.DrilldownRowValue])
			if public[m.matrix.DrilldownRowValue] == nil {
				drilldown = ""
			}
		}
		if drilldown == "" {
			drilldown = keys[i]
		}
		rows[i] = matrixRow{Key: keys[i], Fields: fields, Drilldown: drilldown, Values: make([]string, len(columns)), Record: actionRecords[i]}
	}
	// the cells: per column one calculation over all rows
	for j, column := range columns {
		if err := rec.SetFlowFilter(m.matrix.DateFilter, m.dateFilter(column.Start, column.End)); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
		}
		values := make([]map[string]interface{}, len(records))
		for i, data := range records {
			values[i] = map[string]interface{}{}
			for k, v := range data {
				values[i][k] = v
			}
		}
		rec.CalcFieldsForRecords(values, m.matrix.Value)
		for i := range values {
			rows[i].Values[j] = fmt.Sprint(values[i][m.matrix.Value])
		}
	}
	first := ""
	if len(columns) > 0 {
		first = columns[0].Start
	}
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{"columns": columns, "rows": rows, "date": first}))
}

// MatrixValidate enters a value into a cell of a card's matrix section: the row's record with
// the cell's FlowFilters goes to the page's OnMatrixValidate trigger, in one transaction (body:
// the matrix request with "key", "start", "end", "value", "rounding_factor").
// POST /api/pages/:id/matrix/validate
func (h *PageTriggersHandler) MatrixValidate(c *fiber.Ctx) error {
	m, err := h.openMatrix(c)
	if m == nil {
		return err
	}
	if !m.matrix.Editable || !pages.HasMatrixValidate(m.pageID) {
		return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(apperrors.FieldNotEditable(m.matrix.Table, m.matrix.Value).Message(m.language)))
	}
	// A cell's trigger inserts, changes or deletes the entries behind it (a discount of 0 is
	// deleted, a budget's dates move): Insert, Modify and Delete on the entry table; a matrix
	// that names none is entered by SUPER users only
	if !m.sess.IsSuper {
		if m.matrix.EntryTable == "" {
			return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(apperrors.PermissionDenied(string(session.PermModify), m.matrix.Table).Message(m.language)))
		}
		for _, op := range []session.PermissionOperation{session.PermInsert, session.PermModify, session.PermDelete} {
			if !m.sess.HasPermission(m.matrix.EntryTable, op) {
				return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(apperrors.PermissionDenied(string(op), m.matrix.EntryTable).Message(m.language)))
			}
		}
	}
	value := types.Decimal{}
	if m.req.Value != "" {
		value, err = types.NewDecimalFromString(m.req.Value)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(apperrors.InvalidValue(m.matrix.Value, m.req.Value).Message(m.language)))
		}
	}
	// classic EvaluateAmount: amounts shown in thousands or millions are typed so
	switch m.req.RoundingFactor {
	case 2:
		value = value.Mul(types.NewDecimalFromInt(1000))
	case 3:
		value = value.Mul(types.NewDecimalFromInt(1000000))
	}

	fcodeunits.SetCurrentContext(m.sess.GetUserID(), m.sess.GetUserName(), m.sess.GetCompany(), m.language)
	fcodeunits.SetCurrentAccess(m.sess) // the triggers' permission checks see the user's
	defer fcodeunits.ClearCurrentContext()

	tx, err := ftables.BeginTransaction(h.db)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	src := ftables.DBSource(tx, m.sess.GetCompany(), h.dbType)
	rec, err := m.rowRecord(src)
	if err == nil && m.matrix.DateFilter != "" {
		err = rec.SetFlowFilter(m.matrix.DateFilter, m.dateFilter(m.req.Start, m.req.End))
	}
	if err == nil {
		err = rec.GetOrError(parseRecordKey(m.req.Key, rec))
	}
	var card ftables.Table
	if err == nil {
		card, err = m.cardRecord(src, m.dateFilter(m.req.Start, m.req.End))
	}
	if err == nil {
		err = pages.RunMatrixValidate(m.pageID, card, rec, m.req.ColumnFilters, value)
	}
	if err != nil {
		_ = ftables.Rollback(tx)
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	if err := ftables.Commit(tx); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{}))
}

// calculated answers a calculated matrix (an account schedule's overview): the period of the
// view containing the date (blank: the work date) moved by Step goes into the rows' date filter,
// the rows are the records in the row filters, and the page's OnMatrixCalculate trigger gives
// the columns and the cells. It returns {"columns": [{name, decimal_places, percent}], "rows",
// "period": {start, end, name}, "date"}.
func (m *matrixContext) calculated(c *fiber.Ctx) error {
	viewBy := periods.PeriodType(m.req.ViewBy)
	if viewBy < periods.Day || viewBy > periods.AccountingPeriod {
		viewBy = periods.Month
	}
	date, _ := types.NewDateFromString(m.req.Date)
	if date.IsZero() {
		date = system.WorkDate()
	}
	period, found := periods.FindDate(m.src, "", date, viewBy)
	if found && m.req.Step != 0 {
		period, _ = periods.NextDate(m.src, m.req.Step, period, viewBy)
	}
	empty := map[string]interface{}{"columns": []pages.MatrixColumn{}, "rows": []matrixRow{}, "date": ""}
	if !found {
		return c.JSON(apitypes.NewSuccessResponse(empty))
	}
	rec, err := m.rowRecord(m.src)
	if err == nil {
		// Net Change: the period; Balance at Date (a matrix with view_as): up to its end
		if m.matrix.DateFilter != "" {
			err = rec.SetFlowFilter(m.matrix.DateFilter, m.calculatedDateFilter(period))
		}
	}
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	card, err := m.cardRecord(m.src, m.calculatedDateFilter(period))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}

	rows := []matrixRow{}
	actionFields := m.rowActionFields(rec)
	for found := rec.FindSet(); found && len(rows) < matrixMaxRows; found = rec.Next() {
		data := rec.ToMap()
		fields := map[string]interface{}{}
		for _, f := range m.matrix.Fields {
			fields[f.Source] = data[f.Source]
			if f.IndentField != "" {
				fields[f.IndentField] = data[f.IndentField]
			}
			if f.StyleExpr != nil {
				fields[f.StyleExpr.Field] = data[f.StyleExpr.Field]
			}
		}
		drilldown := ""
		if m.matrix.DrilldownRowValue != "" && data[m.matrix.DrilldownRowValue] != nil {
			drilldown = fmt.Sprint(data[m.matrix.DrilldownRowValue])
		}
		if drilldown == "" {
			drilldown = ftables.KeyString(rec)
		}
		rows = append(rows, matrixRow{Key: ftables.KeyString(rec), Fields: fields, Drilldown: drilldown, Record: pickFields(rec, actionFields)})
	}
	columns, values, err := pages.RunMatrixCalculate(m.pageID, card, rec)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	for i := range rows {
		rows[i].Values = values[rows[i].Key]
		if rows[i].Values == nil {
			rows[i].Values = make([]string, len(columns))
		}
	}
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"columns": columns, "rows": rows, "date": period.Start.String(),
		"period": matrixColumn{Start: period.Start.String(), End: period.End.String(), Name: period.Name},
	}))
}

// MatrixDrilldown handles POST /api/pages/:id/matrix/drilldown: what a cell of a calculated
// matrix with cell_drilldown opens — the row Key in the period of Date (as the matrix returned
// it), column Column — from the page's OnMatrixCellDrilldown trigger: {"page_id", "filters"}
// (page_id 0: nothing to show)
func (h *PageTriggersHandler) MatrixDrilldown(c *fiber.Ctx) error {
	m, err := h.openMatrix(c)
	if m == nil {
		return err
	}
	none := map[string]interface{}{"page_id": 0, "filters": []pages.MatrixFilter{}}
	if !m.matrix.Calculated || !m.matrix.CellDrilldown || !pages.HasMatrixCellDrilldown(m.pageID) {
		return c.JSON(apitypes.NewSuccessResponse(none))
	}
	viewBy := periods.PeriodType(m.req.ViewBy)
	if viewBy < periods.Day || viewBy > periods.AccountingPeriod {
		viewBy = periods.Month
	}
	date, _ := types.NewDateFromString(m.req.Date)
	if date.IsZero() {
		date = system.WorkDate()
	}
	period, found := periods.FindDate(m.src, "", date, viewBy)
	if !found {
		return c.JSON(apitypes.NewSuccessResponse(none))
	}
	rec, err := m.rowRecord(m.src)
	if err == nil && m.matrix.DateFilter != "" {
		err = rec.SetFlowFilter(m.matrix.DateFilter, m.calculatedDateFilter(period))
	}
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	card, err := m.cardRecord(m.src, m.calculatedDateFilter(period))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	// the row of the key among the matrix's rows (its filters kept); read into memory, so no
	// cursor stays open while the trigger reads (one connection on SQLite)
	buffered, ok := rec.(interface{ FindSetBuffered() bool })
	if !ok {
		return c.JSON(apitypes.NewSuccessResponse(none))
	}
	rowFound := false
	for more := buffered.FindSetBuffered(); more; more = rec.Next() {
		if ftables.KeyString(rec) == m.req.Key {
			rowFound = true
			break
		}
	}
	if !rowFound {
		return c.JSON(apitypes.NewSuccessResponse(none))
	}
	drilldown, err := pages.RunMatrixCellDrilldown(m.pageID, card, rec, m.req.Column)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse(errorMessage(err, m.language)))
	}
	if drilldown == nil || drilldown.PageID == 0 {
		return c.JSON(apitypes.NewSuccessResponse(none))
	}
	if drilldown.Filters == nil {
		drilldown.Filters = []pages.MatrixFilter{}
	}
	return c.JSON(apitypes.NewSuccessResponse(drilldown))
}

// rowActions: the actions that work on the selected matrix row — a card section's matrix
// actions, a matrix page's own actions
func (m *matrixContext) rowActions() []pages.Action {
	if m.req.Section == "" {
		return m.page.Page.Actions
	}
	return m.matrix.Actions
}

// rowActionFields: the fields of a row its actions need — none without actions; else the primary
// key (a function reads the record by it) and what their run_page filters and parameters take
func (m *matrixContext) rowActionFields(rec ftables.Table) []string {
	actions := m.rowActions()
	if len(actions) == 0 {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, f := range rec.GetFields() {
		if f.PrimaryKey {
			add(f.Name)
		}
	}
	var walk func(actions []pages.Action)
	walk = func(actions []pages.Action) {
		for _, a := range actions {
			add(a.RunPageFilterValue)
			add(a.RunPageField)
			for _, f := range a.RunPageFilters {
				add(f.Value)
				add(f.From)
				add(f.To)
			}
			for _, field := range a.RunPageParams {
				add(field)
			}
			walk(a.Items)
		}
	}
	walk(actions)
	return names
}

// pickFields: these fields of the record as the table API sends them (nil without fields)
func pickFields(rec ftables.Table, names []string) map[string]interface{} {
	if len(names) == 0 {
		return nil
	}
	public := ftables.PublicMap(rec)
	out := make(map[string]interface{}, len(names))
	for _, name := range names {
		value, ok := public[name]
		if ok {
			out[name] = value
		}
	}
	return out
}
