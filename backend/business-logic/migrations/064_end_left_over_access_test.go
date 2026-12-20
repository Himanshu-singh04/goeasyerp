package migrations

import (
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	fmigrations "github.com/hansjlachmann/goeasyerp/backend/foundation/migrations"
)

// leftOverDBs: SQLite, and a schema of its own on PostgreSQL with TEST_POSTGRES_DSN
func leftOverDBs(t *testing.T) map[database.DBType]*sql.DB {
	t.Helper()
	open := func(driver, dsn string) *sql.DB {
		db, err := sql.Open(driver, dsn)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	dbs := map[database.DBType]*sql.DB{database.DBTypeSQLite: open("sqlite3", ":memory:")}
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		return dbs
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("migration064_test_%d", rand.New(rand.NewSource(time.Now().UnixNano())).Int63())
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		_ = admin.Close()
	})
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dbs[database.DBTypePostgres] = open("postgres", dsn+sep+"search_path="+schema)
	return dbs
}

// What is left over from deleted users and companies ends; everything of existing ones stays,
// whatever the letter case of the names.
func TestEndLeftOverAccess(t *testing.T) {
	for dbType, db := range leftOverDBs(t) {
		t.Run(string(dbType), func(t *testing.T) {
			exec := func(query string) {
				t.Helper()
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			up := func() {
				t.Helper()
				tx, err := db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				ctx := &fmigrations.Context{DB: db, DBType: dbType}
				ctx.SetTx(tx)
				if err := (&Migration064EndLeftOverAccess{}).Up(ctx); err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			list := func(query string) string {
				t.Helper()
				rows, err := db.Query(query)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = rows.Close() }()
				var all []string
				for rows.Next() {
					var s string
					if err := rows.Scan(&s); err != nil {
						t.Fatal(err)
					}
					all = append(all, s)
				}
				return strings.Join(all, " ")
			}
			up() // a new database without the tables
			exec(`CREATE TABLE "User" (user_id VARCHAR(50) PRIMARY KEY)`)
			exec(`CREATE TABLE "Company" (name VARCHAR(50) PRIMARY KEY)`)
			exec(`CREATE TABLE "User_Member" (user_id VARCHAR(50), role_id VARCHAR(20), company VARCHAR(100), PRIMARY KEY (user_id, role_id, company))`)
			exec(`CREATE TABLE "API_Token" (token_id VARCHAR(20) PRIMARY KEY, user_id VARCHAR(50), company VARCHAR(50), revoked BOOLEAN, revoked_at TIMESTAMP, revoked_by VARCHAR(50))`)
			exec(`CREATE TABLE "AI_Agent" (user_id VARCHAR(50) PRIMARY KEY, company VARCHAR(50), active BOOLEAN)`)
			exec(`INSERT INTO "User_Member" VALUES ('ANNA', 'SUPER', ''), ('ANNA', 'SALES', 'Main AÅ'), ('ANNA', 'STOCK', 'MAIN aÅ'), ('ANNA', 'SALES', 'old'), ('GONE', 'SUPER', ''), ('GONE', 'SALES', 'Main AÅ')`)
			exec(`INSERT INTO "API_Token" (token_id, user_id, company, revoked) VALUES ('T1', 'ANNA', 'Main AÅ', FALSE), ('T2', 'ANNA', 'old', FALSE), ('T3', 'GONE', 'Main AÅ', NULL)`)
			exec(`INSERT INTO "AI_Agent" VALUES ('ANNA', 'Main AÅ', TRUE), ('GONE', 'Main AÅ', TRUE)`)

			up() // no user and no company yet: nothing is taken for left over
			if got := list(`SELECT user_id FROM "User_Member"`); strings.Count(got, " ") != 5 {
				t.Fatalf("without users: %s", got)
			}
			exec(`INSERT INTO "User" VALUES ('ANNA')`)
			exec(`INSERT INTO "Company" VALUES ('Main AÅ')`)
			up()
			up() // again: nothing more to do
			if got := list(`SELECT user_id || ':' || role_id FROM "User_Member" ORDER BY role_id`); got != "ANNA:SALES ANNA:STOCK ANNA:SUPER" {
				t.Errorf("memberships: %s", got)
			}
			if got := list(`SELECT token_id FROM "API_Token" WHERE revoked = TRUE AND revoked_at IS NOT NULL AND revoked_by = 'UPGRADE' ORDER BY token_id`); got != "T2 T3" {
				t.Errorf("revoked tokens: %s", got)
			}
			if got := list(`SELECT user_id FROM "AI_Agent" WHERE active = TRUE`); got != "ANNA" {
				t.Errorf("active agents: %s", got)
			}
		})
	}
}
