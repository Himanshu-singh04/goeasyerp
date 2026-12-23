package tables

import (
	"io"
	"strconv"
	"strings"
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

func init() {
	functions.Register("table", gtables.AIAgentTableName, "TryOnTextOrFile", functions.For(AIAgentTryOnTextOrFile), functions.WithDialog())
}

// AIAgentRunSkill is one of an agent's skills as a run uses it: its text and its lists, checked
// again when the run starts (a skill changed in the database bypassing its triggers is refused)
type AIAgentRunSkill struct {
	Code         string
	Description  string
	Instructions string
	ReadTables   []string
	WriteTables  []string
	Routines     []string
}

// AIAgentRunSkills: the agent's skills in their sequence
func AIAgentRunSkills(agent *gtables.AIAgent) ([]AIAgentRunSkill, error) {
	aiAgentSkill := gtables.NewAIAgentSkill(agent)
	aiAgentSkill.SetCurrentKey("agent_user_id", "sequence")
	aiAgentSkill.SetRange("agent_user_id", agent.User_id)
	var skills []AIAgentRunSkill
	for found := aiAgentSkill.FindSet(); found; found = aiAgentSkill.Next() {
		aiSkill := gtables.NewAISkill(agent)
		err := aiSkill.GetOrError(aiAgentSkill.Skill_code)
		if err != nil {
			return nil, err
		}
		readTables, err := aiSkillReadTables(aiSkill.Read_tables.String())
		if err != nil {
			return nil, err
		}
		writeTables, err := aiSkillWriteTables(aiSkill.Write_tables.String(), aiSkill.Read_tables.String())
		if err != nil {
			return nil, err
		}
		routines, err := aiSkillRoutines(agent, aiSkill.Routines.String())
		if err != nil {
			return nil, err
		}
		skills = append(skills, AIAgentRunSkill{
			Code:         aiSkill.Code.String(),
			Description:  aiSkill.Description.String(),
			Instructions: aiSkill.Instructions.String(),
			ReadTables:   readTables,
			WriteTables:  writeTables,
			Routines:     routines,
		})
	}
	if len(skills) == 0 {
		return nil, apperrors.AIAgentNoSkill(agent.User_id.String())
	}
	return skills, nil
}

// AIAgentCheckRun: the agent may run now — its provider exists and is not blocked, its user
// exists, is active, is an AI agent, is SUPER nowhere and has a role in the agent's company, it
// has skills, and its runs of today are below its Max Cost per Day. Gives the provider.
// (Active is not needed: Try runs an agent that is not active yet.)
func AIAgentCheckRun(agent *gtables.AIAgent) (*gtables.AIProvider, error) {
	agentID := agent.User_id.String()
	aiProvider := gtables.NewAIProvider(agent)
	if agent.Provider_code == "" || !aiProvider.Get(agent.Provider_code) || aiProvider.Blocked {
		return nil, apperrors.AIAgentProviderBlocked(agentID, agent.Provider_code.String())
	}
	user := gtables.NewUser(agent)
	if !user.Get(agent.User_id) || !user.Active || user.Kind != gtables.User_Kind.AIAgent {
		return nil, apperrors.AIAgentUserInactive(agentID)
	}
	if userIsSuperAnywhere(agent, agentID) {
		return nil, apperrors.AIAgentRunSuper(agentID)
	}
	if !userHasRoleIn(agent, agentID, agent.Company.String()) {
		return nil, apperrors.AIAgentNoRole(agentID, agent.Company.String())
	}
	if agent.Max_cost_per_day.IsPositive() && !AIAgentCostToday(agent).LessThan(agent.Max_cost_per_day) {
		return nil, apperrors.AIAgentDayLimit(agentID, agent.Max_cost_per_day.String())
	}
	return aiProvider, nil
}

// aiAgentRuns: the agent's runs, in its company (the runs are company data, the agent global)
func aiAgentRuns(agent *gtables.AIAgent) *gtables.AIAgentRun {
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(agent.GetDB(), agent.Company.String(), agent.GetDBType()))
	aiAgentRun.SetCurrentKey("agent_user_id", "status")
	aiAgentRun.SetRange("agent_user_id", agent.User_id)
	return aiAgentRun
}

// AIAgentCostToday: what the agent's runs started today cost (the server's day), in USD
func AIAgentCostToday(agent *gtables.AIAgent) types.Decimal {
	total := types.ZeroDecimal()
	if agent.Company == "" {
		return total
	}
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	aiAgentRun := aiAgentRuns(agent)
	aiAgentRun.SetRange("started_at", types.NewDateTimeFromTime(dayStart), types.NewDateTimeFromTime(dayStart.AddDate(0, 0, 2)))
	err := aiAgentRun.CalcSums("cost")
	if err != nil {
		return total
	}
	return aiAgentRun.Cost
}

// AIAgentRunsToReview: the agent's runs that wait for a person (Needs Review)
func AIAgentRunsToReview(agent *gtables.AIAgent) int {
	if agent.Company == "" {
		return 0
	}
	aiAgentRun := aiAgentRuns(agent)
	aiAgentRun.SetRange("status", int(gtables.AIAgentRun_Status.NeedsReview))
	return aiAgentRun.Count()
}

// AIAgentTryInput is what Try on Text or File gives the engine: a text (an e-mail's text), or a
// file (a PDF, a picture, an .eml), with the sender to act for
type AIAgentTryInput struct {
	Text     string
	From     string
	FileName string
	File     []byte
	DryRun   bool
}

// AIAgentTryEngine runs one Try and gives the run's entry number (set by the API server: the
// engine calls the API router, which the business logic cannot import)
var AIAgentTryEngine func(agent *gtables.AIAgent, input AIAgentTryInput) (int, error)

// aiTryMaxFileSize: the largest file a Try takes (an e-mail's largest)
const aiTryMaxFileSize = 25 << 20

// AIAgentTryOnTextOrFile: Try on Text or File on the agent card (SUPER) — asks for a text or a
// file, runs the agent on it (Dry Run by default: nothing is written), and opens the run on
// page 925. Works without a mailbox and while the agent is not active.
func AIAgentTryOnTextOrFile(rec *gtables.AIAgent) (fcodeunits.Result, error) {
	err := aiSuperOnly(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	if !strings.EqualFold(fcodeunits.CurrentCompany(), rec.Company.String()) {
		return fcodeunits.Result{}, apperrors.AIAgentWrongCompany(rec.User_id.String(), rec.Company.String())
	}
	if AIAgentTryEngine == nil {
		return fcodeunits.Result{}, apperrors.AIAgentEngineOff()
	}
	_, err = AIAgentCheckRun(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	ts := i18n.GetInstance()
	language := fcodeunits.CurrentLanguage()
	values := fcodeunits.RequestInput(ts.Message("AI_TRY_TITLE", language), []fcodeunits.InputField{
		{Name: "text", Label: ts.Message("AI_TRY_TEXT", language), Type: "multiline"},
		{Name: "file", Label: ts.Message("AI_TRY_FILE", language), Type: "upload", Accept: ".pdf,.png,.jpg,.jpeg,.webp,.eml,.txt,.csv", MaxSize: aiTryMaxFileSize},
		{Name: "from", Label: ts.Message("AI_TRY_FROM", language), Type: "text"},
		{Name: "dry_run", Label: ts.Message("AI_TRY_DRY_RUN", language), Type: "bool", Default: "true"},
	})
	if values == nil {
		return fcodeunits.Result{Success: true}, nil
	}
	input := AIAgentTryInput{
		Text:   strings.TrimSpace(values["text"]),
		From:   strings.TrimSpace(values["from"]),
		DryRun: values["dry_run"] != "false",
	}
	if values["file"] != "" {
		upload, err := fcodeunits.UploadedFile(values["file"])
		if err != nil {
			return fcodeunits.Result{}, err
		}
		file, err := upload.Open()
		if err != nil {
			return fcodeunits.Result{}, err
		}
		data, err := io.ReadAll(io.LimitReader(file, aiTryMaxFileSize+1))
		_ = file.Close()
		if err != nil {
			return fcodeunits.Result{}, err
		}
		input.File = data
		input.FileName = upload.Name
	}
	if input.Text == "" && len(input.File) == 0 {
		return fcodeunits.Result{}, apperrors.AIAgentNoInput()
	}
	entryNo, err := AIAgentTryEngine(rec, input)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	aiAgentRun := gtables.NewAIAgentRun(ftables.DBSource(rec.GetDB(), rec.Company.String(), rec.GetDBType()))
	err = aiAgentRun.GetOrError(entryNo)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	message := system.StrSubstNo(ts.Message("AI_TRY_DONE", language), entryNo, aiAgentRunStatusCaption(aiAgentRun.Status), aiAgentRun.Summary.String())
	if aiAgentRun.Error_text != "" {
		message += "\n" + aiAgentRun.Error_text.String()
	}
	return fcodeunits.Result{Success: true, Message: message,
		OpenPage: &fcodeunits.PageLink{PageID: aiAgentRunsPageID, Params: map[string]string{"select": strconv.Itoa(entryNo)}, Return: true}}, nil
}

// aiAgentRunsPageID: page 925 AI Agent Runs
const aiAgentRunsPageID = 925
