package database

import (
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLockTimeoutSetting(t *testing.T) {
	c := DefaultPostgresConfig()
	t.Setenv("DB_LOCK_TIMEOUT", "")
	if s := c.serverConnectionString(); !strings.HasSuffix(s, " lock_timeout=60000") {
		t.Errorf("default: %s", s)
	}
	t.Setenv("DB_LOCK_TIMEOUT", "0")
	if s := c.serverConnectionString(); !strings.HasSuffix(s, " lock_timeout=0") {
		t.Errorf("0: %s", s)
	}
	t.Setenv("DB_LOCK_TIMEOUT", "-5")
	if LockTimeoutFromEnv() != DefaultLockTimeout {
		t.Error("a negative value is taken")
	}
}

// A statement waiting for a row another transaction holds fails after the lock timeout and is
// recognised as such
func TestLockTimeoutPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	db, err := sql.Open("postgres", dsn+"&lock_timeout=300")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE IF EXISTS lock_timeout_test; CREATE TABLE lock_timeout_test (id int primary key, n int); INSERT INTO lock_timeout_test VALUES (1, 0)`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.Exec(`DROP TABLE lock_timeout_test`) }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE lock_timeout_test SET n = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = db.Exec(`UPDATE lock_timeout_test SET n = 2 WHERE id = 1`)
	if !IsLockTimeout(err) || time.Since(start) > 5*time.Second {
		t.Errorf("waited %v: %v", time.Since(start), err)
	}
}
