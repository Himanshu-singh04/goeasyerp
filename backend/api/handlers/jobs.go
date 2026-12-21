package handlers

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
)

// JobsHandler handles job-related API requests (codeunits with progress)
type JobsHandler struct {
	db     *sql.DB
	dbType database.DBType
}

// NewJobsHandler creates a new jobs handler
func NewJobsHandler(db *sql.DB) *JobsHandler {
	return NewJobsHandlerWithDBType(db, database.DBTypeSQLite)
}

// NewJobsHandlerWithDBType creates a new jobs handler with explicit database type
func NewJobsHandlerWithDBType(db *sql.DB, dbType database.DBType) *JobsHandler {
	return &JobsHandler{db: db, dbType: dbType}
}

// StartJob starts a codeunit as a background job with progress tracking
// POST /api/jobs/start
func (h *JobsHandler) StartJob(c *fiber.Ctx) error {
	sess := getSession(c)

	if sess == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}

	// Capture session context for use in codeunit
	company := sess.GetCompany()
	language := sess.GetLanguage()
	userID := sess.GetUserID()
	userName := sess.GetUserName()

	// Parse request body
	var req struct {
		CodeunitID int `json:"codeunit_id"`
		ReportID   int `json:"report_id"` // a processing-only report instead of a codeunit
		// Function: a registered page function (run_object "table:Job_Queue_Entry.ShowLineNo")
		// called with the page's current record, read again from the database by its key
		Function string                 `json:"function"`
		Record   map[string]interface{} `json:"record"`
		// The records selected on the list (rec.SetSelectionFilter in the codeunit)
		Selection *listSelection `json:"selection"`
		// The list's filters: the record carries them (fixed filters in filter group 2, the
		// user's in group 0), so the codeunit works on what the list shows (a journal's batch)
		FixedFilters []fixedFilterParam `json:"fixed_filters"`
		Filters      []filterParam      `json:"filters"`
		// The page's parameters (a page opened from code with parameters): its functions read
		// them with system.PageParam
		PageParams map[string]string `json:"page_params"`
		// PageID: the page the function runs from — a page on a temporary source table
		// (Reservation 498) fills its rows again, the function's record is one of them
		PageID int `json:"page_id"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(apperrors.InvalidRequestBody().Message(language)))
	}

	if req.CodeunitID == 0 && req.ReportID == 0 && req.Function == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Routine ID is required"))
	}

	// Get codeunit factory from registry (a report runs like a codeunit with a dialog)
	factory, ok := codeunits.Get(req.CodeunitID)
	if req.ReportID != 0 {
		factory, ok = reports.CodeunitFactory(req.ReportID)
	}
	if req.Function != "" {
		fn, args, err := functions.Resolve(req.Function)
		if err != nil {
			return c.Status(400).JSON(apitypes.NewErrorResponse(err.Error()))
		}
		ok = true
		factory = func(database.Executor, string, database.DBType) fcodeunits.Codeunit { return fn.Codeunit(args) }
	}
	if !ok {
		return c.Status(404).JSON(apitypes.NewErrorResponse("Routine not found"))
	}
	// Permission to run it: Execute on the codeunit or report, Modify on a function's table
	if denied := runPermissionError(sess, req.CodeunitID, req.ReportID, req.Function, language); denied != nil {
		return c.Status(fiber.StatusForbidden).JSON(apitypes.NewErrorResponse(denied.Message(language)))
	}

	// Create codeunit instance
	codeunit := factory(h.db, company, h.dbType)

	// The source table's record from the request (typed); an object without a source table
	// (a report without data items) runs without a record
	tableName := codeunit.SourceTable()
	var table ftables.Table
	if tableName != "" {
		tableFactory, ok := gtables.GetTableFactory(tableName)
		if !ok {
			return c.Status(500).JSON(apitypes.NewErrorResponse("Source table not found: " + tableName))
		}

		newTable := func() ftables.Table {
			t := tableFactory()
			t.InitWithDBType(h.db, company, h.dbType)
			return t
		}
		// The object works on the stored record, never on what the browser sent: the request
		// only names the record by its key (a Job Queue entry's Parameter, a journal line's
		// amounts are read from the database). A page on a temporary source table fills its
		// rows first, so the key finds the row there.
		table = newTable()
		err := fillTemporaryFunctionPage(h.db, company, h.dbType, req.PageID, tableName, req.PageParams, table)
		if err != nil {
			return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
		}
		sent := tableFactory()
		sent.FromMap(req.Record)
		key, id := fullPrimaryKey(sent)
		if req.Function != "" {
			// a function needs its record — an AssistEdit function works on the record as the
			// page has it (also a new one), with the stored values as its old values
			fn, _ := functions.Lookup(req.Function)
			table.FromMap(req.Record) // the row the function runs on (the fill moved the record)
			switch {
			case fn != nil && fn.AssistEdit:
				stored := newTable()
				if stored.Get(key) {
					stored.UpdateFromMap(req.Record)
					table = stored
				}
			case !table.Get(key):
				return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.RecordNotFound(tableName, id).Message(language)))
			}
		} else if !table.Get(key) {
			// a codeunit or report on a record that is not stored (a list without rows, a key
			// from the list's filters): a blank record with only the key fields
			table = newTable()
			table.FromMap(primaryKeyValues(table, req.Record))
		}
		// The list's selection and filters are on the page's source table: an object that works
		// on another table (Calc. and Post Tax Settlement on the Tax Statement) starts without them
		if pageSourceTableIs(req.PageID, tableName) {
			if err := applySelection(c, table, req.Selection, newTable, language); err != nil {
				return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
			}
			if err := applyFixedFilters(table, req.FixedFilters, language); err != nil {
				return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
			}
			if err := applyFieldFilters(table, req.Filters, tableName, language); err != nil {
				return c.Status(400).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
			}
		}
	}

	// Every run has a dialog, so whatever the code does — a question, StrMenu, a request page,
	// a page it opens with RunModal — reaches the user (also from a function or codeunit that
	// does not show progress). A run that does not use progress may still answer in the request
	// itself: it ends within syncWait without sending the browser anything. Otherwise (it asks
	// something, opens a page, shows progress or a note, or takes longer) the browser follows
	// the job by its ID, as for a run with progress.
	// At most maxJobsPerUser runs of one user at once, maxRunningJobs on the server — more
	// wait for a free slot (S33, jobs_limit.go)
	if !runningJobs.admit(userID) {
		return c.Status(fiber.StatusTooManyRequests).JSON(apitypes.NewErrorResponse(apperrors.TooManyJobs(maxJobsPerUser).Message(language)))
	}
	dialog := fcodeunits.OpenDialog("Processing...")
	dialog.SetOwner(userID, company) // only this user, in this company, follows it
	jobID := dialog.JobID()
	done := make(chan jobOutcome, 1)
	go func() {
		runningJobs.start()
		defer runningJobs.done(userID)
		defer func() {
			if r := recover(); r != nil {
				done <- jobOutcome{err: fmt.Errorf("panic: %v", r)}
			}
		}()
		fcodeunits.SetCurrentContext(userID, userName, company, language)
		fcodeunits.SetCurrentAccess(sess)
		fcodeunits.SetCurrentPageParams(req.PageParams)
		defer fcodeunits.ClearCurrentContext()
		fcodeunits.SetCurrentDialog(dialog)
		defer fcodeunits.ClearCurrentDialog()

		result, err := codeunit.Run(table)
		done <- jobOutcome{result: result, err: err}
	}()

	if !codeunit.UsesProgress() {
		select {
		case outcome := <-done:
			if !hasActivity(dialog) {
				dialog.Discard()
				return syncJobResponse(c, outcome, language)
			}
			finishJob(dialog, outcome)
			return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{"job_id": jobID}))
		case <-dialog.Activity():
		case <-time.After(syncWait):
		}
	}
	go func() {
		finishJob(dialog, <-done)
	}()
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"job_id": jobID,
	}))
}

// primaryKeyValues: the primary key fields of a record the browser sent (the other fields
// left out)
func primaryKeyValues(table ftables.Table, record map[string]interface{}) map[string]interface{} {
	key := map[string]interface{}{}
	for _, f := range table.GetFields() {
		value, ok := record[f.Name]
		if f.PrimaryKey && ok {
			key[f.Name] = value
		}
	}
	return key
}

// syncWait: how long a run without progress may take to answer in the request itself
const syncWait = 2 * time.Second

// jobOutcome is how a job's run ended
type jobOutcome struct {
	result fcodeunits.Result
	err    error
}

// hasActivity: the run sent the browser an event before it ended
func hasActivity(dialog *fcodeunits.Dialog) bool {
	select {
	case <-dialog.Activity():
		return true
	default:
		return false
	}
}

// syncJobResponse answers a run that ended without showing anything in the request: the
// result, its message box and data, or the error
func syncJobResponse(c *fiber.Ctx, outcome jobOutcome, language string) error {
	if outcome.err != nil {
		return c.Status(500).JSON(apitypes.NewErrorResponse(errorMessage(outcome.err, language)))
	}
	result := outcome.result
	withOpenPage(&result)
	response := map[string]interface{}{
		"success": result.Success,
		"message": result.Message,
	}
	if result.Data != nil {
		response["data"] = result.Data
	}
	if result.Dialog != nil {
		response["dialog"] = result.Dialog
	}
	if result.Refresh {
		response["refresh"] = true
	}
	return c.JSON(apitypes.NewSuccessResponse(response))
}

// finishJob ends a job the browser follows: its result, message box and data, or the error
func finishJob(dialog *fcodeunits.Dialog, outcome jobOutcome) {
	if outcome.err != nil {
		dialog.CloseWithError(outcome.err)
		return
	}
	result := outcome.result
	withOpenPage(&result)
	// The page reloads its data afterwards: sent with the result data
	if result.Refresh {
		if result.Data == nil {
			result.Data = map[string]interface{}{}
		}
		result.Data["refresh"] = true
	}
	switch {
	case !result.Success:
		// Codeunit reported an error — send it as an error event
		errMsg := result.Message
		if result.Dialog != nil {
			errMsg = result.Dialog.Message
		}
		dialog.CloseWithError(fmt.Errorf("%s", errMsg))
	case result.Data != nil:
		// Close with data (e.g., PDF base64), and the closing message box with it
		message := result.Message
		if result.Dialog != nil {
			message = result.Dialog.Message
			result.Data["dialog"] = result.Dialog
		}
		dialog.CloseWithData(result.Data, message)
	case result.Dialog != nil:
		// The codeunit's closing message box (Message): the page shows it
		dialog.CloseWithData(map[string]interface{}{"dialog": result.Dialog}, result.Dialog.Message)
	case result.Message != "":
		// a plain result message (a run without progress shows it as it would in the request)
		dialog.CloseWithData(nil, result.Message)
	default:
		dialog.Close()
	}
}

// ownJob is the running job jobID when the session's user started it in the session's company
// (nil and the status otherwise: 401 without a session, 404 — also for another user's job, so
// a job ID read elsewhere tells nothing)
func ownJob(c *fiber.Ctx, jobID string) (*fcodeunits.Dialog, int) {
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		return nil, fiber.StatusUnauthorized
	}
	dialog, ok := fcodeunits.GetJobRegistry().Get(jobID)
	if !ok || !dialog.OwnedBy(sess.GetUserID(), sess.GetCompany()) {
		return nil, fiber.StatusNotFound
	}
	return dialog, 0
}

// GetJobEvents streams job progress events via SSE
// GET /api/jobs/:id/events
func (h *JobsHandler) GetJobEvents(c *fiber.Ctx) error {
	jobID := c.Params("id")
	if jobID == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Job ID is required"))
	}

	// The job, if the session's user started it in this company
	dialog, status := ownJob(c, jobID)
	if dialog == nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse("Job not found"))
	}

	// Set SSE headers
	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")
	c.Set("Transfer-Encoding", "chunked")

	// Stream events
	// the stream checks again that the session or token it was opened with has not ended (log
	// out, deactivation, revocation) before it sends a result
	stillValid := middleware.StillValid(c)
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		events := dialog.Events()
		ctx := dialog.Context()

		// Send initial connected event
		fmt.Fprintf(w, "event: connected\ndata: {\"job_id\":\"%s\"}\n\n", jobID)
		w.Flush()

		// Keep-alive ticker
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case event, ok := <-events:
				if !ok {
					// Channel closed
					fmt.Fprintf(w, "event: close\ndata: {}\n\n")
					w.Flush()
					return
				}
				if event.Completed && !stillValid() {
					fmt.Fprintf(w, "event: close\ndata: {}\n\n")
					w.Flush()
					return
				}

				// Send progress event - use JSON marshal to include Data field
				eventData := map[string]interface{}{
					"job_id":     event.JobID,
					"field":      event.Field,
					"value":      event.Value,
					"message":    event.Message,
					"completed":  event.Completed,
					"error":      event.Error,
					"timestamp":  event.Timestamp,
					"event_type": event.EventType,
					"confirm_id": event.ConfirmID,
				}
				if event.Data != nil {
					eventData["data"] = event.Data
				}
				if event.ErrorDetails != nil {
					eventData["error_details"] = event.ErrorDetails
				}
				jsonData, _ := json.Marshal(eventData)
				fmt.Fprintf(w, "event: progress\ndata: %s\n\n", string(jsonData))
				w.Flush()

				if event.Completed {
					return
				}

			case <-ticker.C:
				if !stillValid() {
					dialog.Cancel() // nobody may follow it any more
					fmt.Fprintf(w, "event: close\ndata: {}\n\n")
					w.Flush()
					return
				}
				// Send keep-alive
				fmt.Fprintf(w, ": keepalive\n\n")
				w.Flush()

			case <-ctx.Done():
				// Job cancelled or completed
				fmt.Fprintf(w, "event: close\ndata: {}\n\n")
				w.Flush()
				return
			}
		}
	})

	return nil
}

// RespondToConfirm handles confirm dialog responses from the frontend
// POST /api/jobs/:id/confirm
func (h *JobsHandler) RespondToConfirm(c *fiber.Ctx) error {
	jobID := c.Params("id")
	if jobID == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Job ID is required"))
	}

	var req struct {
		ConfirmID string `json:"confirm_id"`
		Response  bool   `json:"response"`
		// Input values: text; numbers and booleans are taken as their text
		Values map[string]interface{} `json:"values,omitempty"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Invalid request body"))
	}

	if req.ConfirmID == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Confirm ID is required"))
	}

	// The job, if the session's user started it in this company
	dialog, status := ownJob(c, jobID)
	if dialog == nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse("Job not found"))
	}

	// Route to input response or confirm response
	if req.Values != nil {
		values := make(map[string]string, len(req.Values))
		for name, v := range req.Values {
			switch x := v.(type) {
			case nil:
				values[name] = ""
			case string:
				values[name] = x
			case float64:
				values[name] = strconv.FormatFloat(x, 'f', -1, 64)
			default:
				values[name] = fmt.Sprint(x)
			}
		}
		if !dialog.RespondToInput(req.ConfirmID, values) {
			return c.Status(400).JSON(apitypes.NewErrorResponse("No pending input request with that ID"))
		}
	} else {
		if !dialog.RespondToConfirm(req.ConfirmID, req.Response) {
			return c.Status(400).JSON(apitypes.NewErrorResponse("No pending confirm with that ID"))
		}
	}

	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"acknowledged": true,
	}))
}

// CancelJob cancels a running job
// POST /api/jobs/:id/cancel
func (h *JobsHandler) CancelJob(c *fiber.Ctx) error {
	jobID := c.Params("id")
	if jobID == "" {
		return c.Status(400).JSON(apitypes.NewErrorResponse("Job ID is required"))
	}

	// The job, if the session's user started it in this company
	dialog, status := ownJob(c, jobID)
	if dialog == nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse("Job not found"))
	}

	// Cancel the job
	dialog.Cancel()

	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"cancelled": true,
	}))
}

// runPermissionError is the reason the session's user may not start an object (nil when it may):
// Execute permission on a codeunit or report (classic object permissions); a page function
// ("table:Customer.AssistEdit") needs Modify on its table, a codeunit function
// ("codeunit:900.PostLine") Execute on the codeunit; one that prints (functions.WithPrint) Read on
// the record's table
func runPermissionError(sess *session.Session, codeunitID, reportID int, function, language string) *apperrors.AppError {
	if !runObjectEnabled(codeunitID, reportID, function) {
		return apperrors.AppDisabled()
	}
	switch {
	case function != "":
		// the function as registered (its kind and object), never the text as sent: the lookup
		// ignores letter case and spaces, so "TABLE:X.F" finds table:X.F — the check must see
		// the same function
		fn, ok := functions.Lookup(function)
		if !ok {
			return apperrors.PermissionDenied("execute", function)
		}
		// a function of the base that prints needs Read on the record's table only: it checks
		// Execute on the reports it prints. An app's is checked as any other function
		if fn.Print && fn.App == "" {
			if !sess.HasPermission(fn.Table, session.PermRead) {
				return apperrors.PermissionDenied(string(session.PermRead), fn.Table)
			}
			return nil
		}
		switch fn.ObjectType {
		case "table":
			if !sess.HasPermission(fn.Object, session.PermModify) {
				return apperrors.PermissionDenied(string(session.PermModify), fn.Object)
			}
		case "codeunit":
			id, err := strconv.Atoi(fn.Object)
			if err != nil || !sess.CanExecute(session.ObjectCodeunit, id) {
				return apperrors.NoPermissionCodeunit(id, codeunits.List()[id])
			}
		default:
			return apperrors.PermissionDenied("execute", function)
		}
	case reportID != 0:
		if !sess.CanExecute(session.ObjectReport, reportID) {
			return apperrors.NoPermissionReport(reportID, reports.Caption(reportID, language))
		}
	default:
		if !sess.CanExecute(session.ObjectCodeunit, codeunitID) {
			return apperrors.NoPermissionCodeunit(codeunitID, codeunits.List()[codeunitID])
		}
	}
	return nil
}

// runObjectEnabled: the codeunit, report or function does not belong to a disabled extension
// app (its number in the app's series; a function as registered by the app, a table or codeunit
// function also by its object)
func runObjectEnabled(codeunitID, reportID int, function string) bool {
	switch {
	case function != "":
		fn, ok := functions.Lookup(function)
		if !ok {
			return true // refused by runPermissionError: not registered
		}
		if !extensions.Enabled(fn.App) {
			return false
		}
		id, err := strconv.Atoi(fn.Object)
		if fn.ObjectType == "codeunit" && err == nil {
			return extensions.ObjectEnabled(fapps.Codeunit, id)
		}
		if fn.ObjectType == "table" {
			return tableEnabled(fn.Object)
		}
		return true
	case reportID != 0:
		return extensions.ObjectEnabled(fapps.Report, reportID)
	default:
		return extensions.ObjectEnabled(fapps.Codeunit, codeunitID)
	}
}

// tableEnabled: the table (by its registry name) does not belong to a disabled extension app
func tableEnabled(tableName string) bool {
	factory, ok := gtables.GetTableFactory(tableName)
	if !ok {
		return true
	}
	return extensions.ObjectEnabled(fapps.Table, factory().GetTableID())
}

// withOpenPage puts the page a result opens afterwards into its data (open_page), and the
// records it marked (mark)
func withOpenPage(result *fcodeunits.Result) {
	if result.OpenPage == nil && len(result.Mark) == 0 {
		return
	}
	if result.Data == nil {
		result.Data = map[string]interface{}{}
	}
	if result.OpenPage != nil {
		result.Data["open_page"] = result.OpenPage
	}
	if len(result.Mark) > 0 {
		result.Data["mark"] = result.Mark
	}
}

// pageSourceTableIs reports whether the page a run starts from (0: not known) has the table as its
// source table — the list's selection and filters apply only then
func pageSourceTableIs(pageID int, tableName string) bool {
	if pageID <= 0 {
		return true
	}
	page, err := pages.GetRegistry().GetPage(pageID)
	if err != nil {
		return true
	}
	return strings.EqualFold(page.Page.SourceTable, tableName)
}
