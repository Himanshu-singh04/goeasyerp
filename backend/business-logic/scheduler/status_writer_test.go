package scheduler

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Only a background run changes a job's Status: the scheduler sets it after the run (Error, or
// On Hold after a Once job). A job run from the page (Run, F9) or a routine the job runs never
// sets it — the routine returns its error and the scheduler decides. The one exception: the
// safety step of a production copy loaded for development puts every job On Hold
// (apps/devcopy.go) — the server is not running then, and nothing of production may run there.
func TestOnlyTheSchedulerSetsJobQueueStatus(t *testing.T) {
	allowed := map[string]bool{filepath.Join("..", "apps", "devcopy.go"): true}
	setsStatus := regexp.MustCompile(`\.Status\s*=\s*gtables\.JobQueue_Status\.|gtables\.JobQueueStatus\b`)
	root := filepath.Join("..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.Base(filepath.Dir(path)) == "scheduler" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if setsStatus.Match(src) && !allowed[path] {
			t.Errorf("%s sets a Job Queue Status: only the scheduler may (a manual run must not change it)", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
