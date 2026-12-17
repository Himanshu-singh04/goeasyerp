package trusted

import (
	"errors"
	"testing"
)

func TestRun(t *testing.T) {
	if Is() || WithoutUser() {
		t.Fatal("internal outside Run")
	}
	want := errors.New("x")
	err := Run(func() error {
		_ = Run(func() error { return nil })
		if !Is() || !WithoutUser() {
			t.Error("not internal after a nested Run")
		}
		other := make(chan bool)
		go func() { other <- Is() }()
		if <-other {
			t.Error("a goroutine started in Run is internal")
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Errorf("error %v", err)
	}
	if Is() {
		t.Error("internal after Run")
	}
	func() {
		defer func() { _ = recover() }()
		_ = Run(func() error { panic("x") })
	}()
	if Is() || running.Load() != 0 {
		t.Error("internal after a panic in Run")
	}
}
