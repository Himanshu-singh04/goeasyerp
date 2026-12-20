package handlers

import (
	"database/sql"
	"testing"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// tokenCheck is the check of a token issued at a time, as the session cache makes it
func tokenCheck(userCheck middleware.UserCheck) func(userID string, issuedAt time.Time) bool {
	return func(userID string, issuedAt time.Time) bool {
		validFrom, ok := userCheck(userID)
		return ok && !issuedAt.Before(validFrom)
	}
}

// A token stays good while its user exists and is active and it is not older than the user's
// Sessions Valid From, which a log out, a deactivation and a password another user sets move
// to now (S22)
func TestUserCheckRevokesTokens(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	sqlite := database.DBTypeSQLite
	if err := (&gtables.User{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	if err := (&gtables.UserMember{}).CreateTableWithDBType(db, "", sqlite); err != nil {
		t.Fatal(err)
	}
	user := func() *gtables.User {
		u := &gtables.User{}
		u.InitWithDBType(db, "", sqlite)
		if !u.Get("KARI") {
			t.Fatal("user KARI not found")
		}
		return u
	}
	kari := &gtables.User{}
	kari.InitWithDBType(db, "", sqlite)
	kari.User_id = types.NewCode("KARI")
	kari.Active = true
	if err := tables.SetPassword(kari, "long-secret-1"); err != nil {
		t.Fatal(err)
	}
	if !kari.Insert(true) {
		t.Fatal(kari.TriggerError())
	}

	check := tokenCheck(NewUserCheck(db, sqlite))
	// a new user accepts no token from before: it would be an earlier user's with the same ID
	if check("KARI", time.Now().Add(-time.Minute)) {
		t.Error("a token from before the user was created was accepted")
	}
	if _, err := db.Exec(`UPDATE "User" SET sessions_valid_from = NULL`); err != nil {
		t.Fatal(err)
	}
	issued := time.Now().Add(-time.Minute).Truncate(time.Second)
	if !check("KARI", issued) {
		t.Fatal("a token of an active user was refused")
	}
	if check("NOBODY", issued) {
		t.Error("a token of a user who does not exist was accepted")
	}

	// log out: every token issued so far is refused, also one of the same second; logging in
	// again at once gives a token that counts from Sessions Valid From
	h := &AuthHandler{db: db, dbType: sqlite}
	h.revokeSessions("KARI")
	if check("KARI", issued) {
		t.Error("a token issued before the log out was accepted")
	}
	if check("KARI", time.Now().Truncate(time.Second)) {
		t.Error("a token of the second of the log out was accepted")
	}
	again := middleware.SessionCheck{At: time.Now(), ValidFrom: sessionsValidFrom(user())}
	if !check("KARI", again.IssueTime().Truncate(time.Second)) {
		t.Error("a token given after the log out was refused")
	}
	h.revokeSessions("KARI") // a second log out at once ends that one too
	if check("KARI", again.IssueTime().Truncate(time.Second)) {
		t.Error("a token given before the second log out was accepted")
	}

	// a password set by another user (here: code without a user) logs the user out everywhere
	u := user()
	u.Sessions_valid_from = types.DateTime{}
	u.Modify(false)
	if err := tables.SetPassword(u, "long-secret-2"); err != nil {
		t.Fatal(err)
	}
	if !u.Modify(true) {
		t.Fatal(u.TriggerError())
	}
	if check("KARI", issued) {
		t.Error("a token issued before an administrator set the password was accepted")
	}

	// deactivated: no token is accepted
	u = user()
	u.Active = false
	if !u.Modify(true) {
		t.Fatal(u.TriggerError())
	}
	if check("KARI", time.Now().Add(time.Minute)) {
		t.Error("a token of a deactivated user was accepted")
	}
}
