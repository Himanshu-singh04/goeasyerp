package handlers

import (
	"database/sql"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"

	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	tables "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Code Coverage (Administration → Code Coverage, its own window): which business logic lines
// run while the user works. Only on a coverage build (the development build of the app
// builder, APP_BUILD_COVERAGE) on a database that does not look like production; SUPER only.
//
//	GET  /api/code-coverage/status  whether it can record, the recording in progress, the last one
//	POST /api/code-coverage/start   deletes the last recording, clears the counters, holds other users
//	POST /api/code-coverage/stop    reads the counters into Code Coverage Object / Line
//
// The results are the tables 2000000166/2000000167 (pages 929/930).

// CodeCoverageHandler serves Code Coverage
type CodeCoverageHandler struct {
	db     *sql.DB
	dbType database.DBType
	// development: the database does not look like production (blapps.DevelopmentAllowed);
	// replaced in tests
	development func() (bool, string)
}

// NewCodeCoverageHandler makes the handler
func NewCodeCoverageHandler(db *sql.DB, dbType database.DBType) *CodeCoverageHandler {
	h := &CodeCoverageHandler{db: db, dbType: dbType}
	h.development = func() (bool, string) { return blapps.DevelopmentAllowed(db, dbType) }
	return h
}

// Register adds the routes to the /api group
func (h *CodeCoverageHandler) Register(api fiber.Router) {
	group := api.Group("/code-coverage", h.super)
	group.Get("/status", h.Status)
	group.Post("/start", h.Start)
	group.Post("/stop", h.Stop)
}

func (h *CodeCoverageHandler) fail(c *fiber.Ctx, status int, key string, params ...string) error {
	language := getLanguageOrDefault(getSession(c))
	message := i18n.GetInstance().MessageWithParams(key, language, params...)
	return c.Status(status).JSON(apitypes.NewErrorResponse(message))
}

// super: a logged-in user who is SUPER in all companies (a recording holds every company's users)
func (h *CodeCoverageHandler) super(c *fiber.Ctx) error {
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		language := getLanguageOrDefault(sess)
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message(language)))
	}
	if !sess.IsSuper || !tables.SuperInAllCompanies(ftables.DBSource(h.db, "", h.dbType)) {
		return h.fail(c, fiber.StatusForbidden, "ERR_CODE_COVERAGE_SUPER_ONLY")
	}
	return c.Next()
}

// unavailable: why this server cannot record ("" when it can)
func (h *CodeCoverageHandler) unavailable(language string) string {
	ts := i18n.GetInstance()
	if !codecoverage.Available() {
		return ts.Message("CODE_COVERAGE_NOT_A_COVERAGE_BUILD", language)
	}
	ok, reason := h.development()
	if !ok {
		return ts.MessageWithParams("CODE_COVERAGE_NOT_DEVELOPMENT", language, reason)
	}
	return ""
}

func dateTimeOrNil(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// Status tells the window whether this server can record, the recording in progress and the
// last one (GET /api/code-coverage/status)
func (h *CodeCoverageHandler) Status(c *fiber.Ctx) error {
	sess := getSession(c)
	language := getLanguageOrDefault(sess)
	why := h.unavailable(language)
	current := codecoverage.Current()
	data := fiber.Map{
		"available":  why == "",
		"reason":     why,
		"recording":  current.Recording,
		"recorder":   current.User,
		"mine":       current.Recording && current.User == sess.GetUserID(),
		"started_at": dateTimeOrNil(current.StartedAt),
		"refused":    current.Refused,
	}
	last := gtables.GetCodeCoverageRecording(ftables.DBSource(h.db, "", h.dbType))
	if !last.Stopped_at.IsZero() {
		data["last"] = fiber.Map{
			"recorded_by": last.Recorded_by.String(),
			"started_at":  dateTimeOrNil(last.Started_at.Time),
			"stopped_at":  dateTimeOrNil(last.Stopped_at.Time),
			"refused":     last.Refused_requests,
			"objects":     last.No_of_objects,
			"lines":       last.No_of_lines,
		}
	}
	return c.JSON(fiber.Map{"success": true, "data": data})
}

// Start begins a recording of the user (POST /api/code-coverage/start): the last recording is
// deleted, the counters cleared; until Stop other users' requests are refused and the Job Queue
// waits
func (h *CodeCoverageHandler) Start(c *fiber.Ctx) error {
	sess := getSession(c)
	language := getLanguageOrDefault(sess)
	why := h.unavailable(language)
	if why != "" {
		return c.Status(fiber.StatusConflict).JSON(apitypes.NewErrorResponse(why))
	}
	current := codecoverage.Current()
	if current.Recording && current.User != sess.GetUserID() {
		return h.fail(c, fiber.StatusConflict, "ERR_CODE_COVERAGE_BUSY", current.User)
	}
	// the tables first: deleting them is business logic too, and Start clears its counts
	err := tables.StartCodeCoverage(h.db, h.dbType, sess.GetUserID(), time.Now())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	err = codecoverage.Start(sess.GetUserID())
	var busy *codecoverage.BusyError
	if errors.As(err, &busy) {
		return h.fail(c, fiber.StatusConflict, "ERR_CODE_COVERAGE_BUSY", busy.User)
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse(err.Error()))
	}
	return h.Status(c)
}

// Stop ends the recording and stores it (POST /api/code-coverage/stop). The recorder stops it;
// another SUPER may too (a recording left running would hold every other user).
func (h *CodeCoverageHandler) Stop(c *fiber.Ctx) error {
	sess := getSession(c)
	language := getLanguageOrDefault(sess)
	result, err := codecoverage.Stop()
	if errors.Is(err, codecoverage.ErrNotRecording) {
		return h.fail(c, fiber.StatusConflict, "ERR_CODE_COVERAGE_NOT_RECORDING")
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse(err.Error()))
	}
	other := i18n.GetInstance().Message("CODE_COVERAGE_OTHER_LOGIC", language)
	err = tables.WriteCodeCoverage(h.db, h.dbType, result, other)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(apitypes.NewErrorResponse(errorMessage(err, language)))
	}
	return h.Status(c)
}
