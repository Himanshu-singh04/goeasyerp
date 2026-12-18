package appbundle

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary plays two parts of a start: with envTestExec it is the launcher that executes
// a bundle (Exec), and with StartWatchCommand it is the watch, with a short deadline
const envTestExec = "GOEASYERP_TEST_EXEC_BUNDLE"

const testDeadline = 2 * time.Second

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == StartWatchCommand {
		os.Exit(RunStartWatch(os.Stdin, testDeadline, EndParent))
	}
	if dir := os.Getenv(envTestExec); dir != "" {
		err := Exec(dir, 7, dir)
		os.Stderr.WriteString("exec: " + err.Error() + "\n")
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// fakeBundle writes a bundle whose program is a shell script with body, and its build.json
func fakeBundle(t *testing.T, body string, watch bool) string {
	t.Helper()
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, BinaryName), []byte("#!/bin/sh\n"+body+"\n"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	err = WriteManifest(dir, &Manifest{BuildNo: 7, BaseVersion: "1.0.0", StartWatch: watch})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// startLauncher runs the test binary as a launcher that executes the bundle in dir
func startLauncher(t *testing.T, dir string) (*exec.Cmd, chan error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), envTestExec+"="+dir)
	err := cmd.Start()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, done
}

// A bundle's program that never gets past its apps' code (here: never closes the watch's pipe)
// is ended by the watch, so the start is counted and the launcher can fall back
func TestStartWatchEndsAProgramThatHangs(t *testing.T) {
	dir := fakeBundle(t, "exec sleep 600", true)
	_, done := startLauncher(t, dir)
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("the program ended with %v, not by a signal", err)
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
			t.Fatalf("the program ended with %v, not by SIGTERM", err)
		}
	case <-time.After(testDeadline + 20*time.Second):
		t.Fatal("the program that hangs was not ended")
	}
}

// A program that tells the watch in time keeps running, and the watch ends
func TestStartWatchLeavesAProgramThatStarted(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	// the script does what AppsRegistered does: closes the descriptor it was given
	dir := fakeBundle(t, `eval "exec ${`+EnvStartWatch+`}>&-"; sleep 4; echo running > `+out, true)
	_, done := startLauncher(t, dir)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the program was ended: %v", err)
		}
	case <-time.After(testDeadline + 20*time.Second):
		t.Fatal("the program did not end")
	}
	data, err := os.ReadFile(out)
	if err != nil || strings.TrimSpace(string(data)) != "running" {
		t.Fatalf("the program did not run to its end: %q %v", data, err)
	}
}

// A bundle without start_watch in its build.json (built before the watch) is not watched
func TestStartWatchOnlyForBundlesThatSayso(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	dir := fakeBundle(t, `sleep 4; echo "${`+EnvStartWatch+`:-none}" > `+out, false)
	_, done := startLauncher(t, dir)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the program was ended: %v", err)
		}
	case <-time.After(testDeadline + 20*time.Second):
		t.Fatal("the program did not end")
	}
	data, _ := os.ReadFile(out)
	if strings.TrimSpace(string(data)) != "none" {
		t.Fatalf("a bundle without start_watch got the watch: %q", data)
	}
}

// AppsRegistered closes the descriptor it was given and forgets it
func TestAppsRegistered(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	fd, err := syscall.Dup(int(w.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	t.Setenv(EnvStartWatch, strconv.Itoa(fd))
	AppsRegistered()
	if os.Getenv(EnvStartWatch) != "" {
		t.Error("the variable is still set")
	}
	_ = r.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := r.Read(make([]byte, 1))
	if n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the pipe did not close: %d %v", n, err)
	}
}

// RunStartWatch: 0 when the pipe closes in time, 1 and the program ended otherwise
func TestRunStartWatch(t *testing.T) {
	ended := false
	if got := RunStartWatch(strings.NewReader(""), time.Second, func() error { ended = true; return nil }); got != 0 || ended {
		t.Errorf("closed pipe: %d, ended %v", got, ended)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	if got := RunStartWatch(r, 100*time.Millisecond, func() error { ended = true; return nil }); got != 1 || !ended {
		t.Errorf("open pipe: %d, ended %v", got, ended)
	}
}
