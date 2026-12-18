package main

import (
	"bytes"
	"strings"
	"testing"
)

// The builder's check start: the program with its apps gets as far as it does without a
// database (the installed apps, their numbers, the tables, the pages)
func TestCheckStart(t *testing.T) {
	var out bytes.Buffer
	if code := runCheckStart(&out); code != 0 || !strings.Contains(out.String(), "the program starts") {
		t.Fatalf("exit %d: %s", code, out.String())
	}
}
