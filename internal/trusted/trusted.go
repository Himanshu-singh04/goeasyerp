// Package trusted marks GoEasyERP's own internal work: the few writes of security and system
// tables that no user's rights cover — start-up, the log writers, the scheduler's own changes of
// a job, a login's time. Permission checks refuse code without a user; code that may work
// without one says so here:
//
//	err := trusted.Run(func() error { return rec.ModifyOrError(false) })
//
// Keep fn to the write itself: everything it calls on its goroutine is internal too, triggers
// of extension apps included. The package is internal to this module, so an extension app — a
// module of its own — cannot import it.
package trusted

import (
	"sync"
	"sync/atomic"

	"github.com/hansjlachmann/goeasyerp/internal/goroutine"
)

var (
	depths  sync.Map     // goroutine number → *int: how many Runs it is in (its own goroutine only)
	running atomic.Int64 // Runs going on, in all goroutines
	inTests atomic.Bool
)

// Run runs fn as internal work of the current goroutine (not of goroutines it starts)
func Run(fn func() error) error {
	id := goroutine.ID()
	value, _ := depths.LoadOrStore(id, new(int))
	depth := value.(*int)
	*depth++
	running.Add(1)
	defer func() {
		running.Add(-1)
		*depth--
		if *depth == 0 {
			depths.Delete(id)
		}
	}()
	return fn()
}

// Is reports whether the current goroutine is in a Run
func Is() bool {
	if running.Load() == 0 {
		return false
	}
	_, ok := depths.Load(goroutine.ID())
	return ok
}

// WithoutUser reports whether code without a user may do what needs a user's rights: internal
// work (Is), and GoEasyERP's own tests that say so (package fortests)
func WithoutUser() bool {
	return inTests.Load() || Is()
}

// SetTests switches the tests' exception on or off and returns how it was (package fortests)
func SetTests(on bool) (before bool) {
	return inTests.Swap(on)
}
