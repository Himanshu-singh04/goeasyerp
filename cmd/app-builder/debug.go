package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/appbundle"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
)

// EnvDebug: "true" allows debug builds — the development container (docker-compose.dev.yml),
// for breakpoints in VS Code; never production (code built for the debugger runs slower, and
// the bundle carries the debugger). A build is a debug build when its build list asks for one
// (a development publish with "debug": true in VS Code's launch configuration).
const EnvDebug = "APP_BUILD_DEBUG"

// EnvDebugger: where the builder finds the debugger it puts into a debug build (default: the
// builder image's Delve)
const EnvDebugger = "APP_BUILD_DEBUGGER"

const defaultDebugger = "/usr/local/bin/dlv"

// debugPackages: the base's own code a developer steps into, built without optimizations so
// breakpoints and variables behave. The generated table code stays optimized: it is the slowest
// package to compile, and a breakpoint there is rarely needed.
var debugPackages = []string{"backend/business-logic", "backend/foundation", "backend/api"}

// debugBuild: for a build list that asks for a debug build where APP_BUILD_DEBUG=true allows
// it, the go build flags of a debug build (optimizations and inlining off for the base's own
// code and the apps' modules — one -gcflags per package pattern, as go build takes them) and the
// debugger to put into the bundle. refused: a debug build was asked for where it is not allowed
// (the build is a normal one).
func debugBuild(getenv func(string) string, src string, list fapps.BuildList) (args []string, debugger string, refused bool, err error) {
	if !list.Debug {
		return nil, "", false, nil
	}
	if !strings.EqualFold(strings.TrimSpace(getenv(EnvDebug)), "true") {
		return nil, "", true, nil
	}
	debugger = strings.TrimSpace(getenv(EnvDebugger))
	if debugger == "" {
		debugger = defaultDebugger
	}
	info, err := os.Stat(debugger)
	if err != nil || info.IsDir() {
		return nil, "", false, fmt.Errorf("%s=true, but the debugger %s is missing: use the builder image of this release", EnvDebug, debugger)
	}
	for _, pkg := range debugPackages {
		args = append(args, "-gcflags="+codecoverage.BaseModule+"/"+pkg+"/...=-N -l")
	}
	modules, err := appModules(src, list)
	if err != nil {
		return nil, "", false, err
	}
	for _, m := range modules {
		args = append(args, "-gcflags="+m.module+"/...=-N -l")
	}
	return args, debugger, false, nil
}

// debugSources: the source only the build has, relative to the merged tree — the table code
// generated from the merged definitions and the list of installed apps
var debugSources = []string{"backend/generated", "backend/installedapps"}

// copyDebugFiles puts the debugger and the build's own source (.go files, not tests) into the
// bundle: the source under debug-source/<module path>/<path in the module>, as the program
// names its files (built with -trimpath)
func copyDebugFiles(bundle, src, debugger string) error {
	err := copyFile(debugger, filepath.Join(bundle, appbundle.DebuggerName))
	if err != nil {
		return fmt.Errorf("the debugger: %w", err)
	}
	for _, rel := range debugSources {
		dir := filepath.Join(src, filepath.FromSlash(rel))
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			name, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			to := filepath.Join(bundle, appbundle.DebugSourceDir, filepath.FromSlash(codecoverage.BaseModule), name)
			return copyFile(path, to)
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
