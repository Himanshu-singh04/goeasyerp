// Package goroutine gives the number of the running goroutine: what a run keeps for the code it
// calls (its user, dialog, internal work) is stored by it.
package goroutine

import (
	"bytes"
	"runtime"
	"strconv"
)

// ID returns the number of the current goroutine
func ID() uint64 {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	// Stack trace format: "goroutine 123 [running]:"
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	b = b[:bytes.IndexByte(b, ' ')]
	n, _ := strconv.ParseUint(string(b), 10, 64)
	return n
}
