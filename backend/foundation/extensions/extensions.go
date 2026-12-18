// Package extensions runs the Go code of the extension apps built into the program. Each app's
// Go module has a root package with a Register function that registers its business logic
// (gtables.Register<Table>Logic …); the build generates a call of Install per app
// (backend/installedapps/apps_gen.go, written by extmerge), in dependency order, after the base
// application's own logic is registered. While an app's Register runs, Current names it, so
// what it registers can be told apart from the base application's and other apps'.
package extensions

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

var (
	mu        sync.Mutex
	current   string
	installed []string
	anyApp    atomic.Bool
)

// Install runs an app's Register with the app as the current one. An app is installed once.
func Install(appID string, register func()) {
	mu.Lock()
	for _, id := range installed {
		if id == appID {
			mu.Unlock()
			panic(fmt.Sprintf("extension app %s is installed twice", appID))
		}
	}
	current = appID
	mu.Unlock()

	defer func() {
		mu.Lock()
		current = ""
		installed = append(installed, appID)
		anyApp.Store(true)
		mu.Unlock()
	}()
	register()
}

// Current is the app whose Register is running — "" for the base application (its logic
// registers in its packages' init, before any app)
func Current() string {
	mu.Lock()
	defer mu.Unlock()
	return current
}

// Registering is the app a registration belongs to (Current) — what registers business logic,
// functions, routines, reports, page triggers and event subscribers calls it. An app registers
// only while its Register runs: code of an app that registers anything at another time (in an
// init function, or later while the server runs) would be taken for the base application's —
// running while the app is disabled, outside its number series. Registering panics then,
// naming what was registered. An app's tests (a _test.go file in a test binary) may.
func Registering(what string) string {
	mu.Lock()
	app := current
	mu.Unlock()
	if app == "" && calledFromApp() {
		panic(fmt.Sprintf("%s is registered by an extension app outside its Register: an app registers its logic, functions, routines, reports, page triggers and event subscribers only in its Register", what))
	}
	return app
}

// baseModulePrefix: the base module's package paths ("github.com/…/goeasyerp/"), taken from
// this package's own path
var baseModulePrefix = func() string {
	pc, _, _, _ := runtime.Caller(0)
	module, _, _ := strings.Cut(runtime.FuncForPC(pc).Name(), "/backend/foundation/extensions.")
	return module + "/"
}()

// calledFromApp reports whether code of a module other than the base is on the goroutine's
// stack (appFrame)
func calledFromApp() bool {
	var pcs [64]uintptr
	n := runtime.Callers(3, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if appFrame(frame.Function, frame.File) {
			return true
		}
		if !more {
			return false
		}
	}
}

// appCodeForTests: functions with this prefix count as an app's code (this package's tests)
var appCodeForTests string

// appFrame reports whether a function on the stack is an extension app's: its package path
// starts with a host name (every module but the standard library — and program main — has a
// dot in its first element; an app's module path must) and it is not the base's. An app's
// tests (a _test.go file in a test binary) are not counted.
func appFrame(function, file string) bool {
	if appCodeForTests != "" && strings.HasPrefix(function, appCodeForTests) {
		return true
	}
	first, _, slash := strings.Cut(function, "/")
	if !slash || !strings.Contains(first, ".") || strings.HasPrefix(function, baseModulePrefix) {
		return false
	}
	return !(testing.Testing() && strings.HasSuffix(file, "_test.go"))
}

// Any reports whether an extension app's code is installed at all (cheap: checked on writes)
func Any() bool {
	return anyApp.Load()
}

// Installed lists the apps whose Go code was installed, in the order it was
func Installed() []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), installed...)
}

var (
	enabledMu sync.RWMutex
	disabled  = map[string]bool{}
)

// Enabled reports whether an app's code runs: the base application ("") always, an extension
// app unless it was disabled (SetDisabled)
func Enabled(appID string) bool {
	if appID == "" {
		return true
	}
	enabledMu.RLock()
	defer enabledMu.RUnlock()
	return !disabled[appID]
}

// SetDisabled sets the apps whose code does not run (the installed apps switched off); every
// other app's code runs
func SetDisabled(appIDs ...string) {
	set := map[string]bool{}
	for _, id := range appIDs {
		set[id] = true
	}
	enabledMu.Lock()
	disabled = set
	enabledMu.Unlock()
}

// EnabledLogic returns the registered logic of a table without the logic of disabled apps
// (apps[i] registered logic[i]); the list itself when no app is disabled
func EnabledLogic(logic []any, apps []string) []any {
	enabledMu.RLock()
	defer enabledMu.RUnlock()
	if len(disabled) == 0 {
		return logic
	}
	out := make([]any, 0, len(logic))
	for i, l := range logic {
		if i < len(apps) && disabled[apps[i]] {
			continue
		}
		out = append(out, l)
	}
	return out
}

var objectApp func(objectType string, id int) string

// SetObjectApps sets how an object's app is found (by the number series of the installed apps;
// "" for the base application)
func SetObjectApps(fn func(objectType string, id int) string) {
	enabledMu.Lock()
	objectApp = fn
	enabledMu.Unlock()
}

// ObjectEnabled reports whether an object (a table, page, report or codeunit by its number)
// may run: the base application's always, an extension app's while the app is enabled
func ObjectEnabled(objectType string, id int) bool {
	enabledMu.RLock()
	fn := objectApp
	enabledMu.RUnlock()
	if fn == nil {
		return true
	}
	return Enabled(fn(objectType, id))
}
