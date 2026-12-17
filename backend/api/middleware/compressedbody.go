package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
)

// NoCompressedBodies refuses a request whose body is compressed (415). The size limit of a
// request counts the bytes that arrive; a small compressed body could unpack to gigabytes when a
// handler reads it. No client of the API sends one.
func NoCompressedBodies() fiber.Handler {
	return func(c *fiber.Ctx) error {
		for _, value := range c.Request().Header.PeekAll(fiber.HeaderContentEncoding) {
			for _, encoding := range strings.Split(string(value), ",") {
				encoding = strings.ToLower(strings.TrimSpace(encoding))
				if encoding != "" && encoding != "identity" {
					return c.Status(fiber.StatusUnsupportedMediaType).JSON(fiber.Map{
						"success": false,
						"error":   "Compressed request bodies are not accepted: send the body without Content-Encoding",
					})
				}
			}
		}
		return c.Next()
	}
}
