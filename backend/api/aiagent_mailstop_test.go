package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/llm"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// An e-mail whose run row the database refuses does not stop the agent: it is recorded as a
// short Failed run and moved to Failed, and the e-mails after it are worked on; the next batch
// does not meet it again
func TestAIAgentBatchGoesOnAfterAnUnstoredEmail(t *testing.T) {
	model := &scriptedModel{turns: []llm.Response{finishTurn("Read it.")}}
	_, db, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	var table string
	if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE '%AI_Agent_Run'`).Scan(&table); err != nil {
		t.Fatal(err)
	}
	// the database refuses this subject, as PostgreSQL refuses a NUL in a text
	if _, err := db.Exec(`CREATE TRIGGER refuse_poison BEFORE INSERT ON "` + table + `"
		WHEN NEW.subject LIKE '%POISON%' BEGIN SELECT RAISE(ABORT, 'invalid byte sequence'); END`); err != nil {
		t.Fatal(err)
	}
	server.Deliver(t, "INBOX", verifiedEmail("stranger@example.net", "<p@example.net>", "POISON"))
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<g@example.com>", "Order"))

	result, err := engine.Batch(agent)
	if err != nil {
		t.Fatalf("the batch stopped: %v", err)
	}
	if result.Done != 1 || result.Failed != 1 || result.Skipped != 0 || result.Total() != 2 {
		t.Fatalf("result %+v", result)
	}
	if server.Count(t, "INBOX") != 0 || server.Count(t, "GoEasyERP/Failed") != 1 || server.Count(t, "GoEasyERP/Processed") != 1 {
		t.Fatalf("inbox %d, failed %d, processed %d", server.Count(t, "INBOX"), server.Count(t, "GoEasyERP/Failed"), server.Count(t, "GoEasyERP/Processed"))
	}
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	aiAgentRun.SetRange("status", gtables.AIAgentRun_Status.Failed)
	if !aiAgentRun.FindFirst() || aiAgentRun.Subject != "(not stored)" || !strings.Contains(aiAgentRun.Summary.String(), "could not be stored") {
		t.Errorf("failed run %q %q", aiAgentRun.Subject, aiAgentRun.Summary)
	}

	// the next batch numbers on from the highest batch
	server.Deliver(t, "INBOX", verifiedEmail("stranger@example.net", "<n@example.net>", "Hello"))
	if _, err := engine.Batch(agent); err != nil {
		t.Fatal(err)
	}
	aiAgentRun.Reset()
	aiAgentRun.SetRange("message_id", types.Text("<n@example.net>"))
	if !aiAgentRun.FindFirst() || aiAgentRun.Batch_no != 2 {
		t.Errorf("second batch numbered %d", aiAgentRun.Batch_no)
	}
}

// A refused sender's e-mail does not make a genuine e-mail with the same Message-ID be skipped
// as "seen before"; a skipped run keeps no copy of the e-mail
func TestAIAgentBatchRefusedSenderCannotTakeAMessageID(t *testing.T) {
	model := &scriptedModel{turns: []llm.Response{finishTurn("Worked on it.")}}
	_, db, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	server.Deliver(t, "INBOX", verifiedEmail("stranger@example.net", "<order-1@example.com>", "Fake"))
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<order-1@example.com>", "Order"))

	result, err := engine.Batch(agent)
	if err != nil {
		t.Fatal(err)
	}
	if result.Skipped != 1 || result.Done != 1 || result.Moved != 0 || len(model.requests) != 1 {
		t.Fatalf("result %+v, %d model requests", result, len(model.requests))
	}
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	aiAgentRun.SetRange("status", gtables.AIAgentRun_Status.Skipped)
	if !aiAgentRun.FindFirst() || len(aiAgentRun.Source_file) != 0 || aiAgentRun.Source_file_name != "" {
		t.Errorf("the skipped run kept %d bytes as %q", len(aiAgentRun.Source_file), aiAgentRun.Source_file_name)
	}
}

// The cleanup clears every old run, more than one transaction's worth, and leaves new ones
func TestAIAgentRunCleanupInPages(t *testing.T) {
	_, db, _, agent := agentTestServer(t, &scriptedModel{})
	src := ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite)
	const old = 250
	for i := 0; i <= old; i++ {
		aiAgentRun := gtables.NewAIAgentRun(src)
		aiAgentRun.Agent_user_id = agent.User_id
		aiAgentRun.Status = gtables.AIAgentRun_Status.Done
		aiAgentRun.Finished_at = types.MustDateTime("2026-01-01T10:00:00Z")
		if i == old {
			aiAgentRun.Finished_at = types.Now()
		}
		aiAgentRun.Source_file = []byte(fmt.Sprintf("From: a@example.com\r\n\r\n%d", i))
		if !aiAgentRun.Insert(true) {
			t.Fatal(aiAgentRun.TriggerError())
		}
	}
	cleanup := codeunits.NewAIAgentRunCleanup(db, agentTestCompany, database.DBTypeSQLite)
	result, err := cleanup.Run(&gtables.AIAgentRun{})
	if err != nil || !strings.Contains(result.Dialog.Message, fmt.Sprintf("%d runs", old)) {
		t.Fatalf("result %+v, %v", result, err)
	}
	aiAgentRun := gtables.NewAIAgentRun(src)
	kept := 0
	for found := aiAgentRun.FindSet(); found; found = aiAgentRun.Next() {
		if len(aiAgentRun.Source_file) > 0 {
			kept++
		}
	}
	if kept != 1 {
		t.Errorf("%d runs kept their e-mail", kept)
	}
}
