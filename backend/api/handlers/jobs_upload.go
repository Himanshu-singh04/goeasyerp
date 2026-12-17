package handlers

import (
	"errors"
	"strconv"

	"github.com/gofiber/fiber/v2"
	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
)

// Files uploaded to a running job for an input field of type "upload": the browser announces
// the file (StartUpload) and sends it in pieces (AppendUpload) below the request size limit;
// the routine reads it with fcodeunits.UploadedFile. Only the user who started the job, in its
// company, can upload to it.

// StartUpload begins an upload
// POST /api/jobs/:id/uploads  {field, name, size} → {upload_id, piece_size}
func (h *JobsHandler) StartUpload(c *fiber.Ctx) error {
	dialog, status := ownJob(c, c.Params("id"))
	if dialog == nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse("Job not found"))
	}
	var req struct {
		Field string `json:"field"`
		Name  string `json:"name"`
		Size  int64  `json:"size"`
	}
	err := c.BodyParser(&req)
	if err != nil || req.Field == "" {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse("Invalid request body"))
	}
	upload, err := dialog.StartUpload(req.Field, req.Name, req.Size)
	if err != nil {
		return uploadError(c, err)
	}
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"upload_id":  upload.ID,
		"piece_size": fcodeunits.UploadPieceMaxSize,
	}))
}

// AppendUpload adds a piece of the file (the request body, raw) where the file received so far
// ends
// PUT /api/jobs/:id/uploads/:upload?offset=<bytes received so far> → {received}
func (h *JobsHandler) AppendUpload(c *fiber.Ctx) error {
	dialog, status := ownJob(c, c.Params("id"))
	if dialog == nil {
		return c.Status(status).JSON(apitypes.NewErrorResponse("Job not found"))
	}
	offset, err := strconv.ParseInt(c.Query("offset"), 10, 64)
	if err != nil || offset < 0 {
		return c.Status(fiber.StatusBadRequest).JSON(apitypes.NewErrorResponse("Invalid offset"))
	}
	received, err := dialog.AppendUpload(c.Params("upload"), offset, c.Body())
	if err != nil {
		return uploadError(c, err)
	}
	return c.JSON(apitypes.NewSuccessResponse(map[string]interface{}{
		"received": received,
	}))
}

// uploadError answers a refused upload request
func uploadError(c *fiber.Ctx, err error) error {
	var status int
	switch {
	case errors.Is(err, fcodeunits.ErrUploadNotFound):
		status = fiber.StatusNotFound
	case errors.Is(err, fcodeunits.ErrUploadTooLarge):
		status = fiber.StatusRequestEntityTooLarge
	case errors.Is(err, fcodeunits.ErrUploadOffset):
		status = fiber.StatusConflict
	case errors.Is(err, fcodeunits.ErrTooManyUploads):
		status = fiber.StatusTooManyRequests
	case errors.Is(err, fcodeunits.ErrUploadsFull):
		text := i18n.GetInstance().Message("ERR_UPLOADS_FULL", getLanguageOrDefault(getSession(c)))
		return c.Status(fiber.StatusInsufficientStorage).JSON(apitypes.NewErrorResponse(text))
	case errors.Is(err, fcodeunits.ErrUploadNotAllowed), errors.Is(err, fcodeunits.ErrUploadIncomplete):
		status = fiber.StatusBadRequest
	default:
		status = fiber.StatusInternalServerError
	}
	return c.Status(status).JSON(apitypes.NewErrorResponse(err.Error()))
}
