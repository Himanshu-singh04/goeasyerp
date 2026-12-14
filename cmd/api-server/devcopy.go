package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	blmigrations "github.com/hansjlachmann/goeasyerp/backend/business-logic/migrations"
	bltables "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/company"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// commandPrepareDevCopy is the one-shot command that runs the safety step on a production copy
// loaded into a development container (scripts/load-prod-copy.sh, the VS Code extension's Load
// Production Copy): `api-server prepare-dev-copy [--source-file NAME] [--loaded-by NAME]
// [--allow-version-mismatch] [--json]`. It runs the migrations and the table sync as a start
// would, then the safety step (business-logic/apps/devcopy.go), and exits — 0 done, 1 refused
// or failed. With --json the last line of its output is the summary as JSON (the extension
// reads it).
const commandPrepareDevCopy = "prepare-dev-copy"

// devCopyResult is the --json line
type devCopyResult struct {
	OK      bool                   `json:"ok"`
	Error   string                 `json:"error,omitempty"`
	Summary *blapps.DevCopySummary `json:"summary,omitempty"`
}

// runPrepareDevCopy runs the command; the exit code
func runPrepareDevCopy(args []string, out io.Writer) int {
	flags := flag.NewFlagSet(commandPrepareDevCopy, flag.ContinueOnError)
	flags.SetOutput(out)
	sourceFile := flags.String("source-file", "", "the dump file's name (kept with the copy)")
	loadedBy := flags.String("loaded-by", "", "who loads the copy (default: the user running it)")
	allowMismatch := flags.Bool("allow-version-mismatch", false, "go on although production ran another base version")
	asJSON := flags.Bool("json", false, "end with the summary as one JSON line")
	if err := flags.Parse(args); err != nil {
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(out, "Refused: %v\n", err)
		if *asJSON {
			line, _ := json.Marshal(devCopyResult{Error: err.Error()})
			fmt.Fprintln(out, string(line))
		}
		return 1
	}

	summary, err := prepareDevCopy(*sourceFile, *loadedBy, *allowMismatch)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "✓ Development copy prepared (base %s): %d jobs put On Hold, %d users deactivated (%d SUPER users can log in), %d API tokens revoked, %d AI agents stopped",
		summary.SourceVersion, summary.JobsOnHold, summary.UsersDeactivated, summary.SuperUsers, summary.TokensRevoked, summary.AIAgentsStopped)
	if summary.SMTPDisabled {
		fmt.Fprint(out, ", e-mail switched off")
	}
	if summary.LocalBuilder {
		fmt.Fprint(out, ", App Build Setup set to the local builder")
	}
	fmt.Fprintln(out)
	if summary.SuperUsers == 0 {
		fmt.Fprintln(out, "WARNING: the copy has no SUPER user who can log in")
	}
	if *asJSON {
		line, _ := json.Marshal(devCopyResult{OK: true, Summary: &summary})
		fmt.Fprintln(out, string(line))
	}
	return 0
}

// prepareDevCopy opens the development container's database and runs the safety step
func prepareDevCopy(sourceFile, loadedBy string, allowMismatch bool) (blapps.DevCopySummary, error) {
	var summary blapps.DevCopySummary
	// only a server set up for development (the development compose file sets it): a production
	// installation is never prepared by a mistyped command
	if !blapps.DevelopmentRequested() {
		return summary, fmt.Errorf("%s is set only in a development container (%s=true)", commandPrepareDevCopy, blapps.EnvDevEndpoint)
	}
	config, ok := database.ServerConfigFromEnv()
	if !ok {
		return summary, errors.New("a development copy is a PostgreSQL database (DB_HOST is not set)")
	}
	base, err := fapps.LoadBase()
	if err != nil {
		return summary, fmt.Errorf("the base application: %w", err)
	}
	db, err := database.CreateOrOpenPostgresDatabase(config)
	if err != nil {
		return summary, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer func() { _ = db.CloseDatabase() }()

	// the migrations and the table sync, as the start does (nothing to do when the copy is of
	// this version); a copy always has its companies — none is created
	registry := objects.NewObjectRegistry()
	records := gtables.NewRecords()
	ids := make([]int, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if err := registry.RegisterTable(id, records[id]); err != nil {
			return summary, fmt.Errorf("register table %d: %w", id, err)
		}
	}
	companyMgr := company.NewManagerWithMigrations(db, registry, blmigrations.GetAll())
	existing, _ := companyMgr.ListCompanies()
	if len(existing) == 0 {
		return summary, errors.New("the database has no company: is the copy loaded?")
	}
	enter, _ := startupCompany(strings.TrimSpace(os.Getenv("COMPANY_NAME")), existing)
	if err := companyMgr.EnterCompany(enter); err != nil {
		return summary, fmt.Errorf("enter company %s: %w", enter, err)
	}

	if sourceFile != "" {
		sourceFile = filepath.Base(sourceFile)
	}
	if loadedBy == "" {
		loadedBy = os.Getenv("USER")
	}
	if loadedBy == "" {
		loadedBy = "development container"
	}
	// the security event of the safety step, written before the command ends
	stopSecurityLog := securitylog.Start(bltables.SecurityEventWriter(db.GetConnection(), db.GetDBType()))
	defer stopSecurityLog()
	return blapps.PrepareDevelopmentCopy(db.GetConnection(), db.GetDBType(), blapps.DevCopyOptions{
		BaseID: base.ID, Version: base.Version, SourceFile: sourceFile, LoadedBy: loadedBy,
		AllowVersionMismatch: allowMismatch,
	})
}

// logDevelopmentCopy names the production copy at every start of a server on one, and warns
// once it is older than blapps.DevCopyWarnDays (it holds real data: delete it when done)
func logDevelopmentCopy(db database.Executor, dbType database.DBType) {
	copyOf := blapps.DevelopmentCopy(db, dbType)
	if copyOf == nil {
		return
	}
	loaded := copyOf.Loaded_at.Time
	fmt.Printf("✓ Development copy of production (base %s, %s), loaded %s by %s\n", copyOf.Source_version.String(),
		copyOf.Source_file.String(), loaded.Format("2006-01-02 15:04"), copyOf.Loaded_by.String())
	days := int(time.Since(loaded).Hours() / 24)
	if days > blapps.DevCopyWarnDays {
		log.Printf("WARNING: this development copy of production was loaded %d days ago and holds real data: delete it when done (docker compose down -v)", days)
	}
}
