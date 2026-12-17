package middleware

import (
	"bytes"
	"compress/gzip"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// A compressed body is refused before a handler unpacks it; a plain one passes (S76)
func TestNoCompressedBodies(t *testing.T) {
	app := fiber.New(fiber.Config{BodyLimit: 1 << 20})
	app.Use(NoCompressedBodies())
	read := 0
	app.Post("/api/x", func(c *fiber.Ctx) error { read = len(c.Body()); return nil })

	var bomb bytes.Buffer
	zw := gzip.NewWriter(&bomb)
	_, _ = zw.Write(make([]byte, 8<<20))
	_ = zw.Close()
	for encoding, want := range map[string]int{"gzip": 415, "br": 415, "deflate": 415, "identity, GZIP": 415, "zstd": 415, "": 200, "identity": 200} {
		read = 0
		req := httptest.NewRequest("POST", "/api/x", bytes.NewReader(bomb.Bytes()))
		if encoding != "" {
			req.Header.Set("Content-Encoding", encoding)
		}
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Errorf("%q: %d, want %d", encoding, resp.StatusCode, want)
		}
		if read > bomb.Len() {
			t.Errorf("%q: the handler read %d bytes of a body of %d", encoding, read, bomb.Len())
		}
	}
	// a second header does not get around it
	req := httptest.NewRequest("POST", "/api/x", bytes.NewReader(bomb.Bytes()))
	req.Header.Add("Content-Encoding", "identity")
	req.Header.Add("Content-Encoding", "gzip")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 415 {
		t.Errorf("two headers: %d", resp.StatusCode)
	}
}
