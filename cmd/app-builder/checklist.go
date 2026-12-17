package main

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/themes"
)

// buildPolicy is what the administrators allow builds to take, read by the builder itself: a
// build list is a row in the database, and a row alone must not decide what is built
type buildPolicy struct {
	repositories string   // App Build Setup: Allowed Repositories
	goModules    []string // App Build Setup: Allowed Go Modules
	// installed: the repository of each installed app (by its id) — what a Base Upgrade builds
	// again although the repository is no longer on the list
	installed map[string]string
	// approved reports whether an administrator approved a finding for an app's exact source (App
	// Audit Exception)
	approved func(app fapps.BuildApp, e fapps.AuditException) (bool, error)
}

// checkBuildList refuses a build list that takes more than the policy allows, before anything of
// it is fetched: a repository not on the list, a Go module not allowed, an audit finding nobody
// approved
func checkBuildList(list fapps.BuildList, upgrade bool, policy buildPolicy, log *buildLog) error {
	for _, module := range list.AllowedGoModules {
		if !slices.Contains(policy.goModules, module) {
			return fmt.Errorf("the build list allows the Go module %s, App Build Setup does not", module)
		}
	}
	for _, app := range list.Apps {
		if app.Source != fapps.SourcePackage {
			repo, err := themes.ParseRepoURL(app.Repository)
			if err != nil {
				return fmt.Errorf("%s %s: %w", app.Name, app.Version, err)
			}
			if !fapps.RepositoryAllowed(policy.repositories, repo.Owner, repo.Name) {
				if !upgrade || !sameRepository(policy.installed[app.ID], repo) {
					return fmt.Errorf("%s %s: the repository %s/%s is not in Allowed Repositories (App Build Setup)", app.Name, app.Version, repo.Owner, repo.Name)
				}
				log.Printf("   %s: %s/%s is not in Allowed Repositories any more — built for the new version because the app is installed from it", app.Name, repo.Owner, repo.Name)
			}
		}
		for _, e := range app.AuditExceptions {
			ok, err := policy.approved(app, e)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%s %s: the build list names an approved finding (%s: %s) that is not in App Audit Exceptions", app.Name, app.Version, e.Rule, e.Key)
			}
		}
	}
	return nil
}

// sameRepository: the address is of this repository
func sameRepository(address string, repo themes.Repo) bool {
	other, err := themes.ParseRepoURL(address)
	return err == nil && strings.EqualFold(other.Owner, repo.Owner) && strings.EqualFold(other.Name, repo.Name)
}

// readPolicy reads the policy from the server's database
func (w *worker) readPolicy() (buildPolicy, error) {
	policy := buildPolicy{installed: map[string]string{}}
	var repositories, modules sql.NullString
	err := w.db.QueryRow(`SELECT allowed_repositories, allowed_go_modules FROM "App_Build_Setup"`).Scan(&repositories, &modules)
	if err != nil && !errors.Is(err, sql.ErrNoRows) { // no row: never saved, nothing allowed
		return policy, fmt.Errorf("reading App Build Setup: %w", err)
	}
	policy.repositories = repositories.String
	policy.goModules = fapps.ParseGoModules(modules.String)
	rows, err := w.db.Query(`SELECT app_id, source FROM "Installed_App"`)
	if err != nil {
		return policy, fmt.Errorf("reading Installed Apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, source sql.NullString
		err = rows.Scan(&id, &source)
		if err != nil {
			return policy, err
		}
		policy.installed[id.String] = source.String
	}
	err = rows.Err()
	if err != nil {
		return policy, err
	}
	policy.approved = func(app fapps.BuildApp, e fapps.AuditException) (bool, error) {
		var n int
		err := w.db.QueryRow(`SELECT COUNT(*) FROM "App_Audit_Exception"
			WHERE app_id = $1 AND version = $2 AND source_id = $3 AND rule = $4 AND finding_key = $5`,
			app.ID, app.Version, app.SourceID(), e.Rule, e.Key).Scan(&n)
		if err != nil {
			return false, fmt.Errorf("reading App Audit Exceptions: %w", err)
		}
		return n > 0, nil
	}
	return policy, nil
}
