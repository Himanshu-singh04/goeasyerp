package codeunits

import (
	"testing"
	"time"
)

// Cancel answers an input dialog with nothing (the browser sends {}): RequestInput gives nil,
// so a caller stops — the Job Queue report runner started the job with empty values instead
func TestRequestInputCancel(t *testing.T) {
	d := OpenDialogWithID("", "request-input-cancel-test")
	SetCurrentDialog(d)
	defer ClearCurrentDialog()
	answer := func(values map[string]string) {
		go func() {
			ev := <-d.Events()
			for !d.RespondToInput(ev.ConfirmID, values) {
				time.Sleep(time.Millisecond)
			}
		}()
	}
	fields := []InputField{{Name: "code", Label: "Code", Type: "text", Required: true}}

	answer(map[string]string{})
	if got := RequestInput("Filter", fields); got != nil {
		t.Errorf("Cancel gave %v, want nil", got)
	}
	answer(map[string]string{"code": "ABC"})
	if got := RequestInput("Filter", fields); got == nil || got["code"] != "ABC" {
		t.Errorf("OK gave %v", got)
	}
	answer(map[string]string{"_ok": "1"}) // OK on a dialog without fields
	if got := RequestInput("Confirm", nil); got == nil {
		t.Error("OK without fields gave nil")
	}
}

// Notes to a browser that reads nothing do not hold the job: past the buffer they are dropped
// after a while — once, not for every note —, and Cancel works meanwhile
func TestNotesWithoutReader(t *testing.T) {
	oldWait := tellWait
	tellWait = 300 * time.Millisecond
	t.Cleanup(func() { tellWait = oldWait })
	d := OpenDialogWithID("", "notes-without-reader-test")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			d.Notify("note")
		}
		d.Hyperlink("https://example.com")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the notes hold the job")
	}

	// the browser reads again: the next note arrives
	for len(d.events) > 0 {
		<-d.events
	}
	d.Notify("after")
	if ev := <-d.events; ev.Message != "after" || ev.EventType != "notify" || ev.JobID != d.jobID {
		t.Errorf("the note after a pause: %+v", ev)
	}

	// Cancel while a note waits for room
	tellWait = time.Minute
	for len(d.events) < cap(d.events) {
		d.Notify("fill")
	}
	waiting := make(chan struct{})
	go func() { d.Notify("waits"); close(waiting) }()
	time.Sleep(20 * time.Millisecond)
	cancelled := make(chan struct{})
	go func() { d.Cancel(); close(cancelled) }()
	for _, c := range []chan struct{}{cancelled, waiting} {
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal("Cancel does not work while a note waits")
		}
	}
}
