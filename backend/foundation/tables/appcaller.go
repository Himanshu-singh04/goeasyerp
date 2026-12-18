package tables

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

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
func CalledByApp() bool {
	if !extensions.Any() {
		return false
	}
	var pcs [64]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		fn := frame.Function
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
