package tables

import (
	"strings"
	"testing"
	"time"
)

func TestPlaceholdersAreNumbered(t *testing.T) {
	r := &Rec{Postgres: true}
	for _, c := range []struct {
		sql   string
		count int
		want  string
	}{
		{"a = ? AND b = ?", 2, "a = $1 AND b = $2"},
		{"a = ? AND b = ?", 1, "a = $1 AND b = ?"},
		{"a = ?", 3, "a = $1"},
		{"1=1", 0, "1=1"},
	} {
		if got := r.Placeholders(c.sql, c.count); got != c.want {
			t.Errorf("%q, %d: %q", c.sql, c.count, got)
		}
	}
	// the time grows with the statement only
	start := time.Now()
	r.Placeholders(strings.Repeat("amount = ? OR ", 200000), 200000)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("200000 arguments took %v", took)
	}
}

// A filter code builds with more values than a statement takes matches no rows
func TestFilterPartsAreLimited(t *testing.T) {
	var q Query
	q.SetFilter(testQT(false), "code", strings.Repeat("A|", 70000)+"A")
	where, args := q.Where(testQT(false))
	if where != "1=0" || len(args) != 0 {
		t.Errorf("%.40s with %d arguments", where, len(args))
	}
}
