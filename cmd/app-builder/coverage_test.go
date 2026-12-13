package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
)

// APP_BUILD_COVERAGE=true instruments business logic, the apps' modules and the main package
// (Go clears and writes counters only then), and copies the counted sources (not tests) into
// the bundle by their name in the coverage data
func TestCoverageBuild(t *testing.T) {
	src := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("backend/business-logic/tables/customer.go", "package tables\n")
	write("backend/business-logic/tables/customer_test.go", "package tables\n")
	write("apps/app-1/go.mod", "module example.com/loyalty\n\ngo 1.26\n")
	write("apps/app-1/logic/points.go", "package logic\n")
	list := fapps.BuildList{Apps: []fapps.BuildApp{{ID: "app-1", Name: "Loyalty"}, {ID: "app-2", Name: "No Code"}}}

	off := func(string) string { return "" }
	args, sources, err := coverageBuild(off, src, list)
	if err != nil || args != nil || sources != nil {
		t.Fatalf("without the switch: %v %v %v", args, sources, err)
	}

	on := func(k string) string {
		if k == EnvCoverage {
			return "true"
		}
		return ""
	}
	args, sources, err = coverageBuild(on, src, list)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-cover", "-covermode=atomic",
		"github.com/hansjlachmann/goeasyerp/backend/business-logic/...",
		"github.com/hansjlachmann/goeasyerp/cmd/api-server",
		"example.com/loyalty/..."} {
		if !strings.Contains(joined, want) {
			t.Errorf("%q not in %q", want, joined)
		}
	}

	bundle := t.TempDir()
	if err := copyCoverageSources(bundle, sources); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]bool{
		"coverage-source/github.com/hansjlachmann/goeasyerp/backend/business-logic/tables/customer.go":      true,
		"coverage-source/github.com/hansjlachmann/goeasyerp/backend/business-logic/tables/customer_test.go": false,
		"coverage-source/example.com/loyalty/logic/points.go":                                               true,
	} {
		_, err := os.Stat(filepath.Join(bundle, filepath.FromSlash(rel)))
		if (err == nil) != want {
			t.Errorf("%s: exists %v, want %v", rel, err == nil, want)
		}
	}
}
