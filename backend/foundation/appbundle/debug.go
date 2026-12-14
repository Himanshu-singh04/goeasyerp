package appbundle

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Debugging (the development container): the standard program stays as a supervisor and runs
// the bundle's program under the bundle's debugger (Delve), which VS Code attaches to. A
// program the debugger runs does not replace itself on a switch (Delve cannot follow an exec):
// it ends its debugger, and the supervisor starts again with the newest bundle.
const (
	// EnvDebug: "true" runs a debug build under its debugger (docker-compose.dev.yml only)
	EnvDebug = "GOEASYERP_DEBUG"
	// EnvDebugPort: the debugger's port in the container (default 2345)
	EnvDebugPort = "GOEASYERP_DEBUG_PORT"
	// EnvDebugged: set by the supervisor for the program the debugger runs
	EnvDebugged = "GOEASYERP_DEBUGGED"
)

const defaultDebugPort = "2345"

// debuggerHome: the debugger's own files — the only writable place in the container is /tmp
var debuggerHome = "/tmp/dlv"

// DebugRequested: the server was started for debugging (GOEASYERP_DEBUG=true)
func DebugRequested() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(EnvDebug)), "true")
}

// Debugged: this program runs under the debugger
func Debugged() bool {
	return os.Getenv(EnvDebugged) != ""
}

// HasDebugger: the bundle in dir is a debug build that carries its debugger
func HasDebugger(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, DebuggerName))
	return err == nil && !info.IsDir()
}

// DebugPort: the debugger's port (GOEASYERP_DEBUG_PORT, default 2345)
func DebugPort() string {
	port := strings.TrimSpace(os.Getenv(EnvDebugPort))
	if port == "" {
		return defaultDebugPort
	}
	return port
}

// debuggerArgs: Delve runs the bundle's program headless — VS Code attaches over the port, more
// than one client may attach and leave, and the program runs at once without waiting for one
func debuggerArgs(dir, port string) []string {
	return []string{"exec", filepath.Join(dir, BinaryName),
		"--headless", "--listen=:" + port, "--api-version=2", "--accept-multiclient", "--continue",
		"--wd", dir, "--"}
}

// debuggerEnv: the environment of the debugger and the program it runs — the bundle's (its
// number, the standard program's folder), marked as debugged, the debugger's files under /tmp
func debuggerEnv(env []string, no int, home string) []string {
	env = withEnv(env, EnvBundle, strconv.Itoa(no))
	env = withEnv(env, EnvHome, home)
	env = withEnv(env, EnvDebugged, "1")
	env = withEnv(env, "HOME", debuggerHome)
	env = withEnv(env, "XDG_CONFIG_HOME", filepath.Join(debuggerHome, "config"))
	return withoutEnv(env, EnvListenFD)
}

// telemetryOff: Delve's Go telemetry stays off (its mode file in the debugger's config folder)
func telemetryOff() error {
	dir := filepath.Join(debuggerHome, "config", "go", "telemetry")
	err := os.MkdirAll(dir, 0o700)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "mode"), []byte("off\n"), 0o600)
}

// Supervise runs the bundle's program under its debugger and waits for the debugger to end.
// stopped: the container is stopping (SIGTERM/SIGINT) — otherwise the program switched to a
// newer build, and the caller starts again (Restart). The program listens on its port itself:
// the supervisor holds no socket.
//
// Delve ends on SIGTERM only while no client is attached, and ends with its program only while
// one is: so a program that switches builds tells the supervisor (SIGUSR1) and exits, and the
// supervisor sends the debugger SIGTERM at once (it ends now, or with its program when a client
// is attached), then SIGKILL if it is still there after a moment (its program has exited by
// then). A stop goes the same way, the debugger ending its program.
func Supervise(dir string, no int, home, port string) (stopped bool, err error) {
	err = telemetryOff()
	if err != nil {
		return false, fmt.Errorf("the debugger's files: %w", err)
	}
	cmd := exec.Command(filepath.Join(dir, DebuggerName), append(debuggerArgs(dir, port), os.Args[1:]...)...)
	cmd.Dir = dir
	cmd.Env = withEnv(debuggerEnv(os.Environ(), no, home), EnvSupervisor, strconv.Itoa(os.Getpid()))
	cmd.Stdin = nil
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGUSR1)
	defer signal.Stop(signals)

	err = cmd.Start()
	if err != nil {
		return false, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var ending <-chan time.Time // when the debugger is killed if it has not ended
	for {
		select {
		case sig := <-signals:
			if sig == syscall.SIGUSR1 {
				sig = syscall.SIGTERM // the program switched builds and has exited
			} else {
				stopped = true
			}
			_ = cmd.Process.Signal(sig)
			if ending == nil {
				ending = time.After(debuggerEndWait)
			}
		case <-ending:
			_ = cmd.Process.Kill()
			ending = nil
		case err := <-done:
			if stopped {
				return true, nil
			}
			var exitErr *exec.ExitError
			if err != nil && !errors.As(err, &exitErr) {
				return false, err
			}
			return false, nil
		}
	}
}

// debuggerEndWait: how long the supervisor waits for the debugger to end before it kills it
var debuggerEndWait = 3 * time.Second

// EnvSupervisor: the supervisor's process, for the program the debugger runs
const EnvSupervisor = "GOEASYERP_SUPERVISOR"

// endDebugger: a program under the debugger switches to a newer build by telling the
// supervisor (SIGUSR1) and exiting; the supervisor ends the debugger and starts again
func endDebugger() error {
	supervisor, err := strconv.Atoi(os.Getenv(EnvSupervisor))
	if err != nil || supervisor <= 0 {
		return fmt.Errorf("%s=%q: no supervisor to tell", EnvSupervisor, os.Getenv(EnvSupervisor))
	}
	log.Printf("app builds: telling the supervisor (process %d) — it starts the new build", supervisor)
	err = syscall.Kill(supervisor, syscall.SIGUSR1)
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
