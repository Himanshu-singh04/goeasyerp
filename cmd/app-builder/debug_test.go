package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
)

// A build list that asks for a debug build, where APP_BUILD_DEBUG=true allows it, builds the
// base's own code and the apps' modules without optimizations (one -gcflags per pattern) and
// puts the debugger and the build's own source into the bundle
func TestDebugBuild(t *testing.T) {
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
	write("apps/app-1/go.mod", "module example.com/loyalty\n\ngo 1.26\n")
	write("backend/generated/tables/internal/customer/customer_gen.go", "package customer\n")
	write("backend/generated/tables/tables_gen_test.go", "package tables\n")
	write("backend/installedapps/apps_gen.go", "package installedapps\n")
	write("backend/installedapps/notes.txt", "not go\n")
	debugger := filepath.Join(t.TempDir(), "dlv")
	if err := os.WriteFile(debugger, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := fapps.BuildList{Apps: []fapps.BuildApp{{ID: "app-1", Name: "Loyalty"}, {ID: "app-2", Name: "No Code"}}}

	env := map[string]string{EnvDebug: "true", EnvDebugger: debugger}
	getenv := func(k string) string { return env[k] }
	// a build list that does not ask for one: a normal build, also where debug builds are allowed
	args, got, refused, err := debugBuild(getenv, src, list)
	if err != nil || args != nil || got != "" || refused {
		t.Fatalf("not asked for: %v %q %v %v", args, got, refused, err)
	}
	list.Debug = true
	// asked for where the builder does not allow them (production): a normal build, said so
	args, got, refused, err = debugBuild(func(string) string { return "" }, src, list)
	if err != nil || args != nil || got != "" || !refused {
		t.Fatalf("not allowed: %v %q %v %v", args, got, refused, err)
	}

	env[EnvDebugger] = filepath.Join(t.TempDir(), "missing")
	if _, _, _, err := debugBuild(getenv, src, list); err == nil {
		t.Fatal("a missing debugger was accepted")
	}

	env[EnvDebugger] = debugger
	args, got, _, err = debugBuild(getenv, src, list)
	if err != nil {
		t.Fatal(err)
	}
	if got != debugger {
		t.Errorf("debugger %q, want %q", got, debugger)
	}
	want := []string{
		"-gcflags=github.com/hansjlachmann/goeasyerp/backend/business-logic/...=-N -l",
		"-gcflags=github.com/hansjlachmann/goeasyerp/backend/foundation/...=-N -l",
		"-gcflags=github.com/hansjlachmann/goeasyerp/backend/api/...=-N -l",
		"-gcflags=example.com/loyalty/...=-N -l",
	}
	if !slices.Equal(args, want) {
		t.Errorf("args\n%q\nwant\n%q", args, want)
	}

	bundle := t.TempDir()
	if err := copyDebugFiles(bundle, src, debugger); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]bool{
		"dlv": true,
		"debug-source/github.com/hansjlachmann/goeasyerp/backend/generated/tables/internal/customer/customer_gen.go": true,
		"debug-source/github.com/hansjlachmann/goeasyerp/backend/generated/tables/tables_gen_test.go":                false,
		"debug-source/github.com/hansjlachmann/goeasyerp/backend/installedapps/apps_gen.go":                          true,
		"debug-source/github.com/hansjlachmann/goeasyerp/backend/installedapps/notes.txt":                            false,
	} {
		_, err := os.Stat(filepath.Join(bundle, filepath.FromSlash(rel)))
		if (err == nil) != want {
			t.Errorf("%s: exists %v, want %v", rel, err == nil, want)
		}
	}
	info, err := os.Stat(filepath.Join(bundle, "dlv"))
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the debugger is not executable in the bundle: %v", err)
	}
}
