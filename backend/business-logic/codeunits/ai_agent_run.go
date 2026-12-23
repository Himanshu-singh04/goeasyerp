package codeunits

import (
	"strconv"
	"strings"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// AIAgentRunRoutine - Routine 911: AI Agent Run
//
// Reads an AI agent's mailbox and works on its new e-mails (up to 20 a run), as Run Now on the
// agent card does. Run by the Job Queue (e.g. every 5 minutes) in the agent's company, with the
// agent's user ID as the Parameter; only a SUPER user starts it or schedules it — the agent acts
// with its own rights. A run that stops (the mailbox, the provider, the day's limit) fails, so
// the job goes to Error and its notification e-mail goes out; another run of the same agent
// still going is not an error.
const AIAgentRunID = 911
const AIAgentRunName = "ai-agent-run"

// AIAgentRunCleanupRoutine - Routine 912: AI Agent Run Cleanup
//
// Clears the conversation and the e-mail of the company's AI agent runs that ended more than
// KEEP_DAYS days ago (Parameter KEEP_DAYS=<days>, default 90); the run rows stay.
const AIAgentRunCleanupID = 912
const AIAgentRunCleanupName = "ai-agent-run-cleanup"

// aiRunKeepDays: how long a run's conversation and e-mail are kept by default
const aiRunKeepDays = 90

func init() {
	Register(AIAgentRunID, AIAgentRunName, NewAIAgentRunRoutine)
	Register(AIAgentRunCleanupID, AIAgentRunCleanupName, NewAIAgentRunCleanup)
}

type AIAgentRunRoutine struct {
	db      database.Executor
	company string
	dbType  database.DBType
}

// NewAIAgentRunRoutine creates a new instance of the routine
func NewAIAgentRunRoutine(db database.Executor, company string, dbType database.DBType) fcodeunits.Codeunit {
	return &AIAgentRunRoutine{db: db, company: company, dbType: dbType}
}

func (c *AIAgentRunRoutine) ID() int             { return AIAgentRunID }
func (c *AIAgentRunRoutine) Name() string        { return AIAgentRunName }
func (c *AIAgentRunRoutine) SourceTable() string { return gtables.JobQueueTableName }
func (c *AIAgentRunRoutine) UsesProgress() bool  { return false }

// Run reads the inbox of the agent the job's Parameter names
func (c *AIAgentRunRoutine) Run(record interface{}) (fcodeunits.Result, error) {
	lang := fcodeunits.CurrentLanguage()
	start := types.Now()
	jobQueue, fromJobQueue := record.(*gtables.JobQueue)
	parameter := ""
	if fromJobQueue {
		parameter = strings.TrimSpace(jobQueue.Parameter.String())
	}
	result, err := c.runAgent(parameter, lang)
	if fromJobQueue {
		status := gtables.JobQueueEntry_Status.Success
		text := ""
		if result.Dialog != nil {
			text = result.Dialog.Message
		}
		if err != nil {
			status = gtables.JobQueueEntry_Status.Error
			text = errorText(err, lang)
		}
		logErr := CreateJobQueueEntry(c.db, c.company, c.dbType, jobQueue, status, text, start)
		if logErr != nil && err == nil {
			return fcodeunits.Result{}, logErr
		}
	}
	return result, err
}

// runAgent: the agent named by the parameter, checked and started
func (c *AIAgentRunRoutine) runAgent(parameter, lang string) (fcodeunits.Result, error) {
	aiAgent := gtables.NewAIAgent(ftables.DBSource(c.db, "", c.dbType))
	if parameter == "" || !aiAgent.Get(types.NewCode(strings.ToUpper(parameter))) {
		return fcodeunits.Result{}, apperrors.AIAgentParameter(parameter)
	}
	if !strings.EqualFold(c.company, aiAgent.Company.String()) {
		return fcodeunits.Result{}, apperrors.AIAgentWrongCompany(aiAgent.User_id.String(), aiAgent.Company.String())
	}
	err := tables.AIAgentCheckStart(aiAgent)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	batch, err := tables.AIAgentBatchEngine(aiAgent)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	return fcodeunits.Message(tables.AIAgentBatchMessage(aiAgent, batch, lang)), nil
}

// errorText: an error in the user's language
func errorText(err error, lang string) string {
	appErr, ok := err.(*apperrors.AppError)
	if ok {
		return appErr.Message(lang)
	}
	return err.Error()
}

type AIAgentRunCleanup struct {
	db      database.Executor
	company string
	dbType  database.DBType
}

// NewAIAgentRunCleanup creates a new instance of the routine
func NewAIAgentRunCleanup(db database.Executor, company string, dbType database.DBType) fcodeunits.Codeunit {
	return &AIAgentRunCleanup{db: db, company: company, dbType: dbType}
}

func (c *AIAgentRunCleanup) ID() int             { return AIAgentRunCleanupID }
func (c *AIAgentRunCleanup) Name() string        { return AIAgentRunCleanupName }
func (c *AIAgentRunCleanup) SourceTable() string { return gtables.JobQueueTableName }
func (c *AIAgentRunCleanup) UsesProgress() bool  { return false }

// parseAIRunKeepDays reads KEEP_DAYS=<days> (blank: the default)
func parseAIRunKeepDays(parameter string) (int, error) {
	parameter = strings.TrimSpace(parameter)
	if parameter == "" {
		return aiRunKeepDays, nil
	}
	name, value, found := strings.Cut(parameter, "=")
	days, err := strconv.Atoi(strings.TrimSpace(value))
	if !found || err != nil || days < 1 || !strings.EqualFold(strings.TrimSpace(name), "KEEP_DAYS") {
		return 0, apperrors.AIAgentCleanupParameter(parameter)
	}
	return days, nil
}

// Run clears the old runs' conversations and e-mails
func (c *AIAgentRunCleanup) Run(record interface{}) (fcodeunits.Result, error) {
	lang := fcodeunits.CurrentLanguage()
	start := types.Now()
	jobQueue, fromJobQueue := record.(*gtables.JobQueue)
	parameter := ""
	if fromJobQueue {
		parameter = jobQueue.Parameter.String()
	}
	days, err := parseAIRunKeepDays(parameter)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	cleared, err := c.clear(time.Now().AddDate(0, 0, -days))
	if err != nil {
		return fcodeunits.Result{}, err
	}
	if fromJobQueue {
		err = CreateJobQueueEntry(c.db, c.company, c.dbType, jobQueue, gtables.JobQueueEntry_Status.Success, "", start)
		if err != nil {
			return fcodeunits.Result{}, err
		}
	}
	return fcodeunits.Message(i18n.GetInstance().MessageWithParams("AI_CLEANUP_DONE", lang, strconv.Itoa(cleared), strconv.Itoa(days))), nil
}

// aiRunCleanupPage: how many runs one transaction of the cleanup clears
const aiRunCleanupPage = 100

// clear: the runs that ended before the time lose their conversation and e-mail (the engine's
// write: no triggers). The runs are read one at a time outside a transaction (a record in a
// transaction keeps all it read in memory, and each run may hold an e-mail of 25 MB), filtered
// on Finished At by the database; they are cleared in transactions of aiRunCleanupPage runs.
func (c *AIAgentRunCleanup) clear(before time.Time) (int, error) {
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(c.db, c.company, c.dbType))
	limit := types.NewDateTimeFromTime(before)
	aiAgentRun.SetRange("finished_at", types.NewDateTimeFromTime(time.Unix(0, 0)), limit)
	var entryNos []int
	for found := aiAgentRun.FindSet(); found; found = aiAgentRun.Next() {
		ended := aiAgentRun.Finished_at
		if ended.IsZero() || !ended.Before(limit) {
			continue
		}
		if len(aiAgentRun.Conversation) == 0 && len(aiAgentRun.Source_file) == 0 {
			continue
		}
		entryNos = append(entryNos, aiAgentRun.Entry_no)
	}
	cleared := 0
	for len(entryNos) > 0 {
		page := entryNos[:min(aiRunCleanupPage, len(entryNos))]
		entryNos = entryNos[len(page):]
		err := c.clearPage(page)
		if err != nil {
			return cleared, err
		}
		cleared += len(page)
	}
	return cleared, nil
}

// clearPage clears the conversation and e-mail of the runs, in one transaction
func (c *AIAgentRunCleanup) clearPage(entryNos []int) error {
	tx, err := ftables.BeginTransaction(c.db)
	if err != nil {
		return err
	}
	for _, entryNo := range entryNos {
		aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(tx, c.company, c.dbType))
		err = aiAgentRun.GetOrError(entryNo)
		if err != nil {
			_ = ftables.Rollback(tx)
			return err
		}
		aiAgentRun.Conversation = nil
		aiAgentRun.Source_file = nil
		err = aiAgentRun.ModifyOrError(false)
		if err != nil {
			_ = ftables.Rollback(tx)
			return err
		}
	}
	return ftables.Commit(tx)
}
