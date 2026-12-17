package apps

import (
	"fmt"
	"strings"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// A production copy for development: a copy of a production database is loaded into a
// development container (scripts/load-prod-copy.sh, or the VS Code extension's Load Production
// Copy), and the safety step here makes sure the copy cannot act like production — no scheduled
// jobs, no AI agent reading the real mailbox, no e-mail, no integration reaching it, and only
// SUPER users can log in. It then marks the database a Development Copy (table 2000000169),
// which lets DevelopmentAllowed take it for development (the development endpoint, Code
// Coverage) while those rules still hold.

// DevCopySafetyVersion is the version of the safety step's rules, kept with the copy
const DevCopySafetyVersion = 1

// DevCopyWarnDays: a copy older than this is shown with a warning to delete it (real data)
const DevCopyWarnDays = 30

// DevCopyRevokedBy is the Revoked By of the API tokens the safety step revokes
const DevCopyRevokedBy = "DEVELOPMENT COPY"

// DevCopyOptions are the safety step's settings
type DevCopyOptions struct {
	BaseID               string // the base application's id (application.yaml)
	Version              string // the base version this program is
	SourceFile           string // the dump file's name
	LoadedBy             string // who loads the copy
	AllowVersionMismatch bool   // go on although production ran another base version
}

// DevCopySummary is what the safety step did
type DevCopySummary struct {
	SourceVersion    string `json:"source_version"`
	Version          string `json:"version"`
	JobsOnHold       int    `json:"jobs_on_hold"`
	UsersDeactivated int    `json:"users_deactivated"`
	SuperUsers       int    `json:"super_users"`
	TokensRevoked    int    `json:"tokens_revoked"`
	AIAgentsStopped  int    `json:"ai_agents_stopped"`
	SMTPDisabled     bool   `json:"smtp_disabled"`
	LocalBuilder     bool   `json:"local_builder_set"`
}

// DevCopyVersionError: production ran another base version than this program
type DevCopyVersionError struct {
	SourceVersion, Version string
}

func (e *DevCopyVersionError) Error() string {
	return fmt.Sprintf("the copy comes from base version %s, this development container runs %s: set up the development container for %s first (or allow the mismatch: the code and its line numbers then differ from production's)",
		e.SourceVersion, e.Version, e.SourceVersion)
}

// PrepareDevelopmentCopy runs the safety step on a production copy, in one transaction, and
// marks the database a Development Copy; running it again is harmless. It writes without the
// tables' triggers (a production record that a newer field rule would refuse must not stop it)
// and sets what their triggers would: a deactivated user's Sessions Valid From. The server is
// not running while it runs, so no session cache needs telling.
func PrepareDevelopmentCopy(db database.Executor, dbType database.DBType, opts DevCopyOptions) (DevCopySummary, error) {
	var summary DevCopySummary
	err := trusted.Run(func() error { // a command of the server's administrator: no user
		var err error
		summary, err = prepareDevelopmentCopy(db, dbType, opts)
		return err
	})
	return summary, err
}

func prepareDevelopmentCopy(db database.Executor, dbType database.DBType, opts DevCopyOptions) (DevCopySummary, error) {
	var summary DevCopySummary
	summary.Version = opts.Version
	src := ftables.DBSource(db, "", dbType)

	// the base version production ran: its Installed App row, as production last wrote it
	baseApp := gtables.NewInstalledApp(src)
	if baseApp.Get(types.NewText(opts.BaseID)) {
		summary.SourceVersion = baseApp.Version.String()
	}
	if summary.SourceVersion != opts.Version && !opts.AllowVersionMismatch {
		return summary, &DevCopyVersionError{SourceVersion: summary.SourceVersion, Version: opts.Version}
	}

	tx, err := ftables.BeginTransaction(db)
	if err != nil {
		return summary, err
	}
	err = prepareDevCopy(tx, dbType, opts, &summary)
	if err != nil {
		_ = ftables.Rollback(tx)
		return summary, err
	}
	err = ftables.Commit(tx)
	if err != nil {
		return summary, err
	}
	return summary, nil
}

func prepareDevCopy(tx database.Executor, dbType database.DBType, opts DevCopyOptions, summary *DevCopySummary) error {
	src := ftables.DBSource(tx, "", dbType)
	var err error

	// every company's Job Queue entries On Hold: nothing runs by itself
	var companies []string
	company := gtables.NewCompany(src)
	for found := company.FindSet(); found; found = company.Next() {
		companies = append(companies, company.Name.String())
	}
	for _, name := range companies {
		n, err := devCopyJobsOnHold(ftables.DBSource(tx, name, dbType))
		if err != nil {
			return fmt.Errorf("company %s: %w", name, err)
		}
		summary.JobsOnHold += n
	}

	// AI agents stopped (they would read and answer the real mailbox)
	summary.AIAgentsStopped, err = devCopyStopAIAgents(src)
	if err != nil {
		return err
	}

	// e-mail off: no Send by E-mail, no notifications
	summary.SMTPDisabled, err = devCopyDisableSMTP(src)
	if err != nil {
		return err
	}

	// API tokens revoked: integrations must not reach the copy
	summary.TokensRevoked, err = devCopyRevokeTokens(src)
	if err != nil {
		return err
	}

	// only users with SUPER can log in
	summary.UsersDeactivated, summary.SuperUsers, err = devCopyDeactivateUsers(src)
	if err != nil {
		return err
	}

	// the development container's own builder builds the installed apps (as their pinned
	// commits); with CI Pipeline the base program would drop the apps' rows
	setup := gtables.NewAppBuildSetup(src)
	if setup.Get(types.NewCode("")) && setup.Builds_by != gtables.AppBuildSetup_Builds_by.LocalBuilder {
		setup.Builds_by = gtables.AppBuildSetup_Builds_by.LocalBuilder
		err = setup.ModifyOrError(false)
		if err != nil {
			return err
		}
		summary.LocalBuilder = true
	}

	// the mark: this database is a development copy
	marker := gtables.NewDevelopmentCopy(src)
	exists := marker.Get(types.NewCode(""))
	marker.Loaded_at = types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	marker.Loaded_by = types.NewText(opts.LoadedBy)
	marker.Source_file = types.NewText(opts.SourceFile)
	marker.Source_version = types.NewCode(summary.SourceVersion)
	marker.Safety_version = DevCopySafetyVersion
	marker.Jobs_on_hold = summary.JobsOnHold
	marker.Users_deactivated = summary.UsersDeactivated
	marker.Tokens_revoked = summary.TokensRevoked
	marker.Ai_agents_stopped = summary.AIAgentsStopped
	if exists {
		err = marker.ModifyOrError(false)
	} else {
		err = marker.InsertOrError(false)
	}
	if err != nil {
		return err
	}
	recordAdministration(fmt.Sprintf("development copy prepared from %s (base %s): %d jobs on hold, %d users deactivated, %d tokens revoked, %d AI agents stopped",
		opts.SourceFile, summary.SourceVersion, summary.JobsOnHold, summary.UsersDeactivated, summary.TokensRevoked, summary.AIAgentsStopped))
	return nil
}

// devCopyJobsOnHold puts a company's Job Queue entries On Hold
func devCopyJobsOnHold(src ftables.Source) (int, error) {
	// the keys first: one connection, no query while the list is read
	var nos []string
	job := gtables.NewJobQueue(src)
	for found := job.FindSet(); found; found = job.Next() {
		if job.Status != gtables.JobQueue_Status.OnHold {
			nos = append(nos, job.No.String())
		}
	}
	for _, no := range nos {
		job = gtables.NewJobQueue(src)
		err := job.GetOrError(types.NewCode(no))
		if err != nil {
			return 0, err
		}
		job.Status = gtables.JobQueue_Status.OnHold
		err = job.ModifyOrError(false)
		if err != nil {
			return 0, err
		}
	}
	return len(nos), nil
}

// devCopyStopAIAgents makes every AI agent inactive and dry run
func devCopyStopAIAgents(src ftables.Source) (int, error) {
	var users []string
	agent := gtables.NewAIAgent(src)
	for found := agent.FindSet(); found; found = agent.Next() {
		if agent.Active || !agent.Dry_run {
			users = append(users, agent.User_id.String())
		}
	}
	for _, user := range users {
		agent = gtables.NewAIAgent(src)
		err := agent.GetOrError(types.NewCode(user))
		if err != nil {
			return 0, err
		}
		agent.Active = false
		agent.Dry_run = true
		err = agent.ModifyOrError(false)
		if err != nil {
			return 0, err
		}
	}
	return len(users), nil
}

// devCopyDisableSMTP switches e-mail off and clears its password (production's key encrypted it)
func devCopyDisableSMTP(src ftables.Source) (bool, error) {
	smtp := gtables.NewSMTPSetup(src)
	if !smtp.Get(types.NewCode("")) {
		return false, nil
	}
	if !smtp.Enabled && smtp.Password.String() == "" {
		return false, nil
	}
	smtp.Enabled = false
	smtp.Password = types.NewText("")
	err := smtp.ModifyOrError(false)
	if err != nil {
		return false, err
	}
	return true, nil
}

// devCopyRevokeTokens revokes every API token not revoked yet
func devCopyRevokeTokens(src ftables.Source) (int, error) {
	var ids []string
	token := gtables.NewAPIToken(src)
	for found := token.FindSet(); found; found = token.Next() {
		if !token.Revoked {
			ids = append(ids, token.Token_id.String())
		}
	}
	now := types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	for _, id := range ids {
		token = gtables.NewAPIToken(src)
		err := token.GetOrError(types.NewCode(id))
		if err != nil {
			return 0, err
		}
		token.Revoked = true
		token.Revoked_at = now
		token.Revoked_by = types.NewCode(DevCopyRevokedBy)
		err = token.ModifyOrError(false)
		if err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// devCopyDeactivateUsers deactivates every user who is not SUPER in some company, and every
// API-only or AI agent user; the SUPER users keep their production passwords
func devCopyDeactivateUsers(src ftables.Source) (int, int, error) {
	super := devCopySuperUsers(src)
	now := types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	var ids []string
	superUsers := 0
	user := gtables.NewUser(src)
	for found := user.FindSet(); found; found = user.Next() {
		person := user.Kind == gtables.User_Kind.Person
		canLogIn := person && super[strings.ToUpper(user.User_id.String())]
		if canLogIn {
			superUsers++
		}
		if user.Active && !canLogIn {
			ids = append(ids, user.User_id.String())
		}
	}
	for _, id := range ids {
		user = gtables.NewUser(src)
		err := user.GetOrError(types.NewCode(id))
		if err != nil {
			return 0, 0, err
		}
		user.Active = false
		user.Sessions_valid_from = now
		err = user.ModifyOrError(false)
		if err != nil {
			return 0, 0, err
		}
	}
	return len(ids), superUsers, nil
}

// devCopySuperUsers: the users with a SUPER membership (in any company or all companies)
func devCopySuperUsers(src ftables.Source) map[string]bool {
	super := map[string]bool{}
	member := gtables.NewUserMember(src)
	member.SetRange("role_id", session.SuperRole)
	for found := member.FindSet(); found; found = member.Next() {
		super[strings.ToUpper(member.User_id.String())] = true
	}
	return super
}

// DevelopmentCopy is the copy this database is (nil: not a development copy)
func DevelopmentCopy(db database.Executor, dbType database.DBType) *gtables.DevelopmentCopy {
	marker := gtables.NewDevelopmentCopy(ftables.DBSource(db, "", dbType))
	if !marker.Get(types.NewCode("")) {
		return nil
	}
	return marker
}

// devCopyStillSafe: the safety step's rules still hold on the copy — no active user who cannot
// log in to a copy, no active AI agent, no API token in use; reason says which one does not
func devCopyStillSafe(src ftables.Source) (bool, string) {
	super := devCopySuperUsers(src)
	user := gtables.NewUser(src)
	user.SetRange("active", true)
	for found := user.FindSet(); found; found = user.Next() {
		person := user.Kind == gtables.User_Kind.Person
		if !person || !super[strings.ToUpper(user.User_id.String())] {
			return false, fmt.Sprintf("development copy: user %s is active and is not a SUPER user", user.User_id.String())
		}
	}
	agent := gtables.NewAIAgent(src)
	agent.SetRange("active", true)
	if !agent.IsEmpty() {
		return false, "development copy: an AI agent is active"
	}
	token := gtables.NewAPIToken(src)
	token.SetRange("revoked", false)
	if !token.IsEmpty() {
		return false, "development copy: an API token is not revoked"
	}
	return true, ""
}
