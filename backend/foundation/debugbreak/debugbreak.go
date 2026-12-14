// Package debugbreak gives the debugger fixed places to stop at when an error happens (VS Code's
// launch configuration "breakOnError": true). Go has no exceptions — an error is a value passed
// back up — so the base calls these functions where errors are made and where they reach the
// user, and the debugger sets function breakpoints on raised and reported:
//
//   - raised: an error is made — every app error (foundation/errors) and system.Error (the
//     classic ERROR). The frames above it are the code that raised it, with its variables: the
//     caller of the error's constructor is the trigger or routine line.
//   - reported: an error reaches the user (the API's answer, the job dialog) that did not pass
//     raised — a plain Go error; it stops once the stack has unwound, with the error's message.
//
// An error raised and handled by the code itself (a check whose error is not passed on) stops
// too, as the classic debugger stops on every ERROR. The names of raised and reported are the
// contract with the VS Code extension: never rename them.
//
// Only a program run under the debugger does anything here (GOEASYERP_DEBUGGED, set by the
// supervisor — foundation/appbundle); elsewhere Error and Shown return at once.
package debugbreak

import (
	"errors"
	"os"
	"sync"
)

// EnvDebugged: the environment variable the debug supervisor sets for the program it runs under
// the debugger (appbundle.EnvDebugged; this package imports nothing of the base)
const EnvDebugged = "GOEASYERP_DEBUGGED"

// active: the program runs under the debugger
var active = os.Getenv(EnvDebugged) == "1"

// remembered: the last errors that passed raised, so reported does not stop for them again
const rememberMax = 512

var (
	mu         sync.Mutex
	remembered = make([]error, 0, rememberMax)
	next       int
)

// Error is called where an error is made: under the debugger it stops in raised
func Error(err error) {
	if !active || err == nil {
		return
	}
	remember(err)
	raised(err)
}

// Shown is called where an error reaches the user: under the debugger it stops in reported,
// unless the error (or one it wraps) stopped in raised already
func Shown(err error) {
	if !active || err == nil || wasRaised(err) {
		return
	}
	reported(err)
}

// raised: the debugger's breakpoint for an error being made. The caller's frames show where.
//
//go:noinline
func raised(err error) {
	if testHook != nil {
		testHook("raised", err)
	}
}

// reported: the debugger's breakpoint for an error reaching the user that did not pass raised
//
//go:noinline
func reported(err error) {
	if testHook != nil {
		testHook("reported", err)
	}
}

// testHook: the tests see the stops
var testHook func(stop string, err error)

func remember(err error) {
	mu.Lock()
	defer mu.Unlock()
	if len(remembered) < rememberMax {
		remembered = append(remembered, err)
		return
	}
	remembered[next] = err
	next = (next + 1) % rememberMax
}

// wasRaised: err, or an error it wraps, passed raised
func wasRaised(err error) bool {
	mu.Lock()
	defer mu.Unlock()
	pending := []error{err}
	for len(pending) > 0 {
		e := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if e == nil {
			continue
		}
		for _, r := range remembered {
			if same(e, r) {
				return true
			}
		}
		switch w := e.(type) {
		case interface{ Unwrap() []error }:
			pending = append(pending, w.Unwrap()...)
		default:
			if inner := errors.Unwrap(e); inner != nil {
				pending = append(pending, inner)
			}
		}
	}
	return false
}

// same compares two errors; an error of an uncomparable type is never the same
func same(a, b error) (equal bool) {
	defer func() {
		if recover() != nil {
			equal = false
		}
	}()
	return a == b
}
