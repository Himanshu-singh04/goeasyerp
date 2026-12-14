package handlers

import (
	"time"

	"github.com/gofiber/fiber/v2"
	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
)

// DevelopmentCopyHandler tells the browser that the database is a production copy loaded for
// development (the strip on every page). Read once when the server starts: a copy is only
// loaded while the server is stopped, so no request reads the database for it.
type DevelopmentCopyHandler struct {
	copyOf fiber.Map // nil: not a development copy
}

// NewDevelopmentCopyHandler reads the Development Copy record
func NewDevelopmentCopyHandler(db database.Executor, dbType database.DBType) *DevelopmentCopyHandler {
	h := &DevelopmentCopyHandler{}
	copyOf := blapps.DevelopmentCopy(db, dbType)
	if copyOf != nil {
		h.copyOf = fiber.Map{
			"loaded_at":      copyOf.Loaded_at.Time.UTC().Format(time.RFC3339),
			"source_version": copyOf.Source_version.String(),
			"warn_days":      blapps.DevCopyWarnDays,
		}
	}
	return h
}

// Get returns the copy (data null on every other database)
// GET /api/development-copy
func (h *DevelopmentCopyHandler) Get(c *fiber.Ctx) error {
	sess := getSession(c)
	if sess == nil || sess.GetUserID() == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	return c.JSON(apitypes.NewSuccessResponse(h.copyOf))
}
