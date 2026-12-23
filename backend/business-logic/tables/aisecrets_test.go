package tables

import (
	"errors"
	"testing"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/secrets"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A stored API key belongs to the address it was entered for: changing the Base URL without a
// new key clears it, so Test Connection never sends it to another host
func TestAIProviderKeyStaysWithItsHost(t *testing.T) {
	defer secrets.SetKeyForTest("test key")()
	rec := aiProviderTable(t)
	rec.Init()
	rec.Code = "ANTHROPIC"
	rec.Api_key = "sk-ant-api03-secret"
	if err := rec.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		t.Helper()
		if !rec.Get("ANTHROPIC") {
			t.Fatal("get")
		}
		key, err := rec.PlainApi_key()
		if err != nil {
			t.Fatal(err)
		}
		return key
	}

	// another field: the key stays
	stored()
	rec.Description = "the main provider"
	if err := rec.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if key := stored(); key != "sk-ant-api03-secret" {
		t.Fatalf("a description change cleared the key: %q", key)
	}

	// the Base URL alone: the key is cleared, and Test Connection has no key to send
	if err := rec.Validate("base_url", types.Text("https://gateway.example.com")); err != nil {
		t.Fatal(err)
	}
	if err := rec.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if key := stored(); key != "" {
		t.Fatalf("the key went with the new Base URL: %q", key)
	}
	var appErr *apperrors.AppError
	if _, err := NewAIProvider(rec); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIProviderNoAPIKey {
		t.Errorf("the client after the change: %v", err)
	}

	// a new key, then: kept
	rec.Api_key = "sk-ant-api03-new"
	if err := rec.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if key := stored(); key != "sk-ant-api03-new" {
		t.Fatalf("new key %q", key)
	}

	// the Base URL and a new key in one change: the new key stays
	if err := rec.Validate("base_url", types.Text("")); err != nil {
		t.Fatal(err)
	}
	rec.Api_key = "sk-ant-api03-third"
	if err := rec.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if key := stored(); key != "sk-ant-api03-third" || rec.Base_url != "" {
		t.Fatalf("key %q, base URL %q", key, rec.Base_url)
	}
}

// A stored app password belongs to the mailbox it was entered for: changing the IMAP server,
// port or mailbox address without a new password clears it, so Test Mailbox never logs in to
// another host with it; an active agent keeps its mailbox until it is switched off
func TestAIAgentPasswordStaysWithItsMailbox(t *testing.T) {
	defer secrets.SetKeyForTest("test key")()
	src := aiAgentSetup(t)
	agent := gtables.NewAIAgent(src)
	agent.Init()
	if err := agent.Validate("user_id", types.NewCode("SALESBOT")); err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]any{"provider_code": types.NewCode("ANTHROPIC"), "company": types.Text("c1"),
		"imap_server": types.Text("imap.example.com")} {
		if err := agent.Validate(field, value); err != nil {
			t.Fatal(field, err)
		}
	}
	agent.Mailbox_address = "orders@example.com"
	agent.App_password = "app password"
	if err := agent.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		t.Helper()
		if !agent.Get(types.NewCode("SALESBOT")) {
			t.Fatal("get")
		}
		password, err := agent.PlainApp_password()
		if err != nil {
			t.Fatal(err)
		}
		return password
	}
	setPassword := func() {
		t.Helper()
		stored()
		agent.App_password = "app password"
		if err := agent.ModifyOrError(true); err != nil {
			t.Fatal(err)
		}
	}

	stored()
	agent.Inbox_folder = "Orders"
	if err := agent.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if password := stored(); password != "app password" {
		t.Fatalf("an inbox change cleared the password: %q", password)
	}

	for _, change := range []struct {
		field string
		value any
	}{
		{"imap_server", types.Text("imap.attacker.example")},
		{"imap_port", 1993},
		{"mailbox_address", types.Text("other@example.com")},
	} {
		setPassword()
		if err := agent.Validate(change.field, change.value); err != nil {
			t.Fatal(change.field, err)
		}
		if err := agent.ModifyOrError(true); err != nil {
			t.Fatal(change.field, err)
		}
		if password := stored(); password != "" {
			t.Errorf("%s changed: the password stayed", change.field)
		}
	}

	// the server and a new password in one change: the new password stays
	stored()
	if err := agent.Validate("imap_server", types.Text("imap.example.com")); err != nil {
		t.Fatal(err)
	}
	agent.App_password = "new password"
	if err := agent.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	if password := stored(); password != "new password" {
		t.Errorf("new password %q", password)
	}

	// an active agent: moving its mailbox without the password is refused, the password stays
	agentSkill := gtables.NewAIAgentSkill(src)
	agentSkill.Init()
	agentSkill.Agent_user_id = "SALESBOT"
	agentSkill.Skill_code = "SALES-ORDER"
	if err := agentSkill.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	stored()
	if err := agent.Validate("active", true); err != nil {
		t.Fatal(err)
	}
	if err := agent.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	stored()
	if err := agent.Validate("imap_server", types.Text("imap.attacker.example")); err != nil {
		t.Fatal(err)
	}
	wantAppError(t, agent.ModifyOrError(true), apperrors.ErrAIAgentActiveNeeds)
	if password := stored(); password != "new password" || agent.Imap_server != "imap.example.com" {
		t.Errorf("after the refusal: password %q, server %q", password, agent.Imap_server)
	}
}
