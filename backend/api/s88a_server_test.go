package api

import (
	"database/sql"
	"net/http/httptest"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
)

// /health is answered before the rate limit and the login; another path outside /api is not
// found before it uses up the address's requests
func TestHealthAndOtherPathsBeforeTheLimits(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	s := NewServerWithDBType(db, database.DBTypeSQLite)
	s.Setup()
	status := func(path string) int {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "203.0.113.50:1234"
		resp, err := s.app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	for i := 0; i < 320; i++ {
		if got := status("/health"); got != 200 {
			t.Fatalf("health check %d: %d", i, got)
		}
		if got := status("/wp-login.php"); got != 404 {
			t.Fatalf("other path %d: %d", i, got)
		}
	}
	if got := status("/api/version"); got != 200 {
		t.Errorf("the API after them: %d, want 200 (nothing counted)", got)
	}
}
