// Package aiagent is the AI agent engine: it gives an e-mail (or a Try) to the agent's model,
// runs the tools the model calls — the GoEasyERP API, called in the server itself as the agent's
// user, within the agent's skills — and writes the run log (table 908 AI Agent Run).
//
// The engine lives in the API layer because its tools call the API router: every permission,
// trigger, field check and security event applies to the agent as to a person.
package aiagent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/api/handlers"
	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/llm"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/valyala/fasthttp"
)

// Engine runs the AI agents
type Engine struct {
	newHandler  func() fasthttp.RequestHandler
	handlerOnce sync.Once
	handler     fasthttp.RequestHandler
	db          *sql.DB
	dbType      database.DBType
	permissions middleware.PermissionLoader
	version     string
}

// New makes the engine on the API router (newHandler: the router's handler, asked for at the
// first call — when every route is set up)
func New(newHandler func() fasthttp.RequestHandler, db *sql.DB, dbType database.DBType, version string) *Engine {
	return &Engine{
		newHandler:  newHandler,
		db:          db,
		dbType:      dbType,
		permissions: handlers.NewPermissionLoader(db, dbType),
		version:     version,
	}
}

// Register makes the engine the one the business logic runs (Try on Text or File)
func (e *Engine) Register() {
	tables.AIAgentTryEngine = e.Try
	tables.AIAgentBatchEngine = e.Batch
	tables.AIAgentRetryEngine = e.Retry
}

// The engine's own limits of a run (the agent's limits come on top)
const (
	maxTurns          = 20
	runTimeout        = 30 * time.Minute
	turnMaxTokens     = 16000
	defaultMaxCalls   = 40
	defaultMaxTokens  = 400000
	agentLanguage     = "en-US" // the agents' messages and summaries (O6)
	maxTextCharacters = 50000
)

// Input is what an agent works on: an e-mail (from the mailbox or a Try)
type Input struct {
	Source      gtables.AIAgentRunSource
	MessageID   string
	From        string
	To          string
	Subject     string
	Date        time.Time
	Text        string
	Attachments []Attachment
	Raw         []byte // kept as the run's Source File (the .eml, or the file of a Try)
	RawName     string
	DryRun      bool
	BatchNo     int
}

// Attachment is a file of the e-mail
type Attachment struct {
	Name      string
	MediaType string // from the bytes (blobfile.Detect), never the name
	Data      []byte
}

// Try runs the agent once on a text or file (Try on Text or File) and gives the run's number
func (e *Engine) Try(agent *gtables.AIAgent, try tables.AIAgentTryInput) (int, error) {
	input, err := tryInput(try)
	if err != nil {
		return 0, err
	}
	return e.Process(agent, input)
}

// Process runs the agent on one input: checks, the run row (Running), the conversation with
// the model and its tools, then the run row's outcome. Gives the run's number; an error only
// when no run could be started (the agent may not run, the run row could not be written).
func (e *Engine) Process(agent *gtables.AIAgent, input Input) (int, error) {
	outcome, err := e.process(agent, input)
	return outcome.entryNo, err
}

// process is Process, telling the batch how the run ended
func (e *Engine) process(agent *gtables.AIAgent, input Input) (runOutcome, error) {
	agentID := agent.User_id.String()
	aiProvider, err := tables.AIAgentCheckRun(agent)
	if err != nil {
		securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentRefused, UserID: agentID, Company: agent.Company.String(), Details: err.Error()})
		return runOutcome{}, err
	}
	skills, err := tables.AIAgentRunSkills(agent)
	if err != nil {
		return runOutcome{}, err
	}
	provider, err := tables.NewAIProvider(aiProvider)
	if err != nil {
		return runOutcome{}, err
	}
	sess, err := e.agentSession(agent)
	if err != nil {
		securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentRefused, UserID: agentID, Company: agent.Company.String(), Details: err.Error()})
		return runOutcome{}, err
	}
	model := agent.Model.String()
	if model == "" {
		model = aiProvider.Default_model.String()
	}
	entryNo, err := e.insertRun(agent, input, model)
	if err != nil {
		return runOutcome{}, err
	}
	run := &runState{
		engine:  e,
		agent:   agent,
		sess:    sess,
		skills:  skills,
		input:   input,
		dryRun:  input.DryRun || agent.Dry_run,
		model:   model,
		entryNo: entryNo,
		waiting: map[string]bool{},
		pending: map[string]string{},
	}
	run.converse(provider)
	status, err := e.finishRun(run)
	return runOutcome{entryNo: entryNo, status: status, busy: run.busy}, err
}

// agentSession: the agent's session — its user in the agent's company with the user's
// permissions there (never SUPER), messages in English
func (e *Engine) agentSession(agent *gtables.AIAgent) (*session.Session, error) {
	userID := agent.User_id.String()
	company := agent.Company.String()
	user := gtables.NewUser(agent)
	if !user.Get(agent.User_id) {
		return nil, fmt.Errorf("user %s not found", userID)
	}
	sess := session.NewSession(database.WrapConnection(e.db, e.dbType), company, nil)
	menu := user.Menu.String()
	if menu == "" {
		menu = "admin"
	}
	sess.SetUser(user.User_id.String(), user.User_name.String(), agentLanguage, menu)
	sess.SetLoginTime(time.Now())
	sess.OneCompany = true
	hasRoles, isSuper, perms := e.permissions(e.db, e.dbType, user.User_id.String(), company)
	if isSuper {
		return nil, errors.New("the agent's user is SUPER")
	}
	sess.SetPermissions(hasRoles, isSuper, perms)
	return sess, nil
}

// companySource: the agent's company in the engine's database (or a transaction)
func (e *Engine) companySource(db database.Executor, agent *gtables.AIAgent) ftables.Source {
	return ftables.DBSource(db, agent.Company.String(), e.dbType)
}

// insertRun writes the run row with Status Running in a transaction of its own, before the model
// is asked anything (an e-mail is never worked on twice — 7.7)
func (e *Engine) insertRun(agent *gtables.AIAgent, input Input, model string) (int, error) {
	tx, err := ftables.BeginTransaction(e.db)
	if err != nil {
		return 0, err
	}
	aiAgentRun := gtables.NewAIAgentRun(e.companySource(tx, agent))
	aiAgentRun.Init()
	aiAgentRun.Agent_user_id = agent.User_id
	aiAgentRun.Started_at = types.Now()
	aiAgentRun.Status = gtables.AIAgentRun_Status.Running
	aiAgentRun.Source = input.Source
	aiAgentRun.Message_id = types.Text(system.CopyStr(cleanLine(input.MessageID), 1, 250))
	aiAgentRun.From_address = types.Text(system.CopyStr(cleanLine(input.From), 1, 250))
	aiAgentRun.Subject = types.Text(system.CopyStr(cleanLine(input.Subject), 1, 250))
	if !input.Date.IsZero() {
		aiAgentRun.Received_at = types.NewDateTimeFromTime(input.Date)
	}
	aiAgentRun.Model = types.Text(system.CopyStr(model, 1, 100))
	aiAgentRun.Dry_run = input.DryRun || agent.Dry_run
	aiAgentRun.Batch_no = input.BatchNo
	aiAgentRun.Source_file = input.Raw
	aiAgentRun.Source_file_name = types.Text(system.CopyStr(cleanLine(input.RawName), 1, 250))
	err = aiAgentRun.InsertOrError(true)
	if err != nil {
		_ = ftables.Rollback(tx)
		return 0, errRunNotStored{err: err}
	}
	err = ftables.Commit(tx)
	if err != nil {
		return 0, errRunNotStored{err: err}
	}
	return aiAgentRun.Entry_no, nil
}

// finishRun writes the run's outcome: status, summary, records, usage and cost, the
// conversation; Modify without triggers (the engine's write, not a review)
func (e *Engine) finishRun(run *runState) (gtables.AIAgentRunStatus, error) {
	run.cancelWaitingJobs()
	if !run.dryRun {
		run.attachSourceToFirstRecord()
	}
	status, points := run.outcome()
	tx, err := ftables.BeginTransaction(e.db)
	if err != nil {
		return status, err
	}
	aiAgentRun := gtables.NewAIAgentRun(e.companySource(tx, run.agent))
	err = aiAgentRun.GetOrError(run.entryNo)
	if err != nil {
		_ = ftables.Rollback(tx)
		return status, err
	}
	aiAgentRun.Finished_at = types.Now()
	aiAgentRun.Status = status
	aiAgentRun.Summary = types.Text(system.CopyStr(run.summary, 1, 2048))
	aiAgentRun.Points_to_review = types.Text(system.CopyStr(strings.Join(points, "\n"), 1, 2048))
	aiAgentRun.Error_text = types.Text(system.CopyStr(run.errorText, 1, 2048))
	aiAgentRun.Tool_calls = run.toolCalls
	aiAgentRun.Input_tokens = int(run.usage.InputTokens)
	aiAgentRun.Output_tokens = int(run.usage.OutputTokens)
	aiAgentRun.Cache_read_tokens = int(run.usage.CacheReadTokens)
	aiAgentRun.Cache_write_tokens = int(run.usage.CacheWriteTokens)
	aiAgentRun.Cost = runCost(run.agent, run.usage)
	if run.answeredBy != "" {
		aiAgentRun.Model = types.Text(system.CopyStr(run.answeredBy, 1, 100))
	}
	aiAgentRun.First_record = types.Text(run.firstRecord)
	records, err := json.Marshal(run.records)
	if err == nil && len(run.records) > 0 {
		aiAgentRun.Records = records
	}
	conversation, err := json.Marshal(run.conversation)
	if err == nil {
		aiAgentRun.Conversation = conversation
	}
	err = aiAgentRun.ModifyOrError(false)
	if err != nil {
		_ = ftables.Rollback(tx)
		return status, err
	}
	return status, ftables.Commit(tx)
}

// runCost: the run's tokens at the agent's prices (USD per million tokens)
func runCost(agent *gtables.AIAgent, usage llm.Usage) types.Decimal {
	million := types.NewDecimalFromInt(1000000)
	part := func(tokens int64, price types.Decimal) types.Decimal {
		return types.NewDecimalFromInt(tokens).Mul(price).Div(million)
	}
	cost := part(usage.InputTokens, agent.Input_price).
		Add(part(usage.OutputTokens, agent.Output_price)).
		Add(part(usage.CacheReadTokens, agent.Cache_read_price)).
		Add(part(usage.CacheWriteTokens, agent.Cache_write_price))
	return cost.Round(4)
}

// effortName: the agent's Effort as the provider takes it
func effortName(effort gtables.AIAgentEffort) string {
	switch effort {
	case gtables.AIAgent_Effort.Low:
		return "low"
	case gtables.AIAgent_Effort.High:
		return "high"
	}
	return "medium"
}

// converse is the conversation: send, run the tools the model calls, send their results,
// until the model calls finish or a limit ends the run
func (run *runState) converse(provider llm.Provider) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	maxCalls := run.agent.Max_tool_calls_per_e_mail
	if maxCalls <= 0 {
		maxCalls = defaultMaxCalls
	}
	maxTokens := int64(run.agent.Max_tokens_per_e_mail)
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	request := llm.Request{
		Model:     run.model,
		Effort:    effortName(run.agent.Effort),
		MaxTokens: turnMaxTokens,
		System:    run.systemPrompt(),
		Tools:     toolDefinitions(),
		Messages:  []llm.Message{run.firstMessage()},
	}
	reminded, shortened := false, false
	for turn := 1; ; turn++ {
		run.turn = turn
		if turn > maxTurns {
			run.limitReached(fmt.Sprintf("limit reached: %d turns", maxTurns))
			return
		}
		response, usage, err := provider.Turn(ctx, request)
		run.usage.Add(usage)
		if err != nil {
			run.providerFailed(err)
			return
		}
		if response.Model != "" {
			run.answeredBy = response.Model
		}
		run.logResponse(response, usage)
		switch response.StopReason {
		case llm.StopRefusal:
			run.needsReview("the model declined to work on this e-mail")
			return
		case llm.StopMaxTokens:
			if shortened {
				run.fail("the model's answer was cut off twice (max tokens)")
				return
			}
			shortened = true
			last := &request.Messages[len(request.Messages)-1]
			last.Content = append(last.Content, llm.Text("Your last answer was cut off because it was too long. Answer again, more briefly."))
			continue
		}
		request.Messages = append(request.Messages, llm.Message{Role: llm.RoleAssistant, Content: response.Content})
		var results []llm.Block
		for _, block := range response.Content {
			if block.Type != llm.BlockToolUse {
				continue
			}
			if run.toolCalls >= maxCalls {
				run.limitReached(fmt.Sprintf("limit reached: %d tool calls", maxCalls))
				return
			}
			run.toolCalls++
			text, isError := run.callTool(block.ToolName, block.Input)
			results = append(results, llm.Block{Type: llm.BlockToolResult, ToolUseID: block.ToolUseID, Text: text, IsError: isError})
			if run.finished {
				return
			}
		}
		if run.usage.InputTokens+run.usage.OutputTokens+run.usage.CacheReadTokens+run.usage.CacheWriteTokens > maxTokens {
			run.limitReached(fmt.Sprintf("limit reached: %d tokens", maxTokens))
			return
		}
		if len(results) == 0 {
			if reminded {
				run.needsReview("the model ended without calling finish")
				return
			}
			reminded = true
			request.Messages = append(request.Messages, llm.Message{Role: llm.RoleUser, Content: []llm.Block{
				llm.Text("End your work on this e-mail by calling the tool finish exactly once."),
			}})
			continue
		}
		request.Messages = append(request.Messages, llm.Message{Role: llm.RoleUser, Content: results})
	}
}

// providerFailed: the provider answered with an error — a refused key is a security event
func (run *runState) providerFailed(err error) {
	switch {
	case errors.Is(err, llm.ErrKeyRefused):
		securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentRefused, UserID: run.agent.User_id.String(),
			Company: run.agent.Company.String(), Details: "the AI provider refused the API key"})
		run.fail("the AI provider refused the API key")
	case errors.Is(err, llm.ErrBusy):
		run.busy = true
		run.fail(busyText + ": " + err.Error())
	default:
		run.fail("the AI provider failed: " + err.Error())
	}
}

// limitReached ends the run at a limit: Needs Review with its drafts, a security event
func (run *runState) limitReached(reason string) {
	securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentLimit, UserID: run.agent.User_id.String(),
		Company: run.agent.Company.String(), Details: fmt.Sprintf("run %d: %s", run.entryNo, reason)})
	run.needsReview(reason)
}

// needsReview ends the run for a person to check, with the reason as a point
func (run *runState) needsReview(reason string) {
	run.engineNote(reason)
	run.forcedPoints = append(run.forcedPoints, reason)
	run.forceReview = true
	run.finished = true
}

// fail ends the run as Failed
func (run *runState) fail(reason string) {
	run.engineNote(reason)
	run.errorText = reason
	run.failed = true
	run.finished = true
}

// outcome: the run's status and points to review. The engine forces Needs Review when a write
// stayed refused, when it was a dry run that would have written, when the model listed points
// to review, or when a limit or a refusal ended it.
func (run *runState) outcome() (gtables.AIAgentRunStatus, []string) {
	points := append([]string(nil), run.points...)
	points = append(points, run.forcedPoints...)
	for _, refused := range run.pending {
		points = append(points, "a call stayed refused: "+refused)
	}
	if run.dryRun && run.wouldWrite {
		points = append(points, "dry run: nothing was written; the records list what would have been")
	}
	if run.failed {
		return gtables.AIAgentRun_Status.Failed, points
	}
	if !run.finishCalled && !run.forceReview {
		points = append(points, "the run ended without the model calling finish")
		return gtables.AIAgentRun_Status.NeedsReview, points
	}
	if run.forceReview || run.finishStatus != "done" || len(points) > 0 {
		return gtables.AIAgentRun_Status.NeedsReview, points
	}
	return gtables.AIAgentRun_Status.Done, points
}
