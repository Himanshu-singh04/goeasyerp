package tables

import (
	"runtime"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
)

// writeProbe stands for a record's write method: it asks what CalledByApp asks, from inside
type writeProbe struct{ app *bool }

func (p writeProbe) write() { *p.app = callerIsApp(2) }

// A write deferred by an app and run by the Go runtime while a base function panics is an app's:
// the frame below the runtime's is the base function that panicked, not the code that asked (S89, 61)
func TestCalledByAppDuringAPanic(t *testing.T) {
	app := false
	func() {
		defer func() { _ = recover() }()
		defer writeProbe{&app}.write() // as `defer entry.DeleteAll()`
		types.MustDecimal("x")         // a base function an app may call, which panics
	}()
	if !app {
		t.Error("a write run by a panic in a base function counts as the base's")
	}
}

// The same for a write the runtime runs for Goexit
func TestCalledByAppDuringGoexit(t *testing.T) {
	app := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer writeProbe{&app}.write()
		runtime.Goexit()
	}()
	<-done
	if !app {
		t.Error("a write run by Goexit counts as the base's")
	}
}
