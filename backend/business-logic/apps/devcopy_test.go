package apps

import (
	"errors"
	"strings"
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// devCopyTestDB is a small "production" database: two companies with jobs, users of every kind,
// an AI agent, API tokens, e-mail on, App Build Setup on the CI pipeline
func devCopyTestDB(t *testing.T) (database.Executor, string, string) {
	t.Helper()
	src, base := buildTestDB(t)
	db := src.GetDB()
	sq := database.DBTypeSQLite
	for _, rec := range []interface {
		CreateTableWithDBType(database.Executor, string, database.DBType) error
	}{&gtables.User{}, &gtables.UserMember{}, &gtables.Company{}, &gtables.AIAgent{}, &gtables.SMTPSetup{},
		&gtables.APIToken{}, &gtables.DevelopmentCopy{}} {
		if err := rec.CreateTableWithDBType(db, "", sq); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(rec interface {
		Insert(bool) bool
		TriggerError() error
	}) {
		t.Helper()
		if !rec.Insert(false) {
			t.Fatal(rec.TriggerError())
		}
	}
	g := ftables.DBSource(db, "", sq)
	for _, name := range []string{"north", "south"} {
		if err := (&gtables.JobQueue{}).CreateTableWithDBType(db, name, sq); err != nil {
			t.Fatal(err)
		}
		company := gtables.NewCompany(g)
		company.Name = types.NewText(name)
		insert(company)
		if err := (&gtables.Customer{}).CreateTableWithDBType(db, name, sq); err != nil {
			t.Fatal(err)
		}
		customer := gtables.NewCustomer(ftables.DBSource(db, name, sq))
		customer.No = "C1"
		insert(customer)
		for i, status := range []gtables.JobQueueStatus{gtables.JobQueue_Status.Ready, gtables.JobQueue_Status.Error, gtables.JobQueue_Status.OnHold} {
			job := gtables.NewJobQueue(ftables.DBSource(db, name, sq))
			job.No = types.NewCode(string(rune('A' + i)))
			job.Status = status
			insert(job)
		}
	}
	users := []struct {
		id    string
		kind  gtables.UserKind
		super string // the company of a SUPER membership ("-": none)
	}{
		{"ADMIN", gtables.User_Kind.Person, ""},           // SUPER in all companies
		{"NORTHADMIN", gtables.User_Kind.Person, "north"}, // SUPER in one company
		{"CLERK", gtables.User_Kind.Person, "-"},
		{"SHOP", gtables.User_Kind.APIOnly, "-"},
		{"AGENT", gtables.User_Kind.AIAgent, "-"},
	}
	for _, u := range users {
		user := gtables.NewUser(g)
		user.User_id = types.NewCode(u.id)
		user.Kind = u.kind
		user.Active = true
		insert(user)
		member := gtables.NewUserMember(g)
		member.User_id = types.NewCode(u.id)
		member.Role_id = "READER"
		member.Company = "north"
		if u.super != "-" {
			member.Role_id = "SUPER"
			member.Company = types.NewText(u.super)
		}
		insert(member)
	}
	agent := gtables.NewAIAgent(g)
	agent.User_id = "AGENT"
	agent.Company = "north"
	agent.Active = true
	insert(agent)
	smtp := gtables.NewSMTPSetup(g)
	smtp.Enabled = true
	smtp.Password = types.NewText("enc:v1:production")
	insert(smtp)
	for _, id := range []string{"T1", "T2"} {
		token := gtables.NewAPIToken(g)
		token.Token_id = types.NewCode(id)
		token.User_id = "SHOP"
		token.Company = "north"
		token.Revoked = id == "T2"
		token.Expires_at = types.NewDate(2099, 12, 31)
		insert(token)
	}
	setBuildSetup(t, src, false, false)
	return db, base.ID, base.Version
}

// The safety step on a production copy: jobs on hold, only SUPER users active, tokens revoked,
// AI agents and e-mail off, the local builder; the mark written; again harmless
func TestPrepareDevelopmentCopy(t *testing.T) {
	db, base, version := devCopyTestDB(t)
	sq := database.DBTypeSQLite
	fcodeunits.ClearCurrentContext() // run as the server's start does: no user
	if ok, _ := DevelopmentAllowed(db, sq); ok {
		t.Fatal("the production database is taken for development before the safety step")
	}

	opts := DevCopyOptions{BaseID: base, Version: version, SourceFile: "prod.dump", LoadedBy: "dev"}
	summary, err := PrepareDevelopmentCopy(db, sq, opts)
	if err != nil {
		t.Fatal(err)
	}
	if summary.JobsOnHold != 4 || summary.UsersDeactivated != 3 || summary.SuperUsers != 2 || summary.TokensRevoked != 1 ||
		summary.AIAgentsStopped != 1 || !summary.SMTPDisabled || !summary.LocalBuilder || summary.SourceVersion != version {
		t.Errorf("summary %+v", summary)
	}

	g := ftables.DBSource(db, "", sq)
	for _, name := range []string{"north", "south"} {
		job := gtables.NewJobQueue(ftables.DBSource(db, name, sq))
		job.SetFilter("status", "<>0")
		if !job.IsEmpty() {
			t.Errorf("company %s: a job is not On Hold", name)
		}
	}
	for id, active := range map[string]bool{"ADMIN": true, "NORTHADMIN": true, "CLERK": false, "SHOP": false, "AGENT": false} {
		user := gtables.NewUser(g)
		if !user.Get(types.NewCode(id)) || user.Active != active {
			t.Errorf("user %s active %v, want %v", id, user.Active, active)
		}
		if !active && user.Sessions_valid_from.IsZero() {
			t.Errorf("user %s: sessions not ended", id)
		}
	}
	token := gtables.NewAPIToken(g)
	if !token.Get(types.NewCode("T1")) || !token.Revoked || token.Revoked_by.String() != DevCopyRevokedBy {
		t.Errorf("token %+v", token)
	}
	agent := gtables.NewAIAgent(g)
	if !agent.Get(types.NewCode("AGENT")) || agent.Active || !agent.Dry_run {
		t.Errorf("agent active %v dry run %v", agent.Active, agent.Dry_run)
	}
	smtp := gtables.NewSMTPSetup(g)
	if !smtp.Get(types.NewCode("")) || smtp.Enabled || smtp.Password.String() != "" {
		t.Errorf("smtp enabled %v password %q", smtp.Enabled, smtp.Password.String())
	}
	setup := gtables.NewAppBuildSetup(g)
	if !setup.Get(types.NewCode("")) || setup.Builds_by != gtables.AppBuildSetup_Builds_by.LocalBuilder {
		t.Errorf("builds by %v", setup.Builds_by)
	}
	marker := DevelopmentCopy(db, sq)
	if marker == nil || marker.Source_file.String() != "prod.dump" || marker.Source_version.String() != version ||
		marker.Safety_version != DevCopySafetyVersion || marker.Users_deactivated != 3 || marker.Loaded_at.IsZero() {
		t.Fatalf("marker %+v", marker)
	}
	if ok, reason := DevelopmentAllowed(db, sq); !ok {
		t.Errorf("the prepared copy is refused: %s", reason)
	}

	again, err := PrepareDevelopmentCopy(db, sq, opts)
	if err != nil {
		t.Fatal(err)
	}
	if again.JobsOnHold != 0 || again.UsersDeactivated != 0 || again.TokensRevoked != 0 || again.AIAgentsStopped != 0 || again.SMTPDisabled {
		t.Errorf("second run %+v", again)
	}

	// a normal user switched on again: the copy is no longer taken for development
	clerk := gtables.NewUser(g)
	if !clerk.Get(types.NewCode("CLERK")) {
		t.Fatal("clerk")
	}
	clerk.Active = true
	if !clerk.Modify(false) {
		t.Fatal(clerk.TriggerError())
	}
	if ok, reason := DevelopmentAllowed(db, sq); ok || !strings.Contains(reason, "CLERK") {
		t.Errorf("an active normal user on the copy: %v %q", ok, reason)
	}
}

// A copy of another base version is refused unless allowed; nothing is changed then
func TestPrepareDevelopmentCopyVersion(t *testing.T) {
	db, base, version := devCopyTestDB(t)
	sq := database.DBTypeSQLite
	fcodeunits.ClearCurrentContext()
	opts := DevCopyOptions{BaseID: base, Version: version + ".1", SourceFile: "prod.dump"}
	_, err := PrepareDevelopmentCopy(db, sq, opts)
	var versionErr *DevCopyVersionError
	if !errors.As(err, &versionErr) || versionErr.SourceVersion != version {
		t.Fatalf("another version: %v", err)
	}
	if DevelopmentCopy(db, sq) != nil {
		t.Error("marked although refused")
	}
	user := gtables.NewUser(ftables.DBSource(db, "", sq))
	if !user.Get(types.NewCode("CLERK")) || !user.Active {
		t.Error("a user deactivated although refused")
	}
	opts.AllowVersionMismatch = true
	if _, err := PrepareDevelopmentCopy(db, sq, opts); err != nil {
		t.Fatal(err)
	}
	if DevelopmentCopy(db, sq) == nil {
		t.Error("not marked with the mismatch allowed")
	}
}
