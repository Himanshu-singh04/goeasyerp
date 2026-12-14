package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// prepare-dev-copy refuses outside a development container and without PostgreSQL, and says so
// in its JSON line
func TestPrepareDevCopyRefuses(t *testing.T) {
	t.Setenv("GOEASYERP_DEV_ENDPOINT", "")
	t.Setenv("DB_HOST", "")
	var out bytes.Buffer
	if code := runPrepareDevCopy([]string{"--json"}, &out); code != 1 || !strings.Contains(out.String(), "GOEASYERP_DEV_ENDPOINT") {
		t.Errorf("without the development endpoint: %d %s", code, out.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var result devCopyResult
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil || result.OK || result.Error == "" {
		t.Errorf("json line %q: %v", lines[len(lines)-1], err)
	}

	t.Setenv("GOEASYERP_DEV_ENDPOINT", "true")
	out.Reset()
	if code := runPrepareDevCopy(nil, &out); code != 1 || !strings.Contains(out.String(), "PostgreSQL") {
		t.Errorf("on SQLite: %d %s", code, out.String())
	}
	out.Reset()
	if code := runPrepareDevCopy([]string{"--no-such-flag"}, &out); code != 1 {
		t.Errorf("an unknown flag: %d", code)
	}
}
