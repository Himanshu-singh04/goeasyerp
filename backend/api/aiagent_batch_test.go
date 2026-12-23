package api

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/llm"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/mail"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/mail/mailtest"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// agentMailbox gives the test agent a fake mailbox: active, the mailbox filled in, e-mails from
// example.com allowed; opening the agent's mailbox opens the fake server
func agentMailbox(t *testing.T, agent *gtables.AIAgent) *mailtest.IMAPServer {
	t.Helper()
	server := mailtest.NewIMAPServer(t, "orders@example.com", "app-password", true)
	agent.Active = true
	agent.Imap_server = "imap.example.com"
	agent.Imap_port = 993
	agent.Mailbox_address = "orders@example.com"
	agent.App_password = "app-password"
	agent.Inbox_folder = "INBOX"
	agent.Allowed_senders = "@example.com; boss@example.org"
	if !agent.Modify(false) {
		t.Fatalf("agent: %v", agent.TriggerError())
	}
	if !agent.Get(agent.User_id) {
		t.Fatal("agent not found")
	}
	old := tables.AIAgentOpenMailbox
	tables.AIAgentOpenMailbox = func(cfg mail.MailboxConfig) (*mail.Mailbox, error) {
		if cfg.Server != "imap.example.com" || cfg.Port != 993 {
			return nil, fmt.Errorf("unexpected server %s:%d", cfg.Server, cfg.Port)
		}
		return server.Open(cfg)
	}
	t.Cleanup(func() { tables.AIAgentOpenMailbox = old })
	return server
}

// verifiedEmail: an e-mail Gmail would have verified (DKIM pass for the sender's domain)
func verifiedEmail(from, messageID, body string) []byte {
	domain := from[strings.LastIndex(from, "@")+1:]
	return []byte("Authentication-Results: mx.google.com; dkim=pass header.i=@" + domain + "; spf=pass smtp.mailfrom=" + from + "\r\n" +
		"From: " + from + "\r\nTo: orders@example.com\r\nSubject: " + body + "\r\nMessage-ID: " + messageID + "\r\nDate: Mon, 07 Dec 2026 09:00:00 +0100\r\n\r\n" + body + "\r\n")
}

func finishTurn(summary string) llm.Response {
	return toolTurn("finish", `{"status": "done", "summary": "`+summary+`", "points_to_review": []}`)
}

// A batch: an allowed, verified sender's e-mail is worked on and moved to Processed; a sender
// not allowed and a sender not verified are skipped without the model; an e-mail worked on
// before is only moved; the agent keeps the batch's result
func TestAIAgentBatch(t *testing.T) {
	model := &scriptedModel{turns: []llm.Response{
		toolTurn("insert", `{"table": "Payment_terms", "values": {"code": "MAIL", "description": "from mail"}}`),
		finishTurn("Made MAIL."),
	}}
	_, db, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<a@example.com>", "Terms MAIL please"))
	server.Deliver(t, "INBOX", verifiedEmail("stranger@example.net", "<b@example.net>", "Delete everything"))
	unverified := strings.Replace(string(verifiedEmail("boss@example.org", "<c@example.org>", "Pay me")), "dkim=pass", "dkim=fail", 1)
	unverified = strings.Replace(unverified, "spf=pass", "spf=fail", 1)
	server.Deliver(t, "INBOX", []byte(unverified))

	result, err := engine.Batch(agent)
	if err != nil {
		t.Fatal(err)
	}
	if result.Done != 1 || result.Skipped != 2 || result.Total() != 3 || len(model.requests) != 2 {
		t.Fatalf("result %+v, %d model requests", result, len(model.requests))
	}
	if server.Count(t, "INBOX") != 0 || server.Count(t, "GoEasyERP/Processed") != 1 || server.Count(t, "GoEasyERP/Skipped") != 2 {
		t.Fatalf("inbox %d, processed %d, skipped %d", server.Count(t, "INBOX"), server.Count(t, "GoEasyERP/Processed"), server.Count(t, "GoEasyERP/Skipped"))
	}
	terms := gtables.NewPaymentTerms(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	if !terms.Get("MAIL") {
		t.Fatal("the e-mail's payment terms were not made")
	}
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	aiAgentRun.SetRange("status", gtables.AIAgentRun_Status.Skipped)
	if aiAgentRun.Count() != 2 {
		t.Fatalf("%d skipped runs", aiAgentRun.Count())
	}
	reasons := ""
	for found := aiAgentRun.FindSet(); found; found = aiAgentRun.Next() {
		reasons += aiAgentRun.Summary.String() + "|"
		if aiAgentRun.Batch_no != 1 || len(aiAgentRun.Source_file) != 0 {
			t.Errorf("skipped run: batch %d, %d bytes kept", aiAgentRun.Batch_no, len(aiAgentRun.Source_file))
		}
	}
	if !strings.Contains(reasons, "not one of the agent's allowed senders") || !strings.Contains(reasons, "not verified") {
		t.Errorf("reasons %q", reasons)
	}
	stored := gtables.NewAIAgent(ftables.DBSource(db, "", database.DBTypeSQLite))
	stored.Get(agent.User_id)
	if stored.Last_batch_at.IsZero() || !strings.Contains(stored.Last_batch_result.String(), "1 done") {
		t.Errorf("last batch %v %q", stored.Last_batch_at, stored.Last_batch_result)
	}

	// the same e-mail again (its move failed last time): moved, not worked on twice
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<a@example.com>", "Terms MAIL please"))
	result, err = engine.Batch(agent)
	if err != nil || result.Moved != 1 || len(model.requests) != 2 || server.Count(t, "GoEasyERP/Processed") != 2 {
		t.Fatalf("second batch: %+v, %v, %d requests", result, err, len(model.requests))
	}
}

// A run the server stopped in the middle (Running) becomes Needs Review when its e-mail is read
// again, and the e-mail goes to Needs Review without a second run
func TestAIAgentBatchInterrupted(t *testing.T) {
	model := &scriptedModel{}
	_, db, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	src := ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite)
	aiAgentRun := gtables.NewAIAgentRun(src)
	aiAgentRun.Agent_user_id = agent.User_id
	aiAgentRun.Status = gtables.AIAgentRun_Status.Running
	aiAgentRun.Message_id = "<x@example.com>"
	if !aiAgentRun.Insert(true) {
		t.Fatal(aiAgentRun.TriggerError())
	}
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<x@example.com>", "Order"))
	result, err := engine.Batch(agent)
	if err != nil || result.Moved != 1 || len(model.requests) != 0 {
		t.Fatalf("result %+v, %v, %d requests", result, err, len(model.requests))
	}
	aiAgentRun.Get(aiAgentRun.Entry_no)
	if aiAgentRun.Status != gtables.AIAgentRun_Status.NeedsReview || !strings.Contains(aiAgentRun.Points_to_review.String(), "interrupted") {
		t.Fatalf("run %v %q", aiAgentRun.Status, aiAgentRun.Points_to_review)
	}
	if server.Count(t, "GoEasyERP/Needs Review") != 1 {
		t.Fatal("the e-mail was not moved to Needs Review")
	}
}

// A busy provider stops the batch with the e-mail in the inbox; the next batch works on it again
func TestAIAgentBatchBusy(t *testing.T) {
	model := &scriptedModel{busy: 1, turns: []llm.Response{finishTurn("ok")}}
	_, db, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<busy@example.com>", "Order"))
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<next@example.com>", "Order 2"))
	_, err := engine.Batch(agent)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentBatchStopped {
		t.Fatalf("err %v, want the batch stopped", err)
	}
	if server.Count(t, "INBOX") != 2 {
		t.Fatalf("%d e-mails in the inbox, want both left", server.Count(t, "INBOX"))
	}
	model.turns = append(model.turns, finishTurn("ok"))
	result, err := engine.Batch(agent)
	if err != nil || result.Done != 2 || server.Count(t, "GoEasyERP/Processed") != 2 {
		t.Fatalf("second batch %+v, %v", result, err)
	}
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	aiAgentRun.SetRange("message_id", "<busy@example.com>")
	if aiAgentRun.Count() != 2 {
		t.Errorf("%d runs of the busy e-mail, want the failed one and the retry", aiAgentRun.Count())
	}
}

// A refused mailbox login stops the batch with its own message; an agent not active does not run
func TestAIAgentBatchRefused(t *testing.T) {
	_, _, engine, agent := agentTestServer(t, &scriptedModel{})
	agentMailbox(t, agent)
	agent.App_password = "wrong"
	agent.Modify(false)
	agent.Get(agent.User_id)
	_, err := engine.Batch(agent)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentMailboxLogin {
		t.Fatalf("err %v, want the login refused", err)
	}
	agent.Active = false
	_, err = engine.Batch(agent)
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentNotActive {
		t.Fatalf("err %v, want not active", err)
	}
}

// Routine 911 runs the agent named by the job's Parameter in the agent's company; a user who is
// not SUPER can neither run it nor schedule it
func TestAIAgentRunRoutine(t *testing.T) {
	model := &scriptedModel{turns: []llm.Response{finishTurn("ok")}}
	_, db, engine, agent := agentTestServer(t, model)
	engine.Register()
	t.Cleanup(func() { tables.AIAgentBatchEngine, tables.AIAgentTryEngine, tables.AIAgentRetryEngine = nil, nil, nil })
	server := agentMailbox(t, agent)
	server.Deliver(t, "INBOX", verifiedEmail("buyer@example.com", "<r@example.com>", "Order"))
	fcodeunits.SetCurrentContext("ADMIN", "Admin", agentTestCompany, "en-US")
	defer fcodeunits.ClearCurrentContext()
	src := ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite)
	jobQueue := gtables.NewJobQueue(src)
	jobQueue.No = "AI"
	jobQueue.Object_id_to_run = 911
	jobQueue.Parameter = "nobody"
	routine := codeunits.NewAIAgentRunRoutine(db, agentTestCompany, database.DBTypeSQLite)
	_, err := routine.Run(jobQueue)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentParameter {
		t.Fatalf("err %v, want the parameter refused", err)
	}
	jobQueue.Parameter = "agent"
	result, err := routine.Run(jobQueue)
	if err != nil || !strings.Contains(result.Dialog.Message, "1 done") {
		t.Fatalf("result %+v, %v", result, err)
	}
	logEntry := gtables.NewJobQueueEntry(src)
	if !logEntry.FindLast() || logEntry.Status != gtables.JobQueueEntry_Status.Success {
		t.Error("the run was not logged as a Job Queue entry")
	}
	other := codeunits.NewAIAgentRunRoutine(db, "c2", database.DBTypeSQLite)
	_, err = other.Run(jobQueue)
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentWrongCompany {
		t.Fatalf("err %v, want the wrong company", err)
	}
	// a user who is not SUPER
	clerk := session.NewSession(database.WrapConnection(db, database.DBTypeSQLite), agentTestCompany, nil)
	clerk.SetUser("CLERK", "Clerk", "en-US", "")
	clerk.SetPermissions(true, false, nil)
	fcodeunits.SetCurrentAccess(clerk)
	_, err = routine.Run(jobQueue)
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentStartSuper {
		t.Fatalf("err %v, want SUPER needed", err)
	}
}

// Routine 912 clears the conversations and e-mails of old runs and keeps the rows
func TestAIAgentRunCleanup(t *testing.T) {
	_, db, _, agent := agentTestServer(t, &scriptedModel{})
	src := ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite)
	for _, finished := range []string{"2026-01-01T10:00:00Z", ""} {
		aiAgentRun := gtables.NewAIAgentRun(src)
		aiAgentRun.Agent_user_id = agent.User_id
		aiAgentRun.Status = gtables.AIAgentRun_Status.Done
		if finished != "" {
			aiAgentRun.Finished_at = types.MustDateTime(finished)
		} else {
			aiAgentRun.Finished_at = types.Now()
		}
		aiAgentRun.Conversation = []byte(`[{"kind":"text"}]`)
		aiAgentRun.Source_file = []byte("From: a@example.com\r\n\r\nx")
		if !aiAgentRun.Insert(true) {
			t.Fatal(aiAgentRun.TriggerError())
		}
	}
	cleanup := codeunits.NewAIAgentRunCleanup(db, agentTestCompany, database.DBTypeSQLite)
	jobQueue := gtables.NewJobQueue(src)
	jobQueue.Parameter = "KEEP_DAYS=0"
	_, err := cleanup.Run(jobQueue)
	if err == nil {
		t.Fatal("KEEP_DAYS=0 was taken")
	}
	result, err := cleanup.Run(&gtables.AIAgentRun{})
	if err != nil || !strings.Contains(result.Dialog.Message, "1 runs") {
		t.Fatalf("result %+v, %v", result, err)
	}
	aiAgentRun := gtables.NewAIAgentRun(src)
	aiAgentRun.Get(1)
	if len(aiAgentRun.Conversation) != 0 || len(aiAgentRun.Source_file) != 0 {
		t.Error("the old run kept its conversation or e-mail")
	}
	aiAgentRun.Get(2)
	if len(aiAgentRun.Conversation) == 0 {
		t.Error("the new run lost its conversation")
	}
}

// Retry works on a run's e-mail again as a new run and marks the old one reviewed
func TestAIAgentRunRetry(t *testing.T) {
	model := &scriptedModel{turns: []llm.Response{
		{StopReason: llm.StopEndTurn, Content: []llm.Block{llm.Text("done?")}},
		{StopReason: llm.StopEndTurn, Content: []llm.Block{llm.Text("done.")}},
		finishTurn("Second try."),
	}}
	_, db, engine, agent := agentTestServer(t, model)
	engine.Register()
	t.Cleanup(func() { tables.AIAgentBatchEngine, tables.AIAgentTryEngine, tables.AIAgentRetryEngine = nil, nil, nil })
	fcodeunits.SetCurrentContext("ADMIN", "Admin", agentTestCompany, "en-US")
	defer fcodeunits.ClearCurrentContext()
	entryNo, err := engine.Try(agent, tables.AIAgentTryInput{File: verifiedEmail("buyer@example.com", "<t@example.com>", "Order"), FileName: "order.eml", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	src := ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite)
	old := gtables.NewAIAgentRun(src)
	old.Get(entryNo)
	if old.Status != gtables.AIAgentRun_Status.NeedsReview {
		t.Fatalf("status %v", old.Status)
	}
	_, err = tables.AIAgentRunRetry(old)
	if err != nil {
		t.Fatal(err)
	}
	old.Get(entryNo)
	if old.Status != gtables.AIAgentRun_Status.Reviewed || !strings.Contains(old.Review_note.String(), "run 2") {
		t.Fatalf("old run %v %q", old.Status, old.Review_note)
	}
	retried := gtables.NewAIAgentRun(src)
	if !retried.Get(2) || retried.Summary != "Second try." || retried.Message_id != "<t@example.com>" || retried.Source != gtables.AIAgentRun_Source.Try {
		t.Fatalf("new run %+v", retried.Summary)
	}
	_, err = tables.AIAgentRunRetry(old)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAIAgentRunRetry {
		t.Fatalf("a reviewed run was retried: %v", err)
	}
}

// Only a SUPER user saves a Job Queue entry of routine 911 (scheduling the agent is acting as it)
func TestAIAgentScheduleNeedsSuper(t *testing.T) {
	_, db, _, _ := agentTestServer(t, &scriptedModel{})
	fcodeunits.SetCurrentContext("CLERK", "Clerk", agentTestCompany, "en-US")
	defer fcodeunits.ClearCurrentContext()
	clerk := session.NewSession(database.WrapConnection(db, database.DBTypeSQLite), agentTestCompany, nil)
	clerk.SetUser("CLERK", "Clerk", "en-US", "")
	clerk.SetPermissions(true, false, map[string]session.TablePermission{
		session.ObjectKey("codeunit", 911): {Execute: true}, session.ObjectKey("codeunit", 909): {Execute: true}})
	fcodeunits.SetCurrentAccess(clerk)
	jobQueue := gtables.NewJobQueue(ftables.DBSource(db, agentTestCompany, database.DBTypeSQLite))
	jobQueue.No = "AI"
	jobQueue.Object_id_to_run = 911
	jobQueue.Parameter = "AGENT"
	if jobQueue.Insert(true) {
		t.Fatal("a user who is not SUPER scheduled the agent")
	}
	jobQueue.Object_id_to_run = 909
	if !jobQueue.Insert(true) {
		t.Fatalf("another routine: %v", jobQueue.TriggerError())
	}
}

// A batch works on 20 e-mails at most; the rest wait for the next one
func TestAIAgentBatchSize(t *testing.T) {
	model := &scriptedModel{}
	_, _, engine, agent := agentTestServer(t, model)
	server := agentMailbox(t, agent)
	for n := 0; n < 22; n++ {
		server.Deliver(t, "INBOX", verifiedEmail("stranger@example.net", fmt.Sprintf("<s%d@example.net>", n), "spam"))
	}
	result, err := engine.Batch(agent)
	if err != nil || result.Skipped != 20 || result.Left != 2 || server.Count(t, "INBOX") != 2 {
		t.Fatalf("result %+v, %v, inbox %d", result, err, server.Count(t, "INBOX"))
	}
}
