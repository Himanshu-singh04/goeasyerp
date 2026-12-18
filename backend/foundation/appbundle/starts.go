package appbundle

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
)

// Start attempts: a bundle whose program never starts (it stops while it starts — an app that
// panics in its init or Register, from a date on) would be started again with every restart of
// the container, and the server would never answer again. The launcher counts each start of a
// bundle (CountStart) and the program resets the count once it has run for StartedAfter or
// stops cleanly (WatchStarted → MarkStarted) — a program that crashes soon after it got ready
// is counted like one that never got there; a bundle
// that did not start MaxStartAttempts times in a row is marked Failed in App Build, and the
// launcher takes the previous successful build — or, without one, waits in maintenance.

// MaxStartAttempts: the starts of a bundle in a row that never got to running, before the
// launcher gives up on it
const MaxStartAttempts = 3

// startTable keeps the starts of each build. The launcher runs before the table sync and the
// migrations (the program it starts does them), so it makes the table itself.
const startTable = `CREATE TABLE IF NOT EXISTS "_app_build_start" (build_no INTEGER PRIMARY KEY, attempts INTEGER NOT NULL DEFAULT 0)`

// rebind turns ? placeholders into $1, $2 … on PostgreSQL
func rebind(dbType database.DBType, query string) string {
	if dbType != database.DBTypePostgres {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// CountStart records a start of build no and reports whether it has had MaxStartAttempts
// starts in a row already that never got to running (the launcher then gives up on it)
func CountStart(db *sql.DB, dbType database.DBType, no int) (giveUp bool, err error) {
	_, err = db.Exec(startTable)
	if err != nil {
		return false, err
	}
	var attempts int
	err = db.QueryRow(rebind(dbType, `INSERT INTO "_app_build_start" (build_no, attempts) VALUES (?, 1)
		ON CONFLICT (build_no) DO UPDATE SET attempts = "_app_build_start".attempts + 1 RETURNING attempts`), no).Scan(&attempts)
	if err != nil {
		return false, err
	}
	return attempts > MaxStartAttempts, nil
}

// MarkStarted: the program of build no runs — its starts begin again at 0
func MarkStarted(db *sql.DB, dbType database.DBType, no int) error {
	_, err := db.Exec(startTable)
	if err != nil {
		return err
	}
	_, err = db.Exec(rebind(dbType, `UPDATE "_app_build_start" SET attempts = 0 WHERE build_no = ?`), no)
	return err
}

// StartedAfter: how long the program of a bundle runs before its start counts as good. A
// crash before that (an app that fails on its first requests, a job that panics at once) is
// counted as a failed start, so a build that keeps crashing is given up on too.
const StartedAfter = 5 * time.Minute

// WatchStarted resets the start count of build no once its program has run for after. The
// function it returns is for a clean stop (a signal, a switch to another build): a program that
// stops cleanly did not crash, so the count is reset then too — at once, the timer stopped.
func WatchStarted(db *sql.DB, dbType database.DBType, no int, after time.Duration) (stopped func()) {
	var once sync.Once
	mark := func() {
		once.Do(func() {
			err := MarkStarted(db, dbType, no)
			if err != nil {
				log.Printf("app builds: marking build %d started: %v", no, err)
			}
		})
	}
	timer := time.AfterFunc(after, mark)
	return func() {
		timer.Stop()
		mark()
	}
}

// FailStart marks build no Failed in App Build: its program did not start, so it is not
// started again (Latest takes the previous successful build). The message says only that —
// the program's own output is in the server's log.
func FailStart(db *sql.DB, dbType database.DBType, no int) error {
	message := fmt.Sprintf("The program of this build did not start (%d attempts): see the server's log. The previous build is used.", MaxStartAttempts)
	_, err := db.Exec(rebind(dbType, `UPDATE "App_Build" SET status = ?, error_message = ? WHERE entry_no = ?`), statusFailed, message, no)
	return err
}
