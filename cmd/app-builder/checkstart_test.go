package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/appbundle"
)

// checkStart: a program that starts passes, one that stops fails the build; the program gets
// none of the builder's environment (its tokens and passwords)
func TestCheckStart(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "builder-secret-token")
	for _, c := range []struct {
		name, script string
		ok           bool
	}{
		{"starts", "echo \"check-start $1\"; env; exit 0", true},
		{"panics", "echo 'panic: an app panics in its Register'; exit 2", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			program := filepath.Join(dir, appbundle.BinaryName)
			if err := os.WriteFile(program, []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			log := &buildLog{}
			err := checkStart(context.Background(), dir, log)
			if (err == nil) != c.ok {
				t.Fatalf("err %v, output %s", err, log.buf.String())
			}
			out := log.buf.String()
			if c.ok && !strings.Contains(out, "check-start check-start") {
				t.Errorf("the program was not run in its check mode: %s", out)
			}
			if strings.Contains(out, "builder-secret-token") {
				t.Error("the builder's environment reached the program")
			}
		})
	}
}
