package appbundle

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A bundle whose program does not start is given up after MaxStartAttempts starts in a row:
// marked Failed, the launcher takes the previous build. A start that got to running begins the
// count again.
func TestStartAttempts(t *testing.T) {
	db, src := launchDB(t)
	builds := t.TempDir()
	setup := gtables.GetAppBuildSetup(src)
	setup.Builds_by = gtables.AppBuildSetup_Builds_by.LocalBuilder
	if err := setup.InsertOrError(false); err != nil {
		t.Fatal(err)
	}
	for no := 1; no <= 2; no++ {
		sha := writeBundle(t, builds, no, "1.2.0")
		b := gtables.NewAppBuild(src)
		b.Init()
		b.Entry_no = no
		b.Status = gtables.AppBuild_Status.Succeeded
		b.Base_version = types.NewText("1.2.0")
		b.Binary_sha256 = types.NewText(sha)
		if err := b.InsertOrError(false); err != nil {
			t.Fatal(err)
		}
	}
	decide := func() int {
		t.Helper()
		d, err := Decide(db, database.DBTypeSQLite, builds, "1.2.0", testBaseID)
		if err != nil || d.Bundle == nil {
			t.Fatalf("%v %v", d, err)
		}
		return d.Bundle.No
	}
	count := func(no int) bool {
		t.Helper()
		giveUp, err := CountStart(db, database.DBTypeSQLite, no)
		if err != nil {
			t.Fatal(err)
		}
		return giveUp
	}

	// build 2 starts twice, gets to running, then starts three times without
	for range 2 {
		if count(2) {
			t.Fatal("given up too early")
		}
	}
	if err := MarkStarted(db, database.DBTypeSQLite, 2); err != nil {
		t.Fatal(err)
	}
	for i := range MaxStartAttempts {
		if count(2) {
			t.Fatalf("given up after %d starts since it ran", i+1)
		}
	}
	if !count(2) {
		t.Fatal("not given up after the starts in a row")
	}
	if err := FailStart(db, database.DBTypeSQLite, 2); err != nil {
		t.Fatal(err)
	}
	if no := decide(); no != 1 {
		t.Errorf("after build 2 failed to start the launcher takes build %d, want 1", no)
	}
	b := gtables.NewAppBuild(src)
	if !b.Get(2) || b.Status != gtables.AppBuild_Status.Failed || !strings.Contains(b.Error_message.String(), "did not start") {
		t.Errorf("build 2: %v %q", b.Status, b.Error_message)
	}
}

// The same on PostgreSQL (the launcher's database): the upsert, its placeholders, FailStart
func TestStartAttemptsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("starts_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := sql.Open("postgres", dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		_, _ = admin.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		_ = admin.Close()
	})
	if err := (&gtables.AppBuild{}).CreateTableWithDBType(db, "", database.DBTypePostgres); err != nil {
		t.Fatal(err)
	}
	src := ftables.DBSource(db, "", database.DBTypePostgres)
	b := gtables.NewAppBuild(src)
	b.Init()
	b.Entry_no = 7
	b.Status = gtables.AppBuild_Status.Succeeded
	if err := b.InsertOrError(false); err != nil {
		t.Fatal(err)
	}
	for i := range MaxStartAttempts {
		giveUp, err := CountStart(db, database.DBTypePostgres, 7)
		if err != nil || giveUp {
			t.Fatalf("start %d: %v %v", i+1, giveUp, err)
		}
	}
	if err := MarkStarted(db, database.DBTypePostgres, 7); err != nil {
		t.Fatal(err)
	}
	if giveUp, err := CountStart(db, database.DBTypePostgres, 7); err != nil || giveUp {
		t.Fatalf("after it ran: %v %v", giveUp, err)
	}
	if err := FailStart(db, database.DBTypePostgres, 7); err != nil {
		t.Fatal(err)
	}
	if !b.Get(7) || b.Status != gtables.AppBuild_Status.Failed {
		t.Errorf("build 7: %v", b.Status)
	}
}

// A start counts as good only after the program has run for a while or stopped cleanly: a
// program that crashes soon after it got ready keeps its count, so the launcher gives up on it.
func TestWatchStarted(t *testing.T) {
	db, _ := launchDB(t)
	attempts := func(no int) int {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT attempts FROM "_app_build_start" WHERE build_no = ?`, no).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, no := range []int{3, 4, 5} {
		for range 2 {
			if _, err := CountStart(db, database.DBTypeSQLite, no); err != nil {
				t.Fatal(err)
			}
		}
	}

	// build 3 crashes before StartedAfter: never marked, its count stays
	_ = WatchStarted(db, database.DBTypeSQLite, 3, time.Hour)
	// build 4 runs long enough
	_ = WatchStarted(db, database.DBTypeSQLite, 4, 20*time.Millisecond)
	// build 5 stops cleanly before StartedAfter
	stopped := WatchStarted(db, database.DBTypeSQLite, 5, time.Hour)
	stopped()
	stopped() // twice is harmless

	deadline := time.Now().Add(5 * time.Second)
	for attempts(4) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := attempts(3); n != 2 {
		t.Errorf("build 3 crashed early: attempts %d, want 2", n)
	}
	if n := attempts(4); n != 0 {
		t.Errorf("build 4 ran past the time: attempts %d, want 0", n)
	}
	if n := attempts(5); n != 0 {
		t.Errorf("build 5 stopped cleanly: attempts %d, want 0", n)
	}
	if StartedAfter < time.Minute {
		t.Errorf("StartedAfter %v: a crash on the first requests must still count", StartedAfter)
	}
}
