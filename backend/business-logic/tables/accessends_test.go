package tables

import (
	"database/sql"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Deleting a user or a company ends the roles, tokens and agents that name it — and no other's
// —, so one made later under the same name does not come with them.
func TestAccessEndsWithUserAndCompany(t *testing.T) {
	db, err := sql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	for _, name := range []string{"User", "User_Member", "API_Token", "AI_Agent", "Company", "User_preferences", "User_Personalization", "User_Theme"} {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			t.Fatal(name)
		}
		creator := factory().(interface {
			CreateTableWithDBType(database.Executor, string, database.DBType) error
		})
		if err := creator.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"alpha", "beta"} {
		company := gtables.NewCompany(src)
		company.Name = types.NewText(name)
		must(company.InsertOrError(true))
	}
	for _, id := range []string{"ANNA", "KARI"} {
		user := gtables.NewUser(src)
		user.User_id = types.NewCode(id)
		user.Active = true
		must(user.InsertOrError(true))
		agent := gtables.NewAIAgent(src)
		agent.User_id = user.User_id
		agent.Company = "beta"
		agent.Active = true
		must(agent.InsertOrError(false))
		for _, company := range []string{"alpha", "beta"} {
			member := gtables.NewUserMember(src)
			member.User_id = user.User_id
			member.Role_id = "SALES"
			member.Company = types.NewText(company)
			must(member.InsertOrError(false))
			token := gtables.NewAPIToken(src)
			token.Token_id = types.NewCode(id + company)
			token.User_id = user.User_id
			token.Company = types.NewText(company)
			token.Token_hash = types.NewText("hash of " + id + company)
			token.Expires_at = types.NewDate(2099, 1, 1)
			must(token.InsertOrError(false))
		}
	}
	state := func() (members, tokens, agents int) {
		member := gtables.NewUserMember(src)
		token := gtables.NewAPIToken(src)
		token.SetRange("revoked", false)
		agent := gtables.NewAIAgent(src)
		agent.SetRange("active", true)
		return member.Count(), token.Count(), agent.Count()
	}

	kari := gtables.NewUser(src)
	must(kari.GetOrError("KARI"))
	must(kari.DeleteOrError(true))
	if m, tok, a := state(); m != 2 || tok != 2 || a != 1 {
		t.Errorf("after deleting KARI: %d memberships, %d tokens, %d agents; want ANNA's 2, 2, 1", m, tok, a)
	}
	alpha := gtables.NewCompany(src)
	must(alpha.GetOrError("alpha"))
	must(alpha.DeleteOrError(true))
	if m, tok, a := state(); m != 1 || tok != 1 || a != 1 {
		t.Errorf("after deleting alpha: %d memberships, %d tokens, %d agents; want ANNA's of beta 1, 1, 1", m, tok, a)
	}

	// a user made anew under the old ID: no token from before counts
	kari = gtables.NewUser(src)
	kari.User_id = "KARI"
	kari.Active = true
	must(kari.InsertOrError(true))
	if !kari.Sessions_valid_from.After(types.NewDateTimeFromTime(time.Now().Add(-time.Second))) {
		t.Errorf("Sessions Valid From %s, want from now on", kari.Sessions_valid_from)
	}
}
