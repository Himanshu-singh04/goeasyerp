package aiagent

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/mail"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// batchSize: the e-mails one batch works on at most (oldest first)
const batchSize = 20

// maxEmailSize: a larger e-mail is skipped unread
const maxEmailSize = 25 << 20

// The folders below the agent's prefix, one per outcome
const (
	folderProcessed   = "Processed"
	folderNeedsReview = "Needs Review"
	folderFailed      = "Failed"
	folderSkipped     = "Skipped"
)

// busyText marks a run that failed because the provider was busy (its e-mail stays in the inbox
// and is tried once more by the next batch)
const busyText = "the AI provider is busy"

// runOutcome is how a run ended, for the batch
type runOutcome struct {
	entryNo int
	status  gtables.AIAgentRunStatus
	busy    bool
}

// errBatchStop ends a batch early: the e-mail stays in the inbox
type errBatchStop struct{ reason string }

func (e errBatchStop) Error() string { return e.reason }

// errRunNotStored: the run row of an e-mail could not be written (insertRun) — nothing of the
// e-mail was worked on
type errRunNotStored struct{ err error }

func (e errRunNotStored) Error() string { return e.err.Error() }
func (e errRunNotStored) Unwrap() error { return e.err }

// batchLocks: the agents with a batch running in this server
var batchLocks sync.Map

// Batch reads the agent's inbox and works on up to batchSize e-mails, oldest first: each one
// becomes a run (or is skipped) and is moved to the folder of its outcome. One batch per agent
// at a time; a second start does nothing. An error (the mailbox, the provider, the day's
// limit) stops the batch — the runs done stay, the e-mails left wait for the next batch.
func (e *Engine) Batch(agent *gtables.AIAgent) (tables.AIAgentBatchResult, error) {
	var result tables.AIAgentBatchResult
	agentID := agent.User_id.String()
	unlock, locked := e.lockAgent(agentID)
	if !locked {
		result.AlreadyRunning = true
		return result, nil
	}
	defer unlock()
	if !agent.Active {
		return result, apperrors.AIAgentNotActive(agentID)
	}
	_, err := tables.AIAgentCheckRun(agent)
	if err != nil {
		securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentRefused, UserID: agentID, Company: agent.Company.String(), Details: err.Error()})
		e.writeBatchResult(agent, err.Error())
		return result, err
	}
	mailbox, err := tables.AIAgentOpenAgentMailbox(agent)
	if err != nil {
		e.writeBatchResult(agent, err.Error())
		return result, err
	}
	defer func() { _ = mailbox.Close() }()
	messages, err := mailbox.Messages(batchSize)
	if err != nil {
		err = apperrors.AIAgentMailboxFailed(agentID, err.Error())
		e.writeBatchResult(agent, err.Error())
		return result, err
	}
	batchNo := e.nextBatchNo(agent)
	prefix := tables.AIAgentFolderPrefix(agent)
	var stopErr error
	result.Left = max(0, mailbox.Count()-len(messages))
	for i, message := range messages {
		if !e.agentStillActive(agent) {
			result.Left = max(0, mailbox.Count()-i)
			stopErr = apperrors.AIAgentNotActive(agentID)
			break
		}
		counted := result
		folder, err := e.handleEmail(agent, mailbox, message, batchNo, &result)
		var notStored errRunNotStored
		if errors.As(err, &notStored) {
			result = counted
			folder, err = e.runNotStored(agent, message, batchNo, notStored, &result)
		}
		var stop errBatchStop
		if errors.As(err, &stop) {
			result.Left = max(0, mailbox.Count()-i)
			stopErr = apperrors.AIAgentBatchStopped(agentID, stop.reason)
			break
		}
		if err != nil {
			result.Left = max(0, mailbox.Count()-i)
			stopErr = err
			break
		}
		if folder == "" {
			continue
		}
		err = mailbox.Move(message.UID, prefix, folder)
		if err != nil {
			result.Left = max(0, mailbox.Count()-i)
			stopErr = apperrors.AIAgentMailboxFailed(agentID, err.Error())
			break
		}
	}
	text := tables.AIAgentBatchMessage(agent, result, agentLanguage)
	if stopErr != nil {
		text = stopErr.Error()
	}
	e.writeBatchResult(agent, text)
	return result, stopErr
}

// handleEmail works on one e-mail of the inbox and gives the folder to move it to ("" leaves it
// in the inbox); an errBatchStop ends the batch with the e-mail left in the inbox
func (e *Engine) handleEmail(agent *gtables.AIAgent, mailbox *mail.Mailbox, message mail.MailboxMessage, batchNo int, result *tables.AIAgentBatchResult) (string, error) {
	if message.Size > maxEmailSize {
		input := Input{Source: gtables.AIAgentRun_Source.Mailbox, BatchNo: batchNo,
			MessageID: fmt.Sprintf("uid-%d-size-%d", message.UID, message.Size), Subject: "(not read)"}
		result.Skipped++
		return folderSkipped, e.closedRun(agent, input, gtables.AIAgentRun_Status.Skipped,
			fmt.Sprintf("the e-mail is too large (%d MB)", message.Size>>20))
	}
	raw, err := mailbox.Fetch(message.UID)
	if err != nil {
		return "", apperrors.AIAgentMailboxFailed(agent.User_id.String(), err.Error())
	}
	input, err := EmailInput(raw, "")
	if err != nil {
		input = Input{Source: gtables.AIAgentRun_Source.Mailbox, BatchNo: batchNo, Raw: raw, RawName: "email.eml",
			MessageID: fmt.Sprintf("uid-%d-size-%d", message.UID, message.Size), Subject: "(not read)"}
		result.Failed++
		return folderFailed, e.closedRun(agent, input, gtables.AIAgentRun_Status.Failed, "the e-mail cannot be read: "+err.Error())
	}
	input.BatchNo = batchNo
	if !tables.AIAgentSenderAllowed(agent, input.From) {
		result.Skipped++
		return folderSkipped, e.closedRun(agent, input, gtables.AIAgentRun_Status.Skipped, "the sender is not one of the agent's allowed senders")
	}
	verified, reason := mail.SenderVerified(raw, input.From)
	if !verified {
		result.Skipped++
		return folderSkipped, e.closedRun(agent, input, gtables.AIAgentRun_Status.Skipped, reason)
	}
	folder, handled, err := e.seenBefore(agent, input.MessageID)
	if err != nil {
		return "", err
	}
	if handled {
		result.Moved++
		return folder, nil
	}
	outcome, err := e.process(agent, input)
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) && appErr.Code == apperrors.ErrAIAgentDayLimit {
			return "", errBatchStop{reason: "the limit of the day is reached"}
		}
		return "", err
	}
	if outcome.busy {
		result.Failed++
		return "", errBatchStop{reason: busyText}
	}
	return countOutcome(outcome.status, result), nil
}

// countOutcome counts a run's status and gives its folder
func countOutcome(status gtables.AIAgentRunStatus, result *tables.AIAgentBatchResult) string {
	switch status {
	case gtables.AIAgentRun_Status.Done:
		result.Done++
		return folderProcessed
	case gtables.AIAgentRun_Status.Failed:
		result.Failed++
		return folderFailed
	case gtables.AIAgentRun_Status.Skipped:
		result.Skipped++
		return folderSkipped
	}
	result.NeedsReview++
	return folderNeedsReview
}

// seenBefore: what earlier runs of the agent did with this e-mail (an allowed, verified sender's:
// Skipped runs do not count — any sender chooses its Message-ID, and a refused sender's run must
// not make a genuine e-mail with the same ID be skipped). None: work on it. Running:
// the server stopped during that run — it becomes Needs Review and the e-mail goes there. A run
// that failed because the provider was busy, once: work on it again. Otherwise the e-mail was
// worked on and only its move failed: moved to its run's folder.
func (e *Engine) seenBefore(agent *gtables.AIAgent, messageID string) (string, bool, error) {
	aiAgentRun := gtables.NewAIAgentRun(e.companySource(e.db, agent))
	aiAgentRun.SetCurrentKey("agent_user_id", "message_id")
	aiAgentRun.SetRange("agent_user_id", agent.User_id)
	aiAgentRun.SetRange("message_id", types.Text(system.CopyStr(cleanLine(messageID), 1, 250)))
	aiAgentRun.SetFilter("status", system.StrSubstNo("<>%1", int(gtables.AIAgentRun_Status.Skipped)))
	runs := aiAgentRun.Count()
	if !aiAgentRun.FindLast() {
		return "", false, nil
	}
	switch aiAgentRun.Status {
	case gtables.AIAgentRun_Status.Running:
		aiAgentRun.Status = gtables.AIAgentRun_Status.NeedsReview
		aiAgentRun.Finished_at = types.Now()
		aiAgentRun.Points_to_review = types.Text(system.CopyStr(strings.TrimSpace(aiAgentRun.Points_to_review.String()+
			"\ninterrupted: the server stopped during the run — check its drafts"), 1, 2048))
		err := aiAgentRun.ModifyOrError(false)
		if err != nil {
			return "", false, err
		}
		return folderNeedsReview, true, nil
	case gtables.AIAgentRun_Status.Failed:
		if runs == 1 && strings.HasPrefix(aiAgentRun.Error_text.String(), busyText) {
			return "", false, nil
		}
		return folderFailed, true, nil
	case gtables.AIAgentRun_Status.Done:
		return folderProcessed, true, nil
	}
	return folderNeedsReview, true, nil
}

// closedRun writes a run that ends at once, without the model (skipped, unreadable). The e-mail
// itself is not kept with it: the mailbox's folder has it, and a sender who is refused must not
// fill the database.
func (e *Engine) closedRun(agent *gtables.AIAgent, input Input, status gtables.AIAgentRunStatus, reason string) error {
	input.Raw = nil
	input.RawName = ""
	entryNo, err := e.insertRun(agent, input, agent.Model.String())
	if err != nil {
		return err
	}
	tx, err := ftables.BeginTransaction(e.db)
	if err != nil {
		return err
	}
	aiAgentRun := gtables.NewAIAgentRun(e.companySource(tx, agent))
	err = aiAgentRun.GetOrError(entryNo)
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	aiAgentRun.Status = status
	aiAgentRun.Finished_at = types.Now()
	aiAgentRun.Summary = types.Text(system.CopyStr(reason, 1, 2048))
	if status == gtables.AIAgentRun_Status.Failed {
		aiAgentRun.Error_text = aiAgentRun.Summary
	}
	err = aiAgentRun.ModifyOrError(false)
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}

// agentStillActive: the agent was not made inactive (or deleted) during the batch
func (e *Engine) agentStillActive(agent *gtables.AIAgent) bool {
	current := gtables.NewAIAgent(ftables.DBSource(e.db, "", e.dbType))
	return current.Get(agent.User_id) && current.Active
}

// nextBatchNo: the number of the agent's next batch (its runs carry it): one row, the agent's
// run with the highest batch number
func (e *Engine) nextBatchNo(agent *gtables.AIAgent) int {
	aiAgentRun := gtables.NewAIAgentRun(e.companySource(e.db, agent))
	aiAgentRun.SetCurrentKey("agent_user_id", "batch_no")
	aiAgentRun.SetRange("agent_user_id", agent.User_id)
	if !aiAgentRun.FindLast() {
		return 1
	}
	return aiAgentRun.Batch_no + 1
}

// runNotStored: the run row of an e-mail could not be written (a value the database refuses):
// a short run without the e-mail's values says so, and the e-mail goes to Failed, so the batch
// goes on and the next one does not stop on it again. When that row cannot be written either,
// the database is the problem and the batch stops.
func (e *Engine) runNotStored(agent *gtables.AIAgent, message mail.MailboxMessage, batchNo int, notStored errRunNotStored, result *tables.AIAgentBatchResult) (string, error) {
	input := Input{Source: gtables.AIAgentRun_Source.Mailbox, BatchNo: batchNo,
		MessageID: fmt.Sprintf("uid-%d-size-%d", message.UID, message.Size), Subject: "(not stored)"}
	err := e.closedRun(agent, input, gtables.AIAgentRun_Status.Failed, "the e-mail could not be stored: "+cleanLine(notStored.Error()))
	if err != nil {
		return "", notStored.err
	}
	result.Failed++
	return folderFailed, nil
}

// writeBatchResult keeps the batch's time and result on the agent (the engine's write: no
// triggers, only these two fields)
func (e *Engine) writeBatchResult(agent *gtables.AIAgent, text string) {
	tx, err := ftables.BeginTransaction(e.db)
	if err != nil {
		return
	}
	current := gtables.NewAIAgent(ftables.DBSource(tx, "", e.dbType))
	if !current.Get(agent.User_id) {
		_ = ftables.Rollback(tx)
		return
	}
	current.Last_batch_at = types.Now()
	current.Last_batch_result = types.Text(system.CopyStr(text, 1, 250))
	if trusted.Run(func() error { return current.ModifyOrError(false) }) != nil {
		_ = ftables.Rollback(tx)
		return
	}
	_ = ftables.Commit(tx)
	agent.Last_batch_at = current.Last_batch_at
	agent.Last_batch_result = current.Last_batch_result
}

// lockAgent takes the agent's batch lock: in this server, and on PostgreSQL across servers (a
// session advisory lock on a connection of its own). Not taken: another batch runs.
func (e *Engine) lockAgent(agentID string) (func(), bool) {
	_, running := batchLocks.LoadOrStore(agentID, true)
	if running {
		return nil, false
	}
	release := func() { batchLocks.Delete(agentID) }
	if e.dbType != database.DBTypePostgres {
		return release, true
	}
	ctx := context.Background()
	conn, err := e.db.Conn(ctx)
	if err != nil {
		release()
		return nil, false
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte("goeasyerp.aiagent.batch:" + agentID))
	key := int64(hash.Sum64())
	var locked bool
	err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&locked)
	if err != nil || !locked {
		_ = conn.Close()
		release()
		return nil, false
	}
	return func() {
		_, _ = conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", key)
		_ = conn.Close()
		release()
	}, true
}

// Retry works on a run's e-mail again as a new run (Retry on the runs page)
func (e *Engine) Retry(agent *gtables.AIAgent, aiAgentRun *gtables.AIAgentRun) (int, error) {
	input, err := EmailInput(aiAgentRun.Source_file, aiAgentRun.Source_file_name.String())
	if err != nil {
		return 0, err
	}
	input.Source = aiAgentRun.Source
	input.DryRun = aiAgentRun.Dry_run
	outcome, err := e.process(agent, input)
	return outcome.entryNo, err
}
