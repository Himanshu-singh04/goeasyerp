package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
)

// codeCoverageOpenPaths are API paths every user keeps while a Code Coverage recording runs:
// logging in and out, the translations, the version, and Code Coverage itself (its status names
// the recorder; only the recorder can stop)
var codeCoverageOpenPaths = []string{"/api/auth/", "/api/translations", "/api/version", "/api/code-coverage"}

// CodeCoverageHold refuses the API requests of other users while a Code Coverage recording
// runs (503): Go's coverage counters count every request the program serves, so a recording
// holds only its user's work. Free while nothing is recorded (one atomic read).
func CodeCoverageHold() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !codecoverage.Recording() {
			return c.Next()
		}
		path := c.Path()
		if !strings.HasPrefix(path, "/api/") {
			return c.Next()
		}
		for _, open := range codeCoverageOpenPaths {
			if strings.HasPrefix(path, open) {
				return c.Next()
			}
		}
		user := ""
		sess := getSessionFromLocals(c)
		if sess != nil {
			user = sess.GetUserID()
		}
		recorder, blocked := codecoverage.Blocks(user)
		if !blocked {
			return c.Next()
		}
		ts := i18n.GetInstance()
		language := acceptedLanguage(c.Get(fiber.HeaderAcceptLanguage), ts.GetSupportedLanguages())
		if sess != nil && sess.GetLanguage() != "" {
			language = sess.GetLanguage()
		}
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"success": false,
			"error":   ts.MessageWithParams("ERR_CODE_COVERAGE_RECORDING", language, recorder),
		})
	}
}
