package appbundle

import (
	"github.com/hansjlachmann/goeasyerp/backend/foundation/debugbreak"

	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Delve runs the bundle's program headless on the port, several clients, running at once; the
// program gets the bundle's environment, is marked debugged, and Delve's files go under /tmp
func TestDebuggerArgsAndEnv(t *testing.T) {
	args := debuggerArgs("/builds/7", "2345")
	want := []string{"exec", "/builds/7/api-server", "--headless", "--listen=:2345", "--api-version=2",
		"--accept-multiclient", "--continue", "--wd", "/builds/7", "--"}
	if !slices.Equal(args, want) {
		t.Errorf("args %q", args)
	}
	env := debuggerEnv([]string{"PATH=/bin", "HOME=/app", EnvListenFD + "=3", EnvBundle + "=6"}, 7, "/app")
	for _, w := range []string{"PATH=/bin", EnvBundle + "=7", EnvHome + "=/app", EnvDebugged + "=1",
		"HOME=" + debuggerHome, "XDG_CONFIG_HOME=" + filepath.Join(debuggerHome, "config")} {
		if !slices.Contains(env, w) {
			t.Errorf("%q missing in %q", w, env)
		}
	}
	for _, e := range env {
		if strings.HasPrefix(e, EnvListenFD+"=") || e == "HOME=/app" || e == EnvBundle+"=6" {
			t.Errorf("%q left in the environment", e)
		}
	}
}

func TestDebugSwitches(t *testing.T) {
	t.Setenv(EnvDebug, "")
	t.Setenv(EnvDebugPort, "")
	if DebugRequested() || DebugPort() != "2345" {
		t.Errorf("defaults: %v %s", DebugRequested(), DebugPort())
	}
	t.Setenv(EnvDebug, "TRUE")
	t.Setenv(EnvDebugPort, "2400")
	if !DebugRequested() || DebugPort() != "2400" {
		t.Errorf("set: %v %s", DebugRequested(), DebugPort())
	}
	dir := t.TempDir()
	if HasDebugger(dir) {
		t.Error("a bundle without the debugger")
	}
	if err := os.WriteFile(filepath.Join(dir, DebuggerName), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !HasDebugger(dir) {
		t.Error("a debug bundle")
	}
}

// fakeDebugger: a debug bundle whose "debugger" is a shell script — it records its arguments,
// then runs the given commands
func fakeDebugger(t *testing.T, body string) (dir, record string) {
	t.Helper()
	dir = t.TempDir()
	record = filepath.Join(t.TempDir(), "record")
	script := "#!/bin/sh\necho \"$@\" > " + record + ".tmp\necho \"bundle=$" + EnvBundle + " debugged=$" + EnvDebugged + "\" >> " + record + ".tmp\nmv " + record + ".tmp " + record + "\n" + body
	if err := os.WriteFile(filepath.Join(dir, DebuggerName), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, record
}

// The supervisor waits for the debugger: a debugger that ends (the program switched builds)
// means start again; a stop signal is passed on and means stop
func TestSupervise(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	debuggerHome = t.TempDir()

	dir, record := fakeDebugger(t, "exit 0\n")
	stopped, err := Supervise(dir, 7, "/app", "2345")
	if err != nil || stopped {
		t.Fatalf("a debugger that ends: stopped %v, %v", stopped, err)
	}
	data, _ := os.ReadFile(record)
	if !strings.Contains(string(data), "--listen=:2345") || !strings.Contains(string(data), "bundle=7 debugged=1") {
		t.Errorf("the debugger was started with %q", data)
	}
	mode, err := os.ReadFile(filepath.Join(debuggerHome, "config", "go", "telemetry", "mode"))
	if err != nil || strings.TrimSpace(string(mode)) != "off" {
		t.Errorf("telemetry mode %q %v", mode, err)
	}

	dir, record = fakeDebugger(t, "trap 'exit 0' TERM\nwhile true; do sleep 0.1; done\n")
	go func() {
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(record); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	stopped, err = Supervise(dir, 8, "/app", "2345")
	if err != nil || !stopped {
		t.Fatalf("a stopped container: stopped %v, %v", stopped, err)
	}
}

// A program under the debugger switches builds by telling its supervisor (SIGUSR1) and exiting
// — it never replaces itself
func TestRestartUnderTheDebugger(t *testing.T) {
	if os.Getenv("APPBUNDLE_TEST_DEBUGGED_CHILD") == "1" {
		_ = Restart()
		os.Exit(3)
	}
	usr1 := make(chan os.Signal, 1)
	signal.Notify(usr1, syscall.SIGUSR1)
	defer signal.Stop(usr1)
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestartUnderTheDebugger$")
	cmd.Env = append(os.Environ(), "APPBUNDLE_TEST_DEBUGGED_CHILD=1", EnvDebugged+"=1", EnvSupervisor+"="+strconv.Itoa(os.Getpid()))
	if err := cmd.Run(); err != nil {
		t.Fatalf("the program did not exit cleanly: %v", err)
	}
	select {
	case <-usr1:
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not tell its supervisor")
	}
}

// After the program switched builds the debugger gets SIGTERM at once; one that does not end
// (a client attached, a debugger that ignores it) is killed; the supervisor then starts again
func TestSuperviseEndsAStubbornDebugger(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	debuggerHome = t.TempDir()
	old := debuggerEndWait
	debuggerEndWait = 100 * time.Millisecond
	defer func() { debuggerEndWait = old }()
	dir, record := fakeDebugger(t, "trap '' TERM\nkill -USR1 $"+EnvSupervisor+"\nwhile true; do sleep 0.1; done\n")
	start := time.Now()
	stopped, err := Supervise(dir, 9, "/app", "2345")
	if err != nil || stopped {
		t.Fatalf("stopped %v, %v", stopped, err)
	}
	if _, err := os.Stat(record); err != nil {
		t.Error("the debugger did not run")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("ending took %s", time.Since(start))
	}
}

// A debugger that ends on SIGTERM (no client attached: Delve's own case) ends at once, without
// the wait
func TestSuperviseEndsTheDebuggerAtOnce(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	debuggerHome = t.TempDir()
	old := debuggerEndWait
	debuggerEndWait = 10 * time.Second
	defer func() { debuggerEndWait = old }()
	dir, _ := fakeDebugger(t, "trap 'exit 0' TERM\nkill -USR1 $"+EnvSupervisor+"\nwhile true; do sleep 0.1; done\n")
	start := time.Now()
	stopped, err := Supervise(dir, 10, "/app", "2345")
	if err != nil || stopped {
		t.Fatalf("stopped %v, %v", stopped, err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("ending took %s: the debugger waited instead of getting SIGTERM at once", time.Since(start))
	}
}

// The debugged program's variable is the one foundation/debugbreak reads (breakOnError)
func TestDebugbreakReadsTheDebuggedVariable(t *testing.T) {
	if EnvDebugged != debugbreak.EnvDebugged {
		t.Errorf("appbundle %q, debugbreak %q", EnvDebugged, debugbreak.EnvDebugged)
	}
}
