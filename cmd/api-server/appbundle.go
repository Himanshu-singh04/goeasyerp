package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/appbundle"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
)

// The installation's own builds of the extension apps (App Build Setup: Builds By = Local
// Builder; APP_BUILDS_DIR: the builds volume shared with the builder): the standard program
// starts the newest bundle built for its version (launchAppBundle), waits in maintenance while
// the apps of a new version are built, and a running server starts a newer bundle as soon as it
// is built (watchAppBuilds).

// launchAppBundle runs before anything else: it replaces this process with the bundle when
// there is one, or waits in maintenance until there is; it returns when the standard program
// is to run
func launchAppBundle(starting *appbundle.Starting) *appbundle.Starting {
	buildsDir := os.Getenv(appbundle.EnvBuildsDir)
	if buildsDir == "" || appbundle.Current() != 0 {
		return starting
	}
	config, ok := database.ServerConfigFromEnv()
	if !ok {
		return starting
	}
	db, err := sql.Open("postgres", config.ConnectionString())
	if err != nil {
		log.Printf("app builds: %v", err)
		return starting
	}
	defer func() { _ = db.Close() }()
	err = db.Ping()
	if err != nil {
		log.Printf("app builds: %v", err)
		return starting
	}
	base, err := fapps.LoadBase()
	if err != nil {
		log.Printf("app builds: %v", err)
		return starting
	}
	home, err := os.Getwd()
	if err != nil {
		log.Printf("app builds: %v", err)
		return starting
	}
	d, err := appbundle.Decide(db, database.DBTypePostgres, buildsDir, base.Version, base.ID)
	if err != nil {
		log.Printf("app builds: %v", err)
		return starting
	}
	if d.Reason != "" {
		log.Printf("app builds: %s", d.Reason)
	}
	if d.Maintenance {
		log.Printf("app builds: the extension apps are not built for version %s yet — requesting their build and waiting in maintenance", base.Version)
		// the builder may need a table it did not read before this version
		err = database.GrantBuilder(db)
		if err != nil {
			log.Printf("app builds: database rights of the app builder: %v", err)
		}
		leaveOut := blapps.LeaveOut()
		if len(leaveOut) > 0 {
			log.Printf("app builds: %s — the build leaves out %s", blapps.EnvLeaveOut, strings.Join(leaveOut, ", "))
		}
		build, err := blapps.RequestUpgradeBuild(db, database.DBTypePostgres, leaveOut)
		if err != nil {
			log.Printf("app builds: requesting the build: %v", err)
		} else if build != nil {
			log.Printf("app builds: build %d requested", build.Entry_no)
		}
		ln, err := appbundle.Listen(starting, ":"+getEnv("PORT", "8080"))
		if err != nil {
			log.Fatalf("app builds: maintenance: %v", err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		d, err = appbundle.ServeMaintenance(ctx, db, ln, buildsDir, base.Version, base.ID, 10*time.Second)
		stop()
		if err != nil {
			log.Printf("app builds: maintenance stopped: %v", err)
			os.Exit(0)
		}
		// maintenance handed its socket over: the notice "starting" answers on it from here on
		starting = appbundle.ServeStarting()
	}
	if d.Bundle == nil {
		return starting
	}
	// a bundle whose program did not start several times in a row: marked Failed, and the
	// launcher starts again on the previous successful build (or maintenance without one)
	giveUp, err := appbundle.CountStart(db, database.DBTypePostgres, d.Bundle.No)
	if err != nil {
		log.Printf("app builds: counting the start of build %d: %v", d.Bundle.No, err)
	}
	if giveUp {
		log.Printf("app builds: build %d did not start %d times in a row — marked Failed, starting again on the previous build", d.Bundle.No, appbundle.MaxStartAttempts)
		err = appbundle.FailStart(db, database.DBTypePostgres, d.Bundle.No)
		if err != nil {
			log.Fatalf("app builds: marking build %d Failed: %v", d.Bundle.No, err)
		}
		_ = db.Close()
		err = starting.HandOver()
		if err != nil {
			log.Printf("app builds: handing the socket over: %v", err)
		}
		err = appbundle.Restart()
		log.Fatalf("app builds: restarting: %v", err)
	}
	if debugBundle(db, d.Dir) {
		_ = db.Close() // the supervisor needs no database
		superviseDebugger(starting, d, home)
		return nil
	}
	log.Printf("app builds: starting %s", d)
	err = starting.HandOver()
	if err != nil {
		log.Printf("app builds: handing the socket over: %v", err)
	}
	err = appbundle.Exec(d.Dir, d.Bundle.No, home)
	log.Fatalf("app builds: starting build %d: %v", d.Bundle.No, err)
	return nil
}

// watchAppBuilds checks every 30 s — every 2 s on a server started for development (F5 in VS Code
// waits for the switch) — for a newer bundle of this version; when there is a verified one it
// signals switchTo (once)
func watchAppBuilds(db *sql.DB, switchTo chan<- struct{}) {
	buildsDir := os.Getenv(appbundle.EnvBuildsDir)
	if buildsDir == "" {
		return
	}
	base, err := fapps.LoadBase()
	if err != nil {
		log.Printf("app builds: %v", err)
		return
	}
	current := appbundle.Current()
	interval := 30 * time.Second
	if blapps.DevelopmentRequested() {
		interval = 2 * time.Second
	}
	for range time.Tick(interval) {
		local, err := appbundle.LocalBuilder(db, database.DBTypePostgres)
		if err != nil || !local {
			continue
		}
		b, err := appbundle.Latest(db, database.DBTypePostgres, base.Version)
		if err != nil || b == nil || b.No == current {
			continue
		}
		err = appbundle.Verify(appbundle.Dir(buildsDir, b.No), base.Version, b.SHA256)
		if err != nil {
			log.Printf("app builds: build %d: %v", b.No, err)
			continue
		}
		log.Printf("app builds: build %d is ready — restarting with it", b.No)
		switchTo <- struct{}{}
		return
	}
}

// debugBundle: the bundle runs under its debugger — the server was started for debugging
// (GOEASYERP_DEBUG=true) and for development, the database is one development may use (no
// production data, or a prepared production copy) and the bundle is a debug build
func debugBundle(db *sql.DB, dir string) bool {
	// a normal build (the publish did not ask for a debug build): started as it is
	if !appbundle.HasDebugger(dir) {
		return false
	}
	if !appbundle.DebugRequested() {
		log.Printf("app builds: a debug build, but %s is not true — started without the debugger", appbundle.EnvDebug)
		return false
	}
	if !blapps.DevelopmentRequested() {
		log.Printf("app builds: %s=true without the development endpoint — not debugging", appbundle.EnvDebug)
		return false
	}
	ok, reason := blapps.DevelopmentAllowed(db, database.DBTypePostgres)
	if !ok {
		log.Printf("app builds: not debugging: %s", reason)
		return false
	}
	return true
}

// superviseDebugger: the standard program stays as the supervisor of the debugger, which runs
// the bundle's program; when the program switches to a newer build it ends its debugger, and the
// supervisor starts again (Restart) with the newest bundle — or stops with the container
func superviseDebugger(starting *appbundle.Starting, d appbundle.Decision, home string) {
	// the program listens itself: the starting notice gives the port up
	ln, err := starting.Take()
	if err != nil {
		log.Printf("app builds: the starting notice: %v", err)
	}
	if ln != nil {
		_ = ln.Close()
	}
	port := appbundle.DebugPort()
	log.Printf("app builds: starting %s under the debugger (port %s — VS Code attaches there)", d, port)
	stopped, err := appbundle.Supervise(d.Dir, d.Bundle.No, home, port)
	if err != nil {
		log.Fatalf("app builds: the debugger: %v", err)
	}
	if stopped {
		os.Exit(0)
	}
	log.Printf("app builds: the debugger ended — starting the newest build")
	err = appbundle.Restart()
	log.Fatalf("app builds: restarting: %v", err)
}
