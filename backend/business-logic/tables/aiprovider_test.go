package tables

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/llm"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/secrets"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// fakeAIProvider answers each turn with answer/err and keeps the requests
type fakeAIProvider struct {
	key      string
	requests []llm.Request
	err      error
}

func (f *fakeAIProvider) Turn(_ context.Context, req llm.Request) (llm.Response, llm.Usage, error) {
	f.requests = append(f.requests, req)
	if f.err != nil {
		return llm.Response{}, llm.Usage{}, f.err
	}
	return llm.Response{Model: req.Model, Content: []llm.Block{llm.Text("OK")}, StopReason: llm.StopEndTurn},
		llm.Usage{InputTokens: 12, OutputTokens: 3}, nil
}

func aiProviderTable(t *testing.T) *gtables.AIProvider {
	t.Helper()
	db := newTestDB(t)
	rec := gtables.NewAIProvider(ftables.DBSource(db, "", database.DBTypeSQLite))
	if err := rec.CreateTableWithDBType(db, "", database.DBTypeSQLite); err != nil {
		t.Fatal(err)
	}
	return rec
}

// The API key is stored encrypted and read back by the provider's client; only SUPER users set
// providers up
func TestAIProviderSetup(t *testing.T) {
	defer secrets.SetKeyForTest("test key")()
	rec := aiProviderTable(t)
	rec.Init()
	rec.Code = "ANTHROPIC"
	rec.Api_key = "sk-ant-api03-secret"
	if err := rec.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	if rec.Default_model != "claude-opus-5-5" {
		t.Errorf("default model %q", rec.Default_model)
	}
	var stored string
	if err := rec.GetDB().QueryRow(`SELECT api_key FROM "AI_Provider"`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !secrets.IsEncrypted(stored) || strings.Contains(stored, "secret") {
		t.Errorf("stored key %q", stored)
	}
	if public := ftables.PublicMap(rec); public["api_key"] != ftables.MaskedValue {
		t.Errorf("the API sends the key as %v", public["api_key"])
	}
	if !rec.Get("ANTHROPIC") {
		t.Fatal("get")
	}
	if key, err := rec.PlainApi_key(); err != nil || key != "sk-ant-api03-secret" {
		t.Errorf("plain key %q %v", key, err)
	}

	fcodeunits.SetCurrentAccess(&session.Session{UserID: "CLERK", HasRoles: true})
	t.Cleanup(fcodeunits.ClearCurrentContext)
	rec.Description = "changed by a clerk"
	var appErr *apperrors.AppError
	if err := rec.ModifyOrError(true); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAISuperOnly {
		t.Errorf("a user without SUPER: %v", err)
	}
	if _, err := AIProviderTestConnection(rec); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAISuperOnly {
		t.Errorf("Test Connection without SUPER: %v", err)
	}
	workAsSuper(t, rec.GetDB().(*sql.DB), "ADMIN")
	if err := rec.ModifyOrError(true); err != nil {
		t.Errorf("a SUPER user: %v", err)
	}
}

// Base URL: blank, or an https address of a host the server may connect to
func TestAIProviderBaseURL(t *testing.T) {
	rec := aiProviderTable(t)
	rec.Init()
	for _, ok := range []string{"", "https://gateway.example.com/anthropic/", "https://10.1.2.3:8443"} {
		if err := rec.Validate("base_url", types.Text(ok)); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	if rec.Base_url != "https://10.1.2.3:8443" {
		t.Errorf("stored as %q", rec.Base_url)
	}
	if err := rec.Validate("base_url", types.Text("https://gateway.example.com/x/")); err != nil || rec.Base_url != "https://gateway.example.com/x" {
		t.Errorf("trailing slash: %q %v", rec.Base_url, err)
	}
	var appErr *apperrors.AppError
	for _, bad := range []string{"http://api.example.com", "api.example.com", "https://user:pw@api.example.com", "https://api.example.com/?key=1", "ftp://api.example.com"} {
		if err := rec.Validate("base_url", types.Text(bad)); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIBaseURLHTTPS {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, bad := range []string{"https://127.0.0.1", "https://169.254.169.254/latest", "https://[::1]:8443", "https://0.0.0.0"} {
		if err := rec.Validate("base_url", types.Text(bad)); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIBaseURLNotAllowed {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// Test Connection sends a short request with the Default Model and keeps the outcome; a refused
// key is an error and is kept too
func TestAIProviderTestConnection(t *testing.T) {
	defer secrets.SetKeyForTest("test key")()
	fcodeunits.SetCurrentContext("ADMIN", "Admin", "", "en-US")
	t.Cleanup(fcodeunits.ClearCurrentContext)
	rec := aiProviderTable(t)
	rec.Init()
	rec.Code = "ANTHROPIC"
	if err := rec.InsertOrError(true); err != nil {
		t.Fatal(err)
	}
	var appErr *apperrors.AppError
	if _, err := AIProviderTestConnection(rec); !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIProviderNoAPIKey {
		t.Errorf("without a key: %v", err)
	}

	fake := &fakeAIProvider{}
	saved := NewAIProvider
	NewAIProvider = func(p *gtables.AIProvider) (llm.Provider, error) {
		key, err := p.PlainApi_key()
		fake.key = key
		return fake, err
	}
	t.Cleanup(func() { NewAIProvider = saved })
	rec.Api_key = "sk-ant-api03-secret"
	if err := rec.ModifyOrError(true); err != nil {
		t.Fatal(err)
	}
	result, err := AIProviderTestConnection(rec)
	if err != nil {
		t.Fatal(err)
	}
	if fake.key != "sk-ant-api03-secret" || len(fake.requests) != 1 || fake.requests[0].Model != "claude-opus-5-5" || fake.requests[0].MaxTokens > 100 {
		t.Errorf("request %+v with key %q", fake.requests, fake.key)
	}
	if result.Message != "Connected: claude-opus-5-5 answered (15 tokens)." || !result.Refresh {
		t.Errorf("result %+v", result)
	}
	if !rec.Get("ANTHROPIC") || rec.Last_test_result != types.Text(result.Message) || rec.Last_tested_at.IsZero() {
		t.Errorf("kept %q at %v", rec.Last_test_result, rec.Last_tested_at)
	}

	fake.err = &llm.Error{StatusCode: 401, Message: "invalid x-api-key"}
	_, err = AIProviderTestConnection(rec)
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIProviderTestFailed || strings.Contains(err.Error(), "sk-ant") {
		t.Errorf("refused key: %v", err)
	}
	if !rec.Get("ANTHROPIC") || !strings.HasPrefix(string(rec.Last_test_result), "Failed: the AI service answered 401") {
		t.Errorf("kept %q", rec.Last_test_result)
	}
}
