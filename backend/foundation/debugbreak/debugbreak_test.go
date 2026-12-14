package debugbreak

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

// stops records where the debugger would have stopped
func stops(t *testing.T) *[]string {
	t.Helper()
	var got []string
	testHook = func(stop string, err error) { got = append(got, stop+": "+err.Error()) }
	t.Cleanup(func() { testHook = nil })
	return &got
}

func debugged(t *testing.T, on bool) {
	t.Helper()
	old := active
	active = on
	t.Cleanup(func() { active = old })
}

// Without the debugger nothing stops and nothing is remembered
func TestNotDebugged(t *testing.T) {
	debugged(t, false)
	got := stops(t)
	err := errors.New("refused")
	Error(err)
	Shown(err)
	if len(*got) != 0 {
		t.Errorf("stopped without the debugger: %v", *got)
	}
}

// An error raised stops once, where it is made — not again when it reaches the user, also
// wrapped; a plain error stops where it reaches the user
func TestStops(t *testing.T) {
	debugged(t, true)
	got := stops(t)
	raisedErr := errors.New("customer is blocked")
	Error(raisedErr)
	Shown(fmt.Errorf("posting: %w", raisedErr))
	Shown(errors.Join(errors.New("other"), raisedErr))
	plain := errors.New("connection refused")
	Shown(plain)
	Shown(nil)
	Error(nil)
	want := []string{"raised: customer is blocked", "reported: connection refused"}
	if fmt.Sprint(*got) != fmt.Sprint(want) {
		t.Errorf("stops %q, want %q", *got, want)
	}
}

// The memory of raised errors is bounded: the oldest are forgotten
func TestRememberedIsBounded(t *testing.T) {
	debugged(t, true)
	stops(t)
	first := errors.New("first")
	Error(first)
	for i := range rememberMax {
		Error(fmt.Errorf("error %d", i))
	}
	if len(remembered) != rememberMax {
		t.Errorf("remembered %d errors, want at most %d", len(remembered), rememberMax)
	}
	if wasRaised(first) {
		t.Error("the oldest error is still remembered")
	}
}

// An error of an uncomparable type is never taken for a raised one (no panic)
type listError []string

func (l listError) Error() string { return fmt.Sprint([]string(l)) }

func TestUncomparableError(t *testing.T) {
	debugged(t, true)
	got := stops(t)
	Error(listError{"a"})
	Shown(listError{"a"})
	if len(*got) != 2 {
		t.Errorf("stops %q, want raised and reported", *got)
	}
}

// The variable is the one the debug supervisor sets
func TestEnvDebugged(t *testing.T) {
	if EnvDebugged != "GOEASYERP_DEBUGGED" {
		t.Errorf("EnvDebugged = %q", EnvDebugged)
	}
	if _, set := os.LookupEnv(EnvDebugged); set {
		t.Skip("the tests run under the debugger")
	}
}
