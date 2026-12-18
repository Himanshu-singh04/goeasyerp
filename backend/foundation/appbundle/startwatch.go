package appbundle

import (
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// The start watch: a bundle's program runs its extension apps' code first — their init and
// Register, in the generated installedapps package's init, before main. A program that never
// gets past them (an app that blocks there) would leave the server "starting" for good: it never
// exits, so the launcher never counts another start (CountStart) and never falls back to the
// previous build. So the launcher starts a watch before it executes the bundle: a process of the
// standard program (StartWatchCommand) that reads a pipe whose other end the bundle's program
// holds. The program closes it when main begins (AppsRegistered); when that has not happened
// within StartDeadline — what the builder's check start allows for the same code — the watch
// ends the program (SIGTERM: a Go program without a handler of its own exits, also as process
// 1), the container is started again and the launcher counts the start. The pipe also closes
// when the program ends some other way, and the watch then ends too.

// StartWatchCommand is the standard program's command that runs the watch (cmd/api-server)
const StartWatchCommand = "start-watch"

// StartDeadline: how long a bundle's program may take to register its apps
const StartDeadline = 2 * time.Minute

// EnvStartWatch: set for a bundle's program that is watched — the descriptor of its end of the
// watch's pipe
const EnvStartWatch = "GOEASYERP_START_WATCH_FD"

// startWatch starts the watch of the program about to be executed and returns the descriptor of
// the pipe end the program keeps (it is not closed when the program is executed)
func startWatch(self string) (int, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return -1, err
	}
	defer func() { _ = w.Close() }()
	cmd := exec.Command(self, StartWatchCommand)
	cmd.Stdin = r
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = withoutEnv(os.Environ(), EnvStartWatch)
	err = cmd.Start()
	_ = r.Close()
	if err != nil {
		return -1, err
	}
	// a copy made after the watch started (the watch must not hold it, or it would never see
	// the pipe close), without close-on-exec: the bundle's program inherits it
	fd, err := syscall.Dup(int(w.Fd()))
	if err != nil {
		_ = cmd.Process.Kill()
		return -1, err
	}
	// the watch outlives this process image: nobody waits for it but the program it watches
	_ = cmd.Process.Release()
	return fd, nil
}

// AppsRegistered tells the start watch that this program got past its apps' code (call it first
// thing in main); nothing without a watch
func AppsRegistered() {
	value := os.Getenv(EnvStartWatch)
	if value == "" {
		return
	}
	_ = os.Unsetenv(EnvStartWatch)
	fd, err := strconv.Atoi(value)
	if err == nil && fd > 2 {
		_ = syscall.Close(fd)
	}
}

// RunStartWatch is the watch (StartWatchCommand): it waits for its pipe to close — the program
// got past its apps, or ended — for at most deadline, and otherwise ends the program that
// started it. The exit status: 0 the program got there, 1 it was ended.
func RunStartWatch(stdin io.Reader, deadline time.Duration, end func() error) int {
	closed := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, stdin)
		close(closed)
	}()
	select {
	case <-closed:
		return 0
	case <-time.After(deadline):
	}
	log.Printf("app builds: the program did not register its extension apps within %s (an app's init or Register does not end) — ending it; the start is counted and after %d such starts the previous build runs",
		deadline, MaxStartAttempts)
	err := end()
	if err != nil {
		log.Printf("app builds: ending the program: %v", err)
	}
	return 1
}

// EndParent ends the process that started the watch (RunStartWatch's end)
func EndParent() error {
	return syscall.Kill(os.Getppid(), syscall.SIGTERM)
}
