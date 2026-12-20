package securitylog

import (
	"testing"
	"unsafe"
)

// An event waits in the queue after its request: it keeps copies of the texts, not strings
// in the request's buffer, which the next request overwrites.
func TestEventKeepsCopies(t *testing.T) {
	buffer := []byte("client-one")
	kept := clip(unsafe.String(&buffer[0], len(buffer)), 64)
	copy(buffer, "client-two")
	if kept != "client-one" {
		t.Errorf("the event's text changed to %q", kept)
	}
}
