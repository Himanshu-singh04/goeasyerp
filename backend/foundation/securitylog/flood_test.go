package securitylog

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The addresses of one IPv6 /64 are one address to the throttle; IPv4 addresses each their own
func TestRecordThrottlesAnIPv6Network(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	reset(func() time.Time { return now })
	t.Cleanup(Reset)
	events := capture(t)
	for i := 0; i < 50; i++ {
		Record(Event{Kind: CrossSiteRefused, Address: fmt.Sprintf("2001:db8:1:2::%x", i+1)})
	}
	if got := events(); len(got) != throttleLimit {
		t.Fatalf("one /64: %d events written, want %d", len(got), throttleLimit)
	}
	now = now.Add(throttleWindow)
	got := events()
	if more := got[len(got)-1]; more.Count != 50-throttleLimit {
		t.Errorf("the held-back event counts %d: %+v", more.Count, more)
	}
	if AddressKey("192.0.2.1") != "192.0.2.1" || AddressKey("2001:db8:1:2:3::4") != "2001:db8:1:2::/64" {
		t.Errorf("keys %q %q", AddressKey("192.0.2.1"), AddressKey("2001:db8:1:2:3::4"))
	}
}

// Events of one kind from many users and addresses stop at kindLimit within a minute, so a flood
// cannot fill the queue and push out other events; the held-back ones are one event with their
// number
func TestRecordLimitsAKind(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	reset(func() time.Time { return now })
	t.Cleanup(Reset)
	events := capture(t)
	for i := 0; i < 3*kindLimit; i++ {
		Record(Event{Kind: CrossSiteRefused, UserID: fmt.Sprintf("u%d", i), Address: fmt.Sprintf("198.51.100.%d", i%250)})
	}
	Record(Event{Kind: LoginLocked, UserID: "kari", Address: "192.0.2.7"})
	got := events()
	if len(got) != kindLimit+1 || got[len(got)-1].Kind != LoginLocked {
		t.Fatalf("%d events written, the last %v", len(got), got[len(got)-1].Kind)
	}
	now = now.Add(throttleWindow)
	got = events()
	more := got[len(got)-1]
	if more.Kind != CrossSiteRefused || more.Count != 2*kindLimit || !strings.Contains(more.Details, "all users and addresses") {
		t.Errorf("the held-back event: %+v", more)
	}
}

// When the throttle's table is full, a new user or address shares one window per kind instead of
// being written without a limit
func TestRecordWhenTheWindowsAreFull(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	reset(func() time.Time { return now })
	t.Cleanup(Reset)
	rec.mu.Lock()
	for i := 0; i < maxWindows; i++ {
		rec.windows[fmt.Sprintf("x%d", i)] = &window{start: now}
	}
	rec.mu.Unlock()
	events := capture(t)
	for i := 0; i < 20; i++ {
		Record(Event{Kind: LoginFailed, UserID: fmt.Sprintf("guess%d", i), Address: "203.0.113.9"})
	}
	if got := events(); len(got) != throttleLimit {
		t.Fatalf("%d events written, want %d", len(got), throttleLimit)
	}
}

// What a request sends (a user ID at login) is stored as text the table takes: no NUL, no line
// breaks, valid UTF-8; one event the table still refuses does not take the batch with it
func TestRecordCleansAndWritesTheRest(t *testing.T) {
	reset(time.Now)
	t.Cleanup(Reset)
	Record(Event{Kind: LoginFailed, UserID: "adm\x00in\xff", Company: "c\n1", Details: "x\r\nsecurity: Login user=\"boss\""})
	rec.mu.Lock()
	e := rec.queue[0]
	rec.mu.Unlock()
	for _, value := range []string{e.UserID, e.Company, e.Details} {
		if strings.ContainsAny(value, "\x00\r\n") {
			t.Errorf("not cleaned: %q", value)
		}
		for _, b := range []byte(value) {
			if b == 0xff {
				t.Errorf("invalid UTF-8 kept: %q", value)
			}
		}
	}
	Reset()

	var written []Event
	stop := Start(func(events []Event) error {
		for _, e := range events {
			if e.UserID == "BAD" {
				return errors.New("refused")
			}
		}
		written = append(written, events...)
		return nil
	})
	t.Cleanup(stop)
	Record(Event{Kind: LoginLocked, UserID: "kari", Address: "192.0.2.1"})
	Record(Event{Kind: AccessRefused, UserID: "BAD", Address: "192.0.2.2"})
	Record(Event{Kind: DataExported, UserID: "ola", Address: "192.0.2.3"})
	Flush()
	if len(written) != 2 || written[0].UserID != "kari" || written[1].UserID != "ola" {
		t.Errorf("written %+v", written)
	}
}
