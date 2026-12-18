// Package extensions runs the Go code of the extension apps built into the program. Each app's
// Go module has a root package with a Register function that registers its business logic
// (gtables.Register<Table>Logic …); the build generates a call of Install per app
// (backend/installedapps/apps_gen.go, written by extmerge), in dependency order, after the base
// application's own logic is registered. While an app's Register runs, Current names it, so
// what it registers can be told apart from the base application's and other apps'.
package extensions

import (
	"fmt"
	"sync"
	"sync/atomic"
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
