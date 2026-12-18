package tables

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
)

func TestBeginTransaction(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BeginTransaction(tx); err == nil {
		t.Error("a transaction inside a transaction must be refused")
	}
	if err := SetConsistent(tx, "G_L_Entry", false); err != nil {
		t.Fatal(err)
	}
	if err := Commit(tx); err == nil {
		t.Error("commit with an inconsistent table must be refused")
	}
	// LockTable outside Postgres or outside a transaction does nothing
	LockTable(db, database.DBTypeSQLite, "c", "G_L_Entry")
}

// A table is marked inconsistent only in a transaction: on the database itself no Commit would
// read the mark, and what was written is saved already. Postings ask for one first.
func TestInconsistentOnlyInATransaction(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := SetConsistent(db, "G_L_Entry", false); err == nil {
		t.Error("marked inconsistent outside a transaction")
	}
	if err := SetConsistent(db, "G_L_Entry", true); err != nil {
		t.Errorf("marked consistent outside a transaction: %v", err)
	}
	if err := RequireTransaction(db, "G_L_Entry"); err == nil {
		t.Error("RequireTransaction took the database")
	}
	tx, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := RequireTransaction(tx, "G_L_Entry"); err != nil {
		t.Errorf("RequireTransaction refused a transaction: %v", err)
	}
	if err := SetConsistent(tx, "G_L_Entry", false); err != nil {
		t.Fatal(err)
	}
	if err := Commit(tx); err == nil {
		t.Error("commit with an inconsistent table must be refused")
	}
}

// Without an extension app installed no write is an app's
func TestCalledByAppWithoutApps(t *testing.T) {
	if CalledByApp() {
		t.Error("a write of the base is an app's")
	}
}

// On Postgres LockTable makes a second transaction wait until the first ends (TEST_POSTGRES_DSN)
func TestLockTablePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	LockTable(first, database.DBTypePostgres, "locktest", "G_L_Entry")

	var mu sync.Mutex
	var order []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		second, err := BeginTransaction(db)
		if err != nil {
			t.Error(err)
			return
		}
		LockTable(second, database.DBTypePostgres, "locktest", "G_L_Entry")
		mu.Lock()
		order = append(order, "second")
		mu.Unlock()
		_ = Rollback(second)
	}()
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	order = append(order, "first")
	mu.Unlock()
	_ = Rollback(first)
	<-done
	if len(order) != 2 || order[0] != "first" {
		t.Errorf("the second lock did not wait: %v", order)
	}
}

// A transaction's state is shared within the transaction and dropped when it ends
func TestTransactionState(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	newCounter := func() any { return new(int) }
	tx, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	*TransactionState(tx, "n", newCounter).(*int) += 5
	if got := *TransactionState(tx, "n", newCounter).(*int); got != 5 {
		t.Errorf("shared in the transaction: %d", got)
	}
	if err := Commit(tx); err != nil {
		t.Fatal(err)
	}
	if got := *TransactionState(tx, "n", newCounter).(*int); got != 0 {
		t.Errorf("dropped at commit: %d", got)
	}
	*TransactionState(db, "n", newCounter).(*int) += 1
	if got := *TransactionState(db, "n", newCounter).(*int); got != 0 {
		t.Errorf("outside a transaction nothing is kept: %d", got)
	}
}

// A refused commit returns the registered explanation of the inconsistent table, run while the
// transaction is still open; without one it names the table
func TestCommitExplainsInconsistency(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	tx, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO t VALUES (7)`); err != nil {
		t.Fatal(err)
	}
	if err := SetConsistent(tx, "G_L_Entry", false); err != nil {
		t.Fatal(err)
	}
	OnInconsistent(tx, "G_L_Entry", func() error {
		var n int
		if err := tx.QueryRow(`SELECT n FROM t`).Scan(&n); err != nil {
			return err
		}
		return fmt.Errorf("explained: the transaction wrote %d", n)
	})
	if err := Commit(tx); err == nil || err.Error() != "explained: the transaction wrote 7" {
		t.Errorf("commit: %v", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("rolled back: %d rows (%v)", rows, err)
	}

	tx, err = BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetConsistent(tx, "G_L_Entry", false); err != nil {
		t.Fatal(err)
	}
	if err := Commit(tx); err == nil || !strings.Contains(err.Error(), "G_L_Entry") {
		t.Errorf("without an explanation the table is named: %v", err)
	}
}

// A refused commit is reported to the OnRefusedCommit hooks with its error (after the
// rollback); a commit that goes through is not
func TestOnRefusedCommit(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var reported []error
	refusedMu.Lock()
	before := refusedHooks
	refusedMu.Unlock()
	t.Cleanup(func() {
		refusedMu.Lock()
		refusedHooks = before
		refusedMu.Unlock()
	})
	OnRefusedCommit(func(err error) { reported = append(reported, err) })

	tx, err := BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := Commit(tx); err != nil || len(reported) != 0 {
		t.Fatalf("a consistent commit: %v, reported %v", err, reported)
	}
	tx, err = BeginTransaction(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetConsistent(tx, "G_L_Entry", false); err != nil {
		t.Fatal(err)
	}
	err = Commit(tx)
	if err == nil || len(reported) != 1 || reported[0] != err {
		t.Errorf("refused commit %v, reported %v", err, reported)
	}
}

// A quote in a company name is doubled: the name cannot end the quoted identifier
func TestCompanyTable(t *testing.T) {
	if got := CompanyTable("cronus", "Customer"); got != "cronus$Customer" {
		t.Errorf("%q", got)
	}
	if got := CompanyTable(`x"; DROP TABLE "User`, "Customer"); got != `x""; DROP TABLE ""User$Customer` {
		t.Errorf("%q", got)
	}
}

// appSource is a record source of a type of its own that embeds a base source, as an app's
// would (the test moves the base's package path, so that this package stands for the app)
type appSource struct{ Source }

// A record is opened only from a source of the base's types once an app is installed (S68):
// a type of an app's own — also one embedding a base source — is refused
func TestCheckSourceRefusesAppTypes(t *testing.T) {
	extensions.Install("check-source-test", func() {})
	checkSourcesInTests = true
	savedPrefix := basePrefix
	defer func() { checkSourcesInTests = false; basePrefix = savedPrefix }()
	base := DBSource(nil, "main", "sqlite")
	CheckSource(base, "Customer") // a base type: passes

	// the test package stands for an app: only types below another path count as the base's
	basePrefix = "example.com/not-this-module/"
	defer func() {
		err, _ := recover().(*apperrors.AppError)
		if err == nil || err.Code != apperrors.ErrRecordSourceApp {
			t.Fatalf("an app's record source is not refused: %v", err)
		}
	}()
	CheckSource(appSource{base}, "Customer")
}
