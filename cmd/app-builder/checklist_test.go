package main

import (
	"database/sql"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
)

// The builder takes only what the administrators allow, whatever the build list says
func TestCheckBuildList(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, q := range []string{
		`CREATE TABLE "App_Build_Setup" (allowed_repositories TEXT, allowed_go_modules TEXT)`,
		`CREATE TABLE "Installed_App" (app_id TEXT, source TEXT)`,
		`CREATE TABLE "App_Audit_Exception" (app_id TEXT, version TEXT, source_id TEXT, rule TEXT, finding_key TEXT)`,
		`INSERT INTO "Installed_App" VALUES ('old', 'https://github.com/former/app/tree/v1'), ('none', NULL)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	w := &worker{db: db}
	check := func(list fapps.BuildList, upgrade bool) error {
		t.Helper()
		policy, err := w.readPolicy()
		if err != nil {
			t.Fatal(err)
		}
		return checkBuildList(list, upgrade, policy, &buildLog{})
	}
	git := func(id, repository string, exceptions ...fapps.AuditException) fapps.BuildList {
		return fapps.BuildList{Apps: []fapps.BuildApp{{ID: id, Name: id, Version: "1.0.0", Source: fapps.SourceGit,
			Repository: repository, Commit: "c1", AuditExceptions: exceptions}}}
	}
	refused := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	const own = "https://github.com/example/app"
	refused("no setup", check(git("a", own), false), "Allowed Repositories")
	if _, err := db.Exec(`INSERT INTO "App_Build_Setup" VALUES ('example', 'example.com/a')`); err != nil {
		t.Fatal(err)
	}
	if err := check(git("a", own), false); err != nil {
		t.Errorf("an allowed repository: %v", err)
	}
	refused("another owner", check(git("a", "https://github.com/stranger/app"), false), "Allowed Repositories")
	refused("no address", check(git("a", "file:///etc"), false), "a 1.0.0")
	// a new base version builds the installed apps again, from where they are installed only
	refused("a request of a user", check(git("old", "https://github.com/former/app"), false), "Allowed Repositories")
	if err := check(git("old", "https://github.com/former/app"), true); err != nil {
		t.Errorf("an upgrade: %v", err)
	}
	refused("an upgrade from elsewhere", check(git("old", "https://github.com/stranger/app"), true), "Allowed Repositories")
	refused("an upgrade of an app not installed", check(git("new", "https://github.com/former/app"), true), "Allowed Repositories")

	refused("a module", check(fapps.BuildList{AllowedGoModules: []string{"example.com/a", "example.com/b"}}, false), "example.com/b")
	if err := check(fapps.BuildList{AllowedGoModules: []string{"example.com/a"}}, false); err != nil {
		t.Errorf("an allowed module: %v", err)
	}

	finding := fapps.AuditException{Rule: "import", Key: "os"}
	refused("an approval nobody gave", check(git("a", own, finding), false), "App Audit Exceptions")
	if _, err := db.Exec(`INSERT INTO "App_Audit_Exception" VALUES ('a', '1.0.0', 'c1', 'import', 'os')`); err != nil {
		t.Fatal(err)
	}
	if err := check(git("a", own, finding), false); err != nil {
		t.Errorf("an approved finding: %v", err)
	}
	refused("another app's approval", check(git("b", own, finding), false), "App Audit Exceptions")
	if err := check(fapps.BuildList{Apps: []fapps.BuildApp{{ID: "p", Source: fapps.SourcePackage, PackageSHA256: "x"}}}, false); err != nil {
		t.Errorf("a package: %v", err)
	}
}
