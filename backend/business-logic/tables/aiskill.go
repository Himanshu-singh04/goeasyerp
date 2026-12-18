package tables

import (
	"strconv"
	"strings"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// aISkillLogic is the business logic of table 2000000164 AI_Skill: one kind of job an AI
// agent does — its instructions and the tables, routines and functions it may use. SUPER only.
// What a skill may name is checked here: an agent never reads security or system tables,
// never writes posted entries or setups, and never posts, deletes or sends.
type aISkillLogic struct{}

func init() {
	gtables.RegisterAISkillLogic(aISkillLogic{})
	functions.Register("table", gtables.AISkillTableName, "ResetToDefault", functions.For(AISkillResetToDefault), functions.WithDialog())
}

// CheckWrite: SUPER only
func (aISkillLogic) CheckWrite(rec *gtables.AISkill, change ftables.ChangeType) error {
	return aiSuperOnly(rec)
}

// OnInsert: the lists are checked (also when written without validating them)
func (aISkillLogic) OnInsert(rec *gtables.AISkill) error {
	return checkAISkillLists(rec)
}

// OnModify: as OnInsert
func (aISkillLogic) OnModify(rec *gtables.AISkill) error {
	return checkAISkillLists(rec)
}

// OnDelete: a built-in skill stays (the generated Delete refuses a skill an agent
// has)
func (aISkillLogic) OnDelete(rec *gtables.AISkill) error {
	if rec.Built_in {
		return apperrors.AISkillBuiltInDelete(rec.Code.String())
	}
	return nil
}

// OnRename: a built-in skill keeps its code (Reset to Default finds it by it)
func (aISkillLogic) OnRename(rec *gtables.AISkill) error {
	xRec := rec.XRec()
	if xRec.Built_in {
		return apperrors.AISkillBuiltInDelete(xRec.Code.String())
	}
	return nil
}

// OnValidate_Read_tables: known tables an agent may read, stored by their API names
func (aISkillLogic) OnValidate_Read_tables(rec *gtables.AISkill) error {
	names, err := aiSkillReadTables(rec.Read_tables.String())
	if err != nil {
		return err
	}
	rec.Read_tables = types.Text(joinAISkillList(names))
	return nil
}

// OnValidate_Write_tables: known tables an agent may write, each also in Read Tables
func (aISkillLogic) OnValidate_Write_tables(rec *gtables.AISkill) error {
	names, err := aiSkillWriteTables(rec.Write_tables.String(), rec.Read_tables.String())
	if err != nil {
		return err
	}
	rec.Write_tables = types.Text(joinAISkillList(names))
	return nil
}

// OnValidate_Routines: routines, reports and functions an agent may run
func (aISkillLogic) OnValidate_Routines(rec *gtables.AISkill) error {
	routines, err := aiSkillRoutines(rec, rec.Routines.String())
	if err != nil {
		return err
	}
	rec.Routines = types.Text(joinAISkillList(routines))
	return nil
}

// checkAISkillLists checks the three lists as their OnValidate triggers do
func checkAISkillLists(rec *gtables.AISkill) error {
	_, err := aiSkillReadTables(rec.Read_tables.String())
	if err != nil {
		return err
	}
	_, err = aiSkillWriteTables(rec.Write_tables.String(), rec.Read_tables.String())
	if err != nil {
		return err
	}
	_, err = aiSkillRoutines(rec, rec.Routines.String())
	return err
}

// SplitAISkillList splits a skill's list (";", "," or line breaks between the entries) into
// its entries
func SplitAISkillList(text string) []string {
	var items []string
	for _, item := range strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == ',' || r == '\n' || r == '\r' }) {
		item = strings.TrimSpace(item)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}

// joinAISkillList writes a list in its stored form: "a; b"
func joinAISkillList(items []string) string {
	return strings.Join(items, "; ")
}

// aiDeniedTables: company tables an agent never uses, whatever its roles — the job queue
// runs routines as its users, the run log is what people check the agents by
var aiDeniedTables = map[string]bool{
	"Job_Queue":       true,
	"Job_Queue_Entry": true,
	"AI_Agent_Run":    true, // the agents' own log
}

// aiSkillTableName finds a table by its API name in any letter case
func aiSkillTableName(name string) (string, bool) {
	for _, known := range gtables.ListTableNames() {
		if strings.EqualFold(known, name) {
			return known, true
		}
	}
	return "", false
}

// aiSkillTable: the table's API name and a record of it; a global (system) table or a denied
// one is refused
func aiSkillTable(name string) (string, ftables.Table, error) {
	known, ok := aiSkillTableName(name)
	if !ok {
		return "", nil, apperrors.AISkillUnknownTable(name)
	}
	factory, _ := gtables.GetTableFactory(known)
	table := factory()
	global, ok := table.(interface{ IsGlobal() bool })
	if ok && global.IsGlobal() || aiDeniedTables[known] {
		return "", nil, apperrors.AISkillTableNotAllowed(known)
	}
	return known, table, nil
}

// aiSkillReadTables checks a Read Tables list and gives its API names
func aiSkillReadTables(text string) ([]string, error) {
	var names []string
	for _, item := range SplitAISkillList(text) {
		name, _, err := aiSkillTable(item)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// aiSkillWriteTables checks a Write Tables list: each table may be read too, and is not posted
// (ledger entries, registers) or a setup
func aiSkillWriteTables(text, readTables string) ([]string, error) {
	readable, err := aiSkillReadTables(readTables)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, item := range SplitAISkillList(text) {
		name, table, err := aiSkillTable(item)
		if err != nil {
			return nil, err
		}
		if table.IsSetupTable() || pages.GetTableMetadata().IsPosted(name) {
			return nil, apperrors.AISkillTableNotAllowed(name)
		}
		if !containsString(readable, name) {
			return nil, apperrors.AISkillWriteNotRead(name)
		}
		names = append(names, name)
	}
	return names, nil
}

// containsString: the list holds the text
func containsString(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}

// aiDeniedRoutineWords: a routine, report or function whose name holds one of these posts,
// deletes, sends or administers — left to people (Preview Posting is allowed)
var aiDeniedRoutineWords = []string{"post", "delete", "compr", "void", "issue", "unapply", "close", "adjust", "revoke",
	"install", "disable", "enable", "upload", "build", "e-mail", "email", "send", "demo", "token", "copy"}

// aiRoutineDenied: the name holds a denied word (a preview is allowed)
func aiRoutineDenied(name string) bool {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "preview") {
		return false
	}
	for _, word := range aiDeniedRoutineWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// aiOwnRoutines: the routines of the platform's own features (900–999: demo data, SIFT checks,
// security alerts, API tokens, the agents' own runs …) are never an agent's
const aiOwnRoutinesFrom, aiOwnRoutinesTo = 900, 999

// aiSkillRoutines checks a Routines list: codeunit:<id> (a runnable routine), report:<id> or
// table:<Table>.<Function> (a registered function of a table the agent may use)
func aiSkillRoutines(src ftables.Source, text string) ([]string, error) {
	var routines []string
	for _, item := range SplitAISkillList(text) {
		routine, err := aiSkillRoutine(src, item)
		if err != nil {
			return nil, err
		}
		routines = append(routines, routine)
	}
	return routines, nil
}

// aiSkillRoutine checks one entry of a Routines list and gives it in its stored form
func aiSkillRoutine(src ftables.Source, item string) (string, error) {
	kind, rest, ok := strings.Cut(item, ":")
	if !ok {
		return "", apperrors.AISkillUnknownRoutine(item)
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	rest = strings.TrimSpace(rest)
	switch kind {
	case "codeunit", "report":
		id, err := strconv.Atoi(rest)
		if err != nil {
			return "", apperrors.AISkillUnknownRoutine(item)
		}
		objectType := gtables.Object_Type.Report
		if kind == "codeunit" {
			objectType = gtables.Object_Type.Codeunit
		}
		object := gtables.NewObject(src)
		object.SetRange("type", int(objectType))
		object.SetRange("id", id)
		if !object.FindFirst() || kind == "codeunit" && !object.Runnable {
			return "", apperrors.AISkillUnknownRoutine(item)
		}
		routine := kind + ":" + strconv.Itoa(id)
		ownRoutine := kind == "codeunit" && id >= aiOwnRoutinesFrom && id <= aiOwnRoutinesTo
		if ownRoutine || aiRoutineDenied(object.Name.String()) {
			return "", apperrors.AISkillRoutineNotAllowed(routine)
		}
		return routine, nil
	case "table":
		tableName, function, ok := strings.Cut(rest, ".")
		if !ok {
			return "", apperrors.AISkillUnknownRoutine(item)
		}
		known, _, err := aiSkillTable(strings.TrimSpace(tableName))
		if err != nil {
			return "", err
		}
		routine := "table:" + known + "." + strings.TrimSpace(function)
		_, found := functions.Lookup(routine)
		if !found {
			return "", apperrors.AISkillUnknownRoutine(item)
		}
		if aiRoutineDenied(function) {
			return "", apperrors.AISkillRoutineNotAllowed(routine)
		}
		return routine, nil
	}
	return "", apperrors.AISkillUnknownRoutine(item)
}

// aiBuiltInSkill is a skill that comes with GoEasyERP
type aiBuiltInSkill struct {
	Code         string
	Description  string
	Version      int
	Instructions string
	ReadTables   []string
	WriteTables  []string
	Routines     []string
}

// EnsureBuiltInAISkills writes the built-in skills an installation does not have yet (after the
// table sync, at every start); skills there are left as they are — Reset to Default gives a
// built-in skill its text back. Built-in skills are not deleted, so a skill missing here is new.
func EnsureBuiltInAISkills(db database.Executor, dbType database.DBType) error {
	for _, builtIn := range aiBuiltInSkills {
		skill := gtables.NewAISkill(ftables.DBSource(db, "", dbType))
		if skill.Get(types.NewCode(builtIn.Code)) {
			continue
		}
		skill.Init()
		skill.Code = types.NewCode(builtIn.Code)
		setAISkillDefaults(skill, builtIn)
		err := trusted.Run(func() error { return skill.InsertOrError(false) })
		if err != nil {
			return err
		}
	}
	return nil
}

// setAISkillDefaults gives a skill the built-in skill's text and lists
func setAISkillDefaults(skill *gtables.AISkill, builtIn aiBuiltInSkill) {
	skill.Description = types.Text(builtIn.Description)
	skill.Instructions = types.Text(builtIn.Instructions)
	skill.Read_tables = types.Text(joinAISkillList(builtIn.ReadTables))
	skill.Write_tables = types.Text(joinAISkillList(builtIn.WriteTables))
	skill.Routines = types.Text(joinAISkillList(builtIn.Routines))
	skill.Built_in = true
	skill.Version = builtIn.Version
}

// builtInAISkill finds a built-in skill by its code
func builtInAISkill(code string) (aiBuiltInSkill, bool) {
	for _, builtIn := range aiBuiltInSkills {
		if strings.EqualFold(builtIn.Code, code) {
			return builtIn, true
		}
	}
	return aiBuiltInSkill{}, false
}

// AISkillResetToDefault (Reset to Default on the skill card) gives a built-in skill the text
// and lists it came with, after a question
func AISkillResetToDefault(rec *gtables.AISkill) (fcodeunits.Result, error) {
	ts := i18n.GetInstance()
	lang := fcodeunits.CurrentLanguage()
	err := aiSuperOnly(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	builtIn, ok := builtInAISkill(rec.Code.String())
	if !rec.Built_in || !ok {
		return fcodeunits.Result{}, apperrors.AISkillNotBuiltIn(rec.Code.String())
	}
	if !system.Confirm(ts.Message("AI_SKILL_RESET_CONFIRM", lang), rec.Code.String()) {
		return fcodeunits.Result{Success: true}, nil
	}
	setAISkillDefaults(rec, builtIn)
	err = rec.ModifyOrError(true)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	return fcodeunits.Result{Success: true, Refresh: true}, nil
}
