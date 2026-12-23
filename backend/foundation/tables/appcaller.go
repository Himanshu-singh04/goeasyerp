package tables

import (
	"bytes"
	"reflect"
	"runtime"
	"strings"
	"testing"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
)

// The base module's package paths, taken from this package's own path (…/backend/foundation/tables)
var (
	basePrefix      string // "github.com/…/goeasyerp/"
	generatedPrefix string // the generated records: …/backend/generated/tables
	thisPackage     string // …/backend/foundation/tables.
)

func init() {
	pc, _, _, _ := runtime.Caller(0)
	name := runtime.FuncForPC(pc).Name() // …/backend/foundation/tables.init.N
	module, _, _ := strings.Cut(name, "/backend/foundation/tables.")
	basePrefix = module + "/"
	generatedPrefix = module + "/backend/generated/tables"
	thisPackage = module + "/backend/foundation/tables."
}

// CalledByApp reports whether a write of a record comes from an extension app's code: the first
// function on the goroutine's stack outside the generated records and this package — the code
// that asked for the write — is not in the base module. Writes of posted tables (ledger entries,
// registers) are the base's posting's alone: an app posts through the base's posting routines,
// which write them (their frames are the base's). An app's tests may write them to set up their
// data (a test binary, a _test.go file). Without any app installed it is false at once.
//
// A write the Go runtime runs for a panic or Goexit (a deferred call: `defer entry.DeleteAll()`)
// counts as an app's: the frame below the runtime's is then the function that panicked — a base
// function an app may call (S89, 61) —, not the code that deferred the write. The base's own
// deferred writes run inside a function of their own (`defer func() { … }()`), whose frame decides.
func CalledByApp() bool {
	if !extensions.Any() {
		return false
	}
	return callerIsApp(3)
}

// callerIsApp: CalledByApp's decision over the stack, from skip (runtime.Callers' count) on
func callerIsApp(skip int) bool {
	var pcs [64]uintptr
	n := runtime.Callers(skip, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		fn := frame.Function
		if fn == "runtime.gopanic" || fn == "runtime.Goexit" {
			return true
		}
		passThrough := strings.HasPrefix(fn, generatedPrefix) || strings.HasPrefix(fn, thisPackage) ||
			strings.HasPrefix(fn, "runtime.")
		if !passThrough {
			if strings.HasPrefix(fn, basePrefix) {
				return false
			}
			if testing.Testing() && strings.HasSuffix(frame.File, "_test.go") {
				return false
			}
			return true
		}
		if !more {
			return false
		}
	}
}

// checkSourcesInTests: CheckSource also checks in a test binary (its own tests)
var checkSourcesInTests = false

// CheckSource panics when a record is opened (the generated New<Table>, Get<Setup>) from a
// source that is not a type of the base application (S68): records are opened in the database
// and company of what the code was given — a record, a run, an event's record — never of a
// type an app made, which could name another company or database. The app audit's type check
// refuses such types; this is the server's own check of it. Without any app installed, and in
// tests (an app's tests set up their own sources), it does nothing.
func CheckSource(from Source, table string) {
	if !extensions.Any() || (testing.Testing() && !checkSourcesInTests) {
		return
	}
	t := reflect.TypeOf(from)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t != nil && t.Name() != "" && strings.HasPrefix(t.PkgPath(), basePrefix) {
		return
	}
	panic(apperrors.RecordSourceApp(table))
}

// ChangedExcept reports whether a stored field other than those in allowed differs from its old
// value (StoreOldValues): without old values everything has changed
func (tf *TableFields) ChangedExcept(ref FieldRef, old map[string]any, allowed map[string]bool) bool {
	if old == nil {
		return true
	}
	for i := range tf.Fields {
		info := tf.Fields[i].Info
		if info.FlowField || allowed[info.Name] {
			continue
		}
		if p, ok := ref(i).(*[]byte); ok {
			o, _ := old[info.Name].([]byte)
			if !bytes.Equal(*p, o) {
				return true
			}
			continue
		}
		if tf.Changed(ref, old, info.Name) {
			return true
		}
	}
	return false
}
