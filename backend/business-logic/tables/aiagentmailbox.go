package tables

import (
	"errors"
	"net/mail"
	"strconv"
	"strings"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	fmail "github.com/hansjlachmann/goeasyerp/backend/foundation/mail"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

func init() {
	functions.Register("table", gtables.AIAgentTableName, "RunNow", functions.For(AIAgentRunNow), functions.WithDialog())
	functions.Register("table", gtables.AIAgentTableName, "TestMailbox", functions.For(AIAgentTestMailbox), functions.WithDialog())
	functions.Register("table", gtables.AIAgentRunTableName, "Retry", functions.For(AIAgentRunRetry), functions.WithDialog())
}

// AIAgentBatchResult is what a batch did with the agent's inbox
type AIAgentBatchResult struct {
	AlreadyRunning bool // another batch of the agent was running: nothing done
	Done           int
	NeedsReview    int
	Failed         int
	Skipped        int
	Moved          int // e-mails worked on before (only moved now)
	Left           int // e-mails left in the inbox for the next batch
}

// Total: the e-mails the batch worked on
func (r AIAgentBatchResult) Total() int {
	return r.Done + r.NeedsReview + r.Failed + r.Skipped + r.Moved
}

// AIAgentBatchEngine reads the agent's inbox and works on its e-mails (set by the server's AI
// agent engine; nil without it)
var AIAgentBatchEngine func(agent *gtables.AIAgent) (AIAgentBatchResult, error)

// AIAgentRetryEngine works on a run's e-mail again as a new run (set by the engine)
var AIAgentRetryEngine func(agent *gtables.AIAgent, run *gtables.AIAgentRun) (int, error)

// AIAgentOpenMailbox opens an agent's mailbox (tests replace it with a fake server)
var AIAgentOpenMailbox = fmail.OpenMailbox

// aiAgentFolderPrefix: the folders' prefix when the agent has none
const aiAgentFolderPrefix = "GoEasyERP"

// AIAgentFolderPrefix: the prefix of the folders the agent moves e-mails to
func AIAgentFolderPrefix(agent *gtables.AIAgent) string {
	prefix := strings.TrimSpace(agent.Folder_prefix.String())
	if prefix == "" {
		return aiAgentFolderPrefix
	}
	return prefix
}

// AIAgentMailboxConfig: the agent's mailbox to open; the mailbox must be filled in
func AIAgentMailboxConfig(agent *gtables.AIAgent) (fmail.MailboxConfig, error) {
	password, err := agent.PlainApp_password()
	if err != nil {
		return fmail.MailboxConfig{}, err
	}
	cfg := fmail.MailboxConfig{
		Server:   strings.TrimSpace(agent.Imap_server.String()),
		Port:     agent.Imap_port,
		User:     strings.TrimSpace(agent.Mailbox_address.String()),
		Password: password,
		Inbox:    strings.TrimSpace(agent.Inbox_folder.String()),
	}
	if cfg.Server == "" || cfg.User == "" || cfg.Password == "" {
		return cfg, apperrors.AIAgentMailboxMissing(agent.User_id.String())
	}
	return cfg, nil
}

// AIAgentOpenAgentMailbox opens the agent's mailbox; a refused login is a security event
func AIAgentOpenAgentMailbox(agent *gtables.AIAgent) (*fmail.Mailbox, error) {
	agentID := agent.User_id.String()
	cfg, err := AIAgentMailboxConfig(agent)
	if err != nil {
		return nil, err
	}
	mailbox, err := AIAgentOpenMailbox(cfg)
	if errors.Is(err, fmail.ErrMailboxLogin) {
		securitylog.Record(securitylog.Event{Kind: securitylog.AIAgentRefused, UserID: agentID, Company: agent.Company.String(),
			Details: "the mailbox refused the agent's login"})
		return nil, apperrors.AIAgentMailboxLogin(agentID)
	}
	if err != nil {
		return nil, apperrors.AIAgentMailboxFailed(agentID, err.Error())
	}
	return mailbox, nil
}

// AIAgentSenderAllowed: the address is one of the agent's Allowed Senders, or its domain is
// (an @domain entry); blank Allowed Senders allows nobody
func AIAgentSenderAllowed(agent *gtables.AIAgent, from string) bool {
	address, err := mail.ParseAddress(from)
	if err != nil {
		return false
	}
	email := strings.ToLower(address.Address)
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	domain := email[at:]
	senders, err := ParseAllowedSenders(agent.Allowed_senders.String())
	if err != nil {
		return false
	}
	for _, sender := range senders {
		if sender == email || sender == domain {
			return true
		}
	}
	return false
}

// AIAgentCheckStart: the current user may start the agent here — SUPER (the agent acts with its
// own rights, so starting it is acting as it), in the agent's company, the engine running
func AIAgentCheckStart(agent *gtables.AIAgent) error {
	err := aiSuperOnly(agent)
	if err != nil {
		return apperrors.AIAgentStartSuper()
	}
	if !strings.EqualFold(fcodeunits.CurrentCompany(), agent.Company.String()) {
		return apperrors.AIAgentWrongCompany(agent.User_id.String(), agent.Company.String())
	}
	if AIAgentBatchEngine == nil {
		return apperrors.AIAgentEngineOff()
	}
	return nil
}

// AIAgentBatchMessage: a batch's result as a message in the user's language
func AIAgentBatchMessage(agent *gtables.AIAgent, result AIAgentBatchResult, language string) string {
	ts := i18n.GetInstance()
	if result.AlreadyRunning {
		return system.StrSubstNo(ts.Message("AI_BATCH_RUNNING", language), agent.User_id.String())
	}
	message := system.StrSubstNo(ts.Message("AI_BATCH_RESULT", language), agent.User_id.String(), result.Total(),
		result.Done, result.NeedsReview, result.Failed, result.Skipped)
	if result.Left > 0 {
		message += " " + system.StrSubstNo(ts.Message("AI_BATCH_LEFT", language), result.Left)
	}
	return message
}

// AIAgentRunNow reads the agent's inbox now (Run Now on the agent card; routine 911 does it from
// the Job Queue)
func AIAgentRunNow(rec *gtables.AIAgent) (fcodeunits.Result, error) {
	err := AIAgentCheckStart(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	result, err := AIAgentBatchEngine(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	return fcodeunits.Result{Success: true, Message: AIAgentBatchMessage(rec, result, fcodeunits.CurrentLanguage()), Refresh: true}, nil
}

// AIAgentTestMailbox connects to the agent's mailbox, logs in, opens its inbox and lists the
// folders; no e-mail is read
func AIAgentTestMailbox(rec *gtables.AIAgent) (fcodeunits.Result, error) {
	err := aiSuperOnly(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	mailbox, err := AIAgentOpenAgentMailbox(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	defer func() { _ = mailbox.Close() }()
	folders, err := mailbox.Folders()
	if err != nil {
		return fcodeunits.Result{}, apperrors.AIAgentMailboxFailed(rec.User_id.String(), err.Error())
	}
	inbox := strings.TrimSpace(rec.Inbox_folder.String())
	if inbox == "" {
		inbox = "INBOX"
	}
	text := i18n.GetInstance().Message("AI_MAILBOX_OK", fcodeunits.CurrentLanguage())
	return system.Message(text, rec.Mailbox_address.String(), mailbox.Count(), inbox, strings.Join(folders, ", ")), nil
}

// AIAgentRunRetry works on a run's e-mail again — a run that needs review or failed: a new run;
// the old one is marked Reviewed ("retried as run N"). When the old run made records, the
// user is asked first (its drafts may be made twice).
func AIAgentRunRetry(rec *gtables.AIAgentRun) (fcodeunits.Result, error) {
	runNo := strconv.Itoa(rec.Entry_no)
	if rec.Status != gtables.AIAgentRun_Status.NeedsReview && rec.Status != gtables.AIAgentRun_Status.Failed {
		return fcodeunits.Result{}, apperrors.AIAgentRunRetry(runNo, aiAgentRunStatusCaption(rec.Status))
	}
	if len(rec.Source_file) == 0 || !strings.EqualFold(aiFileExtension(rec.Source_file_name.String()), ".eml") {
		return fcodeunits.Result{}, apperrors.AIAgentRunNoSource(runNo)
	}
	aiAgent := gtables.NewAIAgent(ftables.DBSource(rec.GetDB(), "", rec.GetDBType()))
	err := aiAgent.GetOrError(rec.Agent_user_id)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	err = AIAgentCheckStart(aiAgent)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	ts := i18n.GetInstance()
	language := fcodeunits.CurrentLanguage()
	if len(AIAgentRunRecords(rec)) > 0 && !rec.Dry_run {
		if !system.Confirm(ts.Message("AI_RETRY_CONFIRM", language), runNo) {
			return fcodeunits.Result{Success: true}, nil
		}
	}
	entryNo, err := AIAgentRetryEngine(aiAgent, rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	rec.Status = gtables.AIAgentRun_Status.Reviewed
	rec.Reviewed_by = types.NewCode(system.UserId())
	rec.Reviewed_at = types.Now()
	rec.Review_note = types.Text(system.CopyStr(system.StrSubstNo(ts.Message("AI_RETRIED_AS", language), entryNo), 1, 250))
	err = rec.ModifyOrError(false)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	newRun := gtables.NewAIAgentRun(rec)
	err = newRun.GetOrError(entryNo)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	message := system.StrSubstNo(ts.Message("AI_TRY_DONE", language), entryNo, aiAgentRunStatusCaption(newRun.Status), newRun.Summary.String())
	return fcodeunits.Result{Success: true, Message: message, Refresh: true}, nil
}

// aiFileExtension: a file name's extension, with its dot
func aiFileExtension(name string) string {
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return ""
	}
	return name[dot:]
}
