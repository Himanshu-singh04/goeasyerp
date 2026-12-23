package handlers

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"

	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/blobfile"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/format"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/xlsx"
)

// maxExportRows is the most records a list export writes; a larger list is refused (filter it
// first). exportBatch is how many records are read (and their FlowFields calculated) at a time.
var (
	maxExportRows = 100000
	// maxExportBytes: the largest export file (written to the temporary folder, in memory in
	// production); far above 100,000 rows of a list's columns
	maxExportBytes = 256 << 20
	exportBatch    = 1000
)

// exportColumn is a column of the export as the list shows it: the field, its caption as shown
// (the page's caption, a dimension's name) and its width in pixels
type exportColumn struct {
	Field   string `json:"field"`
	Caption string `json:"caption"`
	Width   int    `json:"width"`
}

// exportField is a column with what the server knows of it
type exportField struct {
	exportColumn
	typ     ftables.FieldType
	places  string            // decimal places "min:max"
	options map[string]string // an option field's captions by index
}

// ExportRecords writes the records a list shows as an Excel workbook or a CSV file: body
// {"format": "xlsx"|"csv", "columns": [{field, caption, width}], "file_name", "keys": [...] |
// "all": true} with the list's query parameters (filters, fixed_filters, flow_filters, search,
// sort, page_id, page_params) as /list takes them. The values as the list shows them: option
// captions, Yes/No, FlowFields, the page's calculated fields; sensitive and masked fields are left
// out. At most maxExportRows records; every export is a security event (Data Exported).
// POST /api/tables/:table/export
func (h *TablesHandler) ExportRecords(c *fiber.Ctx) error {
	tableName := c.Params("table")
	sess := getSession(c)
	if sess == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	company := sess.GetCompany()
	language := sess.GetLanguage()
	ts := i18n.GetInstance()
	tableCaption := ts.TableCaption(tableName, language)

	var req struct {
		Format   string         `json:"format"`
		Columns  []exportColumn `json:"columns"`
		FileName string         `json:"file_name"`
		Keys     []string       `json:"keys"`
		All      bool           `json:"all"`
	}
	if err := c.BodyParser(&req); err != nil || (req.Format != "xlsx" && req.Format != "csv") {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message(language)))
	}
	table, err := h.getTable(tableName, company)
	if err != nil {
		return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.TableNotFound(tableName).Message(language)))
	}
	pageID := c.QueryInt("page_id", 0)
	fields, appErr := exportFields(tableName, table, pageID, req.Columns, language)
	if appErr != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(appErr.Message(language)))
	}

	// The records: the selected keys, or every record of the list's query
	var keys []string
	total := len(req.Keys)
	if req.All {
		if err := h.fillTemporaryPage(c, table, tableName, sess); err != nil {
			return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
		}
		if err := h.fillPreview(c, table, tableName, sess); err != nil {
			return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
		}
		if err := applyListQuery(c, table, language); err != nil {
			return c.Status(400).JSON(apitypes.NewErrorResponse(err.Error()))
		}
		if table.IsSetupTable() {
			h.ensureSetupRecord(tableName, company)
		}
		total = table.Count()
	} else {
		keys = uniqueKeys(req.Keys)
	}
	if err := applyFlowFilters(c, table); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(err.Error()))
	}
	if total > maxExportRows {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.ExportTooMany(total, maxExportRows).Message(language)))
	}

	var pageParams map[string]string
	if raw := c.Query("page_params", ""); raw != "" {
		_ = json.Unmarshal([]byte(raw), &pageParams)
	}
	fcodeunits.SetCurrentPageParams(pageParams)
	var flowFields []string
	for _, f := range fields {
		for _, ff := range table.GetFlowFields() {
			if ff == f.Field {
				flowFields = append(flowFields, ff)
			}
		}
	}
	// a batch of records: their FlowFields and the page's calculated fields
	complete := func(records []map[string]interface{}) error {
		if len(flowFields) > 0 {
			table.CalcFieldsForRecords(records, flowFields...)
		}
		if pageID > 0 {
			return calculatedValues(pageID, tableName, records, func() ftables.Table {
				rec, _ := h.getTable(tableName, company)
				return rec
			})
		}
		return nil
	}

	// The file is written to a temporary file (unlinked at once) and sent from there: the records
	// are read and written in batches, and the response is not cut off by a late error
	file, err := os.CreateTemp("", "export-*")
	if err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	_ = os.Remove(file.Name())
	out := newExportWriter(req.Format, &limitedWriter{w: file, left: int64(maxExportBytes)}, sheetTitle(req.FileName, tableCaption), fields, language)
	if err := out.heading(); err != nil {
		file.Close()
		return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	rows := 0
	writeBatch := func(records []map[string]interface{}) error {
		if err := complete(records); err != nil {
			return err
		}
		for _, r := range records {
			if err := out.row(r); err != nil {
				return err
			}
			rows++
		}
		return nil
	}
	if req.All {
		for offset := 0; offset < total; offset += exportBatch {
			table.SetPage(exportBatch, offset)
			batch := make([]map[string]interface{}, 0, exportBatch)
			for found := table.FindSet(); found; found = table.Next() {
				batch = append(batch, ftables.PublicMap(table))
			}
			if len(batch) == 0 {
				break
			}
			err = writeBatch(batch)
			if err != nil {
				break
			}
		}
	} else {
		batch := make([]map[string]interface{}, 0, exportBatch)
		for _, id := range keys {
			record, _ := h.getTable(tableName, company)
			_ = applyFlowFilters(c, record)
			if !record.Get(parseRecordKey(id, record)) || !rowAllowed(record, tableName, sess) {
				file.Close()
				return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.RecordNotFound(tableCaption, id).Message(language)))
			}
			batch = append(batch, ftables.PublicMap(record))
			if len(batch) == exportBatch {
				if err = writeBatch(batch); err != nil {
					break
				}
				batch = batch[:0]
			}
		}
		if err == nil && len(batch) > 0 {
			err = writeBatch(batch)
		}
	}
	if err == nil {
		err = out.close()
	}
	if errors.Is(err, errExportTooLarge) {
		file.Close()
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.ExportTooLarge(maxExportBytes >> 20).Message(language)))
	}
	if err != nil {
		file.Close()
		return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}

	securitylog.Record(securitylog.Event{
		Kind: securitylog.DataExported, UserID: sess.GetUserID(), Address: c.IP(), Company: company,
		Details: exportDetails(c, tableName, pageID, req.Format, rows, req.All, keys),
	})

	size, err := file.Seek(0, io.SeekCurrent)
	if err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		file.Close()
		return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	name := exportFileName(req.FileName, tableCaption, req.Format)
	for k, v := range blobfile.DownloadHeaders(name, "application/octet-stream") {
		c.Set(k, v)
	}
	c.Set(fiber.HeaderContentType, exportContentType(req.Format))
	c.Set("X-Export-Rows", strconv.Itoa(rows))
	return c.SendStream(file, int(size)) // the file is closed when it has been sent
}

// errExportTooLarge: the export file reached maxExportBytes
var errExportTooLarge = errors.New("export too large")

// limitedWriter writes until left bytes are written, then refuses with errExportTooLarge
type limitedWriter struct {
	w    io.Writer
	left int64
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		return 0, errExportTooLarge
	}
	n, err := l.w.Write(p)
	l.left -= int64(n)
	return n, err
}

// exportFields checks the columns: a field of the table that the API may send, or a calculated
// field of the page; sensitive, masked and picture fields are left out
func exportFields(tableName string, table ftables.Table, pageID int, columns []exportColumn, language string) ([]exportField, *apperrors.AppError) {
	info := map[string]ftables.FieldInfo{}
	for _, f := range table.GetFields() {
		info[f.Name] = f
	}
	pageFields := map[string]pages.Field{}
	if pageID > 0 {
		page, err := pages.GetRegistry().GetPage(pageID)
		if err == nil && page.Page.Layout.Repeater != nil && strings.EqualFold(strings.ReplaceAll(page.Page.SourceTable, " ", "_"), strings.ReplaceAll(tableName, " ", "_")) {
			for _, f := range page.Page.Layout.Repeater.Fields {
				pageFields[f.Source] = f
			}
		}
	}
	options := optionCaptions(tableName, table, language)
	var fields []exportField
	seen := map[string]bool{}
	for _, col := range columns {
		if seen[col.Field] {
			continue // a column once
		}
		seen[col.Field] = true
		pf, onPage := pageFields[col.Field]
		f, inTable := info[col.Field]
		var ef exportField
		switch {
		case inTable:
			if f.Sensitive || f.Masked || f.Type == ftables.FieldTypeBlob || pf.Masked {
				continue
			}
			ef = exportField{exportColumn: col, typ: f.Type, places: f.DecimalPlaces, options: options[col.Field]}
		case onPage && pf.Calculated:
			ef = exportField{exportColumn: col, typ: calculatedType(pf.Type)}
		default:
			return nil, apperrors.UnknownField(col.Field, i18n.GetInstance().TableCaption(tableName, language))
		}
		if onPage && pf.DecimalPlaces != "" {
			ef.places = pf.DecimalPlaces
		}
		if utf8.RuneCountInString(ef.Caption) > 250 {
			ef.Caption = string([]rune(ef.Caption)[:250])
		}
		if strings.TrimSpace(ef.Caption) == "" {
			ef.Caption = col.Field
		}
		fields = append(fields, ef)
	}
	if len(fields) == 0 {
		return nil, apperrors.InvalidFields()
	}
	return fields, nil
}

// calculatedType is the field type of a calculated page field's type (types.Date, types.Decimal …)
func calculatedType(t string) ftables.FieldType {
	switch strings.ToLower(strings.TrimPrefix(t, "types.")) {
	case "date":
		return ftables.FieldTypeDate
	case "datetime":
		return ftables.FieldTypeDateTime
	case "decimal":
		return ftables.FieldTypeDecimal
	case "int", "integer":
		return ftables.FieldTypeInteger
	case "bool", "boolean":
		return ftables.FieldTypeBoolean
	case "code":
		return ftables.FieldTypeCode
	}
	return ftables.FieldTypeText
}

// exportValue is a value as one of: a text, a number (a decimal string with a point), a date or
// a date-time
type exportValue struct {
	kind  xlsx.Kind
	text  string
	time  time.Time
	close bool // a closing date
}

// valueOf is a record's value of the field, as the list shows it
func valueOf(f exportField, record map[string]interface{}, language string) exportValue {
	v, ok := record[f.Field]
	if !ok || v == nil {
		return exportValue{kind: xlsx.Empty}
	}
	if f.options != nil {
		index := fmt.Sprint(v)
		caption, ok := f.options[index]
		if !ok {
			caption = index
		}
		return exportValue{kind: xlsx.Text, text: caption}
	}
	switch f.typ {
	case ftables.FieldTypeBoolean:
		yes := false
		switch b := v.(type) {
		case bool:
			yes = b
		default:
			yes, _ = strconv.ParseBool(fmt.Sprint(v))
		}
		key := "BTN_NO"
		if yes {
			key = "BTN_YES"
		}
		return exportValue{kind: xlsx.Text, text: i18n.GetInstance().Message(key, language)}
	case ftables.FieldTypeDecimal, ftables.FieldTypeInteger:
		var d types.Decimal
		switch n := v.(type) {
		case types.Decimal:
			d = n
		case int:
			return exportValue{kind: xlsx.Number, text: strconv.Itoa(n)}
		case int64:
			return exportValue{kind: xlsx.Number, text: strconv.FormatInt(n, 10)}
		case float64:
			return exportValue{kind: xlsx.Number, text: strconv.FormatFloat(n, 'f', -1, 64)}
		default:
			text := strings.TrimSpace(fmt.Sprint(v))
			if text == "" {
				return exportValue{kind: xlsx.Empty}
			}
			parsed, err := types.NewDecimalFromString(text)
			if err != nil {
				return exportValue{kind: xlsx.Text, text: text}
			}
			d = parsed
		}
		return exportValue{kind: xlsx.Number, text: d.Round(maxPlaces(f.places)).String()}
	case ftables.FieldTypeDate:
		var d types.Date
		switch t := v.(type) {
		case types.Date:
			d = t
		default:
			parsed, err := types.NewDateFromString(fmt.Sprint(v))
			if err != nil {
				return exportValue{kind: xlsx.Text, text: fmt.Sprint(v)}
			}
			d = parsed
		}
		if d.IsZero() {
			return exportValue{kind: xlsx.Empty}
		}
		return exportValue{kind: xlsx.Date, time: d.Time, close: d.IsClosing()}
	case ftables.FieldTypeDateTime:
		var t time.Time
		switch dt := v.(type) {
		case types.DateTime:
			t = dt.Time
		case time.Time:
			t = dt
		default:
			parsed, err := types.NewDateTimeFromString(fmt.Sprint(v))
			if err != nil {
				return exportValue{kind: xlsx.Text, text: fmt.Sprint(v)}
			}
			t = parsed.Time
		}
		if t.IsZero() {
			return exportValue{kind: xlsx.Empty}
		}
		return exportValue{kind: xlsx.DateTime, time: t}
	}
	return exportValue{kind: xlsx.Text, text: fmt.Sprint(v)}
}

// maxPlaces is the most decimal places of "min:max" (blank: 5)
func maxPlaces(places string) int32 {
	_, maxText, ok := strings.Cut(places, ":")
	if !ok {
		return 5
	}
	n, err := strconv.Atoi(maxText)
	if err != nil {
		return 5
	}
	return int32(n)
}

// exportWriter writes the heading and the rows in one format
type exportWriter struct {
	heading func() error
	row     func(record map[string]interface{}) error
	close   func() error
}

func newExportWriter(format string, out io.Writer, title string, fields []exportField, language string) exportWriter {
	if format == "xlsx" {
		return xlsxExportWriter(out, title, fields, language)
	}
	return csvExportWriter(out, fields, language)
}

func xlsxExportWriter(out io.Writer, title string, fields []exportField, language string) exportWriter {
	var w *xlsx.Writer
	columns := make([]xlsx.Column, len(fields))
	for i, f := range fields {
		width := float64(f.Width) / 7
		if width < 6 {
			width = 6
		}
		columns[i] = xlsx.Column{Width: width}
	}
	dateLayout := format.DateLayout(language)
	return exportWriter{
		heading: func() error {
			var err error
			w, err = xlsx.NewWriter(out, title, columns, xlsx.DateFormat(dateLayout))
			if err != nil {
				return err
			}
			captions := make([]string, len(fields))
			for i, f := range fields {
				captions[i] = f.Caption
			}
			return w.Heading(captions)
		},
		row: func(record map[string]interface{}) error {
			cells := make([]xlsx.Cell, len(fields))
			for i, f := range fields {
				v := valueOf(f, record, language)
				switch {
				case v.close:
					// a closing date is a text (C + the date): Excel has no closing dates
					cells[i] = xlsx.Cell{Kind: xlsx.Text, Text: "C" + v.time.Format(dateLayout)}
				case v.kind == xlsx.Number:
					cells[i] = xlsx.Cell{Kind: xlsx.Number, Text: v.text, Format: xlsx.NumberFormat(numberPlaces(f))}
				default:
					cells[i] = xlsx.Cell{Kind: v.kind, Text: v.text, Time: v.time}
				}
			}
			return w.Row(cells)
		},
		close: func() error { return w.Close() },
	}
}

// numberPlaces are the decimal places of a number column: whole numbers have none
func numberPlaces(f exportField) string {
	if f.typ == ftables.FieldTypeInteger {
		return "0:0"
	}
	return f.places
}

// csvExportWriter writes CSV for a spreadsheet in the user's language: UTF-8 with a byte order
// mark, ";" between the values where the decimal separator is a comma (else ","), numbers with
// the user's decimal separator and no grouping, dates in the user's format, CRLF line ends; a
// text that a spreadsheet would take for a formula gets a leading '
func csvExportWriter(out io.Writer, fields []exportField, language string) exportWriter {
	b := bufio.NewWriterSize(out, 64*1024)
	decimalSep := format.DecimalSeparator(language)
	sep := ","
	if decimalSep == "," {
		sep = ";"
	}
	dateLayout := format.DateLayout(language)
	line := func(values []string) error {
		for i, v := range values {
			if i > 0 {
				_, _ = b.WriteString(sep)
			}
			_, _ = b.WriteString(csvField(v, sep))
		}
		_, err := b.WriteString("\r\n")
		return err
	}
	return exportWriter{
		heading: func() error {
			_, _ = b.WriteString("\ufeff")
			captions := make([]string, len(fields))
			for i, f := range fields {
				captions[i] = csvText(f.Caption)
			}
			return line(captions)
		},
		row: func(record map[string]interface{}) error {
			values := make([]string, len(fields))
			for i, f := range fields {
				v := valueOf(f, record, language)
				switch v.kind {
				case xlsx.Number:
					values[i] = strings.Replace(v.text, ".", decimalSep, 1)
				case xlsx.Date:
					values[i] = v.time.Format(dateLayout)
					if v.close {
						values[i] = "C" + values[i]
					}
				case xlsx.DateTime:
					values[i] = v.time.Format(dateLayout + " 15:04")
				case xlsx.Text:
					values[i] = csvText(v.text)
				}
			}
			return line(values)
		},
		close: func() error { return b.Flush() },
	}
}

// csvText guards a text a spreadsheet would run as a formula (= + - @, or a tab or carriage
// return first) with a leading '
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// csvField quotes a value holding the separator, a quote or a line break
func csvField(v, sep string) string {
	if strings.Contains(v, sep) || strings.ContainsAny(v, "\"\r\n") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

// exportFileName is "<name> <date>.<format>": the page's caption sent by the list (else the
// table's), without characters file systems refuse
func exportFileName(name, tableCaption, format string) string {
	base := sheetTitle(name, tableCaption)
	base = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, base)
	return fmt.Sprintf("%s %s.%s", base, time.Now().Format("2006-01-02"), format)
}

func sheetTitle(name, tableCaption string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = tableCaption
	}
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(name)[:100])
	}
	return name
}

func exportContentType(format string) string {
	if format == "xlsx" {
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "text/csv; charset=utf-8"
}

// exportDetails describes an export for the security log (Details holds 250 characters): what
// is always there first — table, page, format, rows and the mode —, then what was exported: the
// first keys of a selection, or the query parameters the list applied, each quoted and cut to
// its own length (a cut part ends in "…"), so no part can push another out or pose as one
func exportDetails(c *fiber.Ctx, tableName string, pageID int, format string, rows int, all bool, keys []string) string {
	mode := "keys"
	if all {
		mode = "query"
	}
	details := fmt.Sprintf("table=%s page=%d format=%s rows=%d mode=%s", tableName, pageID, format, rows, mode)
	if !all {
		shown := keys[:min(len(keys), 5)]
		quoted := make([]string, len(shown))
		for i, key := range shown {
			quoted[i] = strconv.Quote(cutText(key, 30))
		}
		details += " keys=" + strings.Join(quoted, ",")
		if len(keys) > len(shown) {
			details += fmt.Sprintf("+%d", len(keys)-len(shown))
		}
		return details
	}
	for _, p := range []string{"filters", "fixed_filters", "flow_filters", "search"} {
		v := c.Query(p, "")
		if v != "" {
			details += " " + p + "=" + strconv.Quote(cutText(v, 40))
		}
	}
	return details
}

// cutText cuts a text to n characters, marking a cut with "…"
func cutText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
