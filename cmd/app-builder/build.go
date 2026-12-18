package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/appaudit"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/appbundle"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
)

// Building a bundle: the base source (the builder image's copy of the base release) is copied
// to a work folder, the apps of the build list are put into its apps folder — cloned from their
// Git repository at their tag, or unpacked from their uploaded package —, merged into the base
// as the base's Dockerfile does (extmerge, tablegen), and the server program is built; the
// program, the merged definitions and translations and build.json become the bundle.

// fetcher gets an app of the build list into dest (the app's folder: its application.yaml at
// the top)
type fetcher interface {
	Fetch(ctx context.Context, app fapps.BuildApp, dest string, log io.Writer) error
}

// buildLog collects a build's output (at most logMax; the end is kept when it is longer) and
// takes secrets out of it
type buildLog struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	secrets []string
	// audits: the app audit of each app (App Build: Audit Reports)
	audits []*appaudit.Record
}

// addAudit keeps an audit report of the app (its record made by the first)
func (l *buildLog) addAudit(app fapps.BuildApp, report *appaudit.Report) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.audits {
		if r.AppID == app.ID {
			r.Reports = append(r.Reports, report)
			return
		}
	}
	l.audits = append(l.audits, &appaudit.Record{AppID: app.ID, Name: app.Name, Version: app.Version,
		SourceID: app.SourceID(), Reports: []*appaudit.Report{report}})
}

// auditReports: the audits as App Build keeps them (nil: none)
func (l *buildLog) auditReports() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.audits) == 0 {
		return nil
	}
	data, err := json.Marshal(l.audits)
	if err != nil {
		return nil
	}
	return data
}

const logMax = 1 << 20

func (l *buildLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(p)
	if l.buf.Len() > 2*logMax {
		keep := l.buf.Bytes()[l.buf.Len()-logMax:]
		l.buf = *bytes.NewBuffer(append([]byte("…\n"), keep...))
	}
	return len(p), nil
}

func (l *buildLog) Printf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(l, format+"\n", args...)
}

// Bytes: the log, secrets replaced
func (l *buildLog) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.buf.Bytes()
	if l.buf.Len() > logMax {
		out = append([]byte("…\n"), out[l.buf.Len()-logMax:]...)
	}
	text := string(out)
	for _, s := range l.secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "***")
		}
	}
	return []byte(text)
}

// auditApp runs the app audit on a fetched app with the build list's allowed modules and the
// exceptions approved for its exact source; the report goes into the build's log
func auditApp(app fapps.BuildApp, dir string, allowedModules []string, log *buildLog) error {
	opts := appaudit.Options{AllowedModules: allowedModules}
	for _, e := range app.AuditExceptions {
		opts.Exceptions = append(opts.Exceptions, appaudit.Exception{Rule: e.Rule, Key: e.Key})
	}
	report, err := appaudit.AuditDir(app.Name+" "+app.Version, dir, opts)
	if err != nil {
		return fmt.Errorf("%s %s: the app audit: %w", app.Name, app.Version, err)
	}
	log.addAudit(app, report)
	log.Printf("%s   (source %s; app id %s)", strings.TrimRight(report.Text(), "\n"), app.SourceID(), app.ID)
	if !report.Passed() {
		return fmt.Errorf("%s %s did not pass the app audit: %d finding(s) refused (see the report in the log; a SUPER user can approve a finding for this source in App Audit Exceptions)",
			app.Name, app.Version, len(report.Findings)-report.Excepted())
	}
	return nil
}

// checkVulnerabilities runs govulncheck on each app that requires modules besides the base, in
// the merged build tree src (S55 rule 5: appaudit.AuditVulnerabilities); a known vulnerability
// the app's code calls in such a module fails the build unless approved for the app's source
func (b *builder) checkVulnerabilities(ctx context.Context, src string, list fapps.BuildList, log *buildLog) error {
	baseGoMod, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return err
	}
	run := b.vulns
	if run == nil {
		run = appaudit.Govulncheck
	}
	for _, app := range list.Apps {
		dir := filepath.Join(src, "apps", app.ID)
		appGoMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if errors.Is(err, os.ErrNotExist) {
			continue // no Go code
		}
		if err != nil {
			return err
		}
		opts := appaudit.Options{}
		for _, e := range app.AuditExceptions {
			opts.Exceptions = append(opts.Exceptions, appaudit.Exception{Rule: e.Rule, Key: e.Key})
		}
		report, err := appaudit.AuditVulnerabilities(ctx, app.Name+" "+app.Version, dir, appGoMod, baseGoMod, opts, run)
		if err != nil {
			return fmt.Errorf("%s %s: checking for known vulnerabilities: %w", app.Name, app.Version, err)
		}
		if report == nil {
			log.Printf("   %s %s requires no module besides the base: no known vulnerabilities of its own to check", app.Name, app.Version)
			continue
		}
		log.addAudit(app, report)
		log.Printf("%s   (source %s; app id %s)", strings.TrimRight(report.Text(), "\n"), app.SourceID(), app.ID)
		if !report.Passed() {
			return fmt.Errorf("%s %s calls code with known vulnerabilities: %d finding(s) refused (see the log; update the module, or a SUPER user approves the finding for this source in App Audit Exceptions)",
				app.Name, app.Version, len(report.Findings)-report.Excepted())
		}
	}
	return nil
}

// typeCheck runs the app audit's type check on each app in the merged build tree src: every
// name of the base an app uses must be part of the app API, no go statements, no record
// sources of the app's own; a finding fails the build unless approved for the app's source
func (b *builder) typeCheck(ctx context.Context, src string, list fapps.BuildList, log *buildLog) error {
	// built as the server program is (-trimpath, no cgo), so its compile reuses the packages
	env := append([]string{"CGO_ENABLED=0", "GOFLAGS=-trimpath"}, b.env...)
	for _, app := range list.Apps {
		opts := appaudit.Options{}
		for _, e := range app.AuditExceptions {
			opts.Exceptions = append(opts.Exceptions, appaudit.Exception{Rule: e.Rule, Key: e.Key})
		}
		report, err := appaudit.TypeCheck(ctx, app.Name+" "+app.Version, src, filepath.Join(src, "apps", app.ID), env, opts)
		if err != nil {
			return fmt.Errorf("%s %s: the app audit's type check: %w", app.Name, app.Version, err)
		}
		if report == nil {
			continue // no Go code
		}
		log.addAudit(app, report)
		log.Printf("%s   (type check; source %s; app id %s)", strings.TrimRight(report.Text(), "\n"), app.SourceID(), app.ID)
		if !report.Passed() {
			return fmt.Errorf("%s %s did not pass the app audit's type check: %d finding(s) refused (see the report in the log; a SUPER user can approve a finding for this source in App Audit Exceptions)",
				app.Name, app.Version, len(report.Findings)-report.Excepted())
		}
	}
	return nil
}

// builder builds bundles
type builder struct {
	baseSource string // the base release's source
	buildsDir  string // the builds volume
	workDir    string // where builds are made (temporary folders)
	fetch      fetcher
	env        []string // extra environment of the go commands
	// vulns runs govulncheck (nil: the govulncheck program; tests replace it)
	vulns appaudit.VulnRunner
}

// build builds the bundle of build no from the build list and returns the program's SHA-256
func (b *builder) build(ctx context.Context, no int, list fapps.BuildList, log *buildLog) (string, error) {
	start := time.Now()
	work, err := os.MkdirTemp(b.workDir, fmt.Sprintf("app-build-%d-", no))
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }()
	src := filepath.Join(work, "base")
	log.Printf("== Build %d: base %s, %d app(s)", no, list.Base.Version, len(list.Apps))
	steps := &stepTimer{log: log}
	steps.start("copy", "Copying the base source")
	err = copyTree(b.baseSource, src, skipSource)
	if err != nil {
		return "", fmt.Errorf("copying the base source: %w", err)
	}

	if len(list.Apps) > 0 {
		appsDir := filepath.Join(src, "apps")
		steps.start("fetch", "Fetching the apps")
		for _, app := range list.Apps {
			log.Printf("   %s %s (%s)", app.Name, app.Version, app.Source)
			dest := filepath.Join(appsDir, app.ID)
			err = b.fetch.Fetch(ctx, app, dest, log)
			if err != nil {
				return "", fmt.Errorf("%s %s: %w", app.Name, app.Version, err)
			}
			got, err := fapps.Load(filepath.Join(dest, "application.yaml"))
			if err != nil {
				return "", fmt.Errorf("%s %s: %w", app.Name, app.Version, err)
			}
			if got.ID != app.ID || got.Version != app.Version {
				return "", fmt.Errorf("%s: the source holds %s %s, not version %s of this app", app.Name, got.ID, got.Version, app.Version)
			}
			// the app audit (S55): nothing of an app that fails it is merged or compiled
			err = auditApp(app, dest, list.AllowedGoModules, log)
			if err != nil {
				return "", err
			}
		}
		steps.start("merge", "Merging the apps into the base")
		err = b.run(ctx, src, log, "go", "run", "./tools/extmerge", "--core", "backend/definitions", "--apps", "apps",
			"--output", "merged", "--translations", "translations", "--translations-output", "merged-translations", "--go-root", ".")
		if err != nil {
			return "", err
		}
		for _, swap := range [][2]string{{"merged", "backend/definitions"}, {"merged-translations", "translations"}} {
			err = os.RemoveAll(filepath.Join(src, swap[1]))
			if err != nil {
				return "", err
			}
			err = os.Rename(filepath.Join(src, swap[0]), filepath.Join(src, swap[1]))
			if err != nil {
				return "", err
			}
		}
		steps.start("generate", "Generating the table code")
		err = b.run(ctx, src, log, "go", "generate", "./backend/generated/tables")
		if err != nil {
			return "", err
		}
		// what the apps' code uses of the base, with Go's type information (S67, S68): in the
		// merged tree, where the apps' code compiles
		steps.start("typecheck", "Checking the apps' code against the app API")
		err = b.typeCheck(ctx, src, list, log)
		if err != nil {
			return "", err
		}
		// known vulnerabilities in the modules the apps bring in (S55): in the merged tree, as the
		// apps' code compiles only there; nothing is compiled when an app fails
		steps.start("vulncheck", "Checking the apps' modules for known vulnerabilities")
		err = b.checkVulnerabilities(ctx, src, list, log)
		if err != nil {
			return "", err
		}
	}

	steps.start("compile", "Building the server program")
	ldflags := "-X github.com/hansjlachmann/goeasyerp/backend/api.Version=" + list.Base.Version
	args := []string{"build", "-trimpath", "-ldflags=" + ldflags}
	memArgs, memEnv := lowMemoryBuild(os.Getenv)
	args = append(args, memArgs...)
	coverArgs, coverSources, err := coverageBuild(os.Getenv, src, list)
	if err != nil {
		return "", err
	}
	if len(coverArgs) > 0 {
		log.Printf("   a coverage build (%s=true): business logic and the apps' code instrumented for Code Coverage", EnvCoverage)
	}
	args = append(args, coverArgs...)
	debugArgs, debugger, refused, err := debugBuild(os.Getenv, src, list)
	if err != nil {
		return "", err
	}
	if len(debugArgs) > 0 {
		log.Printf("   a debug build (asked by the publish): business logic, foundation, API and the apps' code without optimizations, for the debugger")
	}
	if refused {
		log.Printf("   a debug build was asked for, but this builder does not make them (%s is not true: only the development container) — a normal build", EnvDebug)
	}
	args = append(args, debugArgs...)
	args = append(args, "-o", appbundle.BinaryName, "./cmd/api-server")
	err = b.runEnv(ctx, src, log, memEnv, "go", args...)
	if err != nil {
		return "", err
	}

	// the bundle: written next to its place, then renamed into it
	steps.start("bundle", "Writing the bundle")
	final := appbundle.Dir(b.buildsDir, no)
	tmp := final + ".tmp"
	_ = os.RemoveAll(tmp)
	err = os.MkdirAll(tmp, 0o755)
	if err != nil {
		return "", err
	}
	for _, f := range []string{appbundle.BinaryName, "go.mod", "LICENSE", "THIRD_PARTY_NOTICES"} {
		err = copyFile(filepath.Join(src, f), filepath.Join(tmp, f))
		// the licence files are optional; the program and the go.mod marker are not
		optional := f != appbundle.BinaryName && f != "go.mod"
		if err != nil && (!errors.Is(err, os.ErrNotExist) || !optional) {
			return "", err
		}
	}
	for _, d := range []string{"backend/definitions", "translations"} {
		err = copyTree(filepath.Join(src, d), filepath.Join(tmp, d), nil)
		if err != nil {
			return "", err
		}
	}
	// a coverage build: the counted source files as built, so Code Coverage shows each line's
	// text from exactly the code that ran
	err = copyCoverageSources(tmp, coverSources)
	if err != nil {
		return "", err
	}
	// a debug build: the debugger and the source only the build has, so the developer's
	// debugger shows every file it steps into
	if len(debugArgs) > 0 {
		err = copyDebugFiles(tmp, src, debugger)
		if err != nil {
			return "", err
		}
	}
	sha, err := appbundle.FileSHA256(filepath.Join(tmp, appbundle.BinaryName))
	if err != nil {
		return "", err
	}
	err = appbundle.WriteManifest(tmp, &appbundle.Manifest{BuildNo: no, BaseVersion: list.Base.Version, Apps: list.Apps,
		BinarySHA256: sha, BuiltAt: time.Now().UTC().Format(time.RFC3339), Debug: len(debugArgs) > 0, StartWatch: true})
	if err != nil {
		return "", err
	}
	// the program starts (its apps' init and Register run): a build whose program stops while
	// it starts fails here instead of in the server
	steps.start("check-start", "Starting the program once")
	err = checkStart(ctx, tmp, log)
	if err != nil {
		return "", err
	}
	_ = os.RemoveAll(final)
	err = os.Rename(tmp, final)
	if err != nil {
		return "", err
	}
	steps.stop()
	log.Printf("== Built in %s (%s): %s", time.Since(start).Round(time.Second), steps.summary(), sha)
	return sha, nil
}

// EnvLowMemory: "false" builds with Go's defaults — a machine with memory to spare, e.g. a
// developer's workstation running the development container (docker-compose.dev.yml)
const EnvLowMemory = "APP_BUILD_LOW_MEMORY"

// lowMemoryBuild: the go build flags and environment that keep a build within a small server's
// memory — fewer packages compiled at a time and the compiler's garbage collected more often.
// The generated table code is one package per table (tools/tablegen), so no package needs much
// memory on its own any more (one package of all tables needed about 8 GB with Go's defaults;
// split, a whole build peaks near 1.2 GB). What the operator sets in the builder's environment
// wins: GOFLAGS with -p, and GOGC; APP_BUILD_LOW_MEMORY=false leaves both to Go.
func lowMemoryBuild(getenv func(string) string) (args, env []string) {
	if strings.EqualFold(strings.TrimSpace(getenv(EnvLowMemory)), "false") {
		return nil, nil
	}
	if !strings.Contains(getenv("GOFLAGS"), "-p=") {
		args = append(args, fmt.Sprintf("-p=%d", parallelCompiles))
	}
	if getenv("GOGC") == "" {
		env = append(env, "GOGC=25")
	}
	return args, env
}

// EnvCoverage: "true" makes every build a coverage build — the development container
// (docker-compose.dev.yml) for Code Coverage; never production (a coverage build counts every
// code block it runs)
const EnvCoverage = "APP_BUILD_COVERAGE"

// coverageSource: source files a coverage build counts — the directory and the name its files
// have in the coverage data (with -trimpath: module path + path in the module)
type coverageSource struct {
	dir    string
	prefix string
}

// coverageBuild: with APP_BUILD_COVERAGE=true, the go build flags of a coverage build and the
// sources it counts. Only business logic is instrumented — the base's backend/business-logic
// and the apps' modules — plus the program's main package: Go clears and writes the counters of
// a running program only when its main package is instrumented (in atomic mode).
func coverageBuild(getenv func(string) string, src string, list fapps.BuildList) (args []string, sources []coverageSource, err error) {
	if !strings.EqualFold(strings.TrimSpace(getenv(EnvCoverage)), "true") {
		return nil, nil, nil
	}
	pkgs := []string{codecoverage.BaseModule + "/backend/business-logic/...", codecoverage.BaseModule + "/cmd/api-server"}
	sources = append(sources, coverageSource{dir: filepath.Join(src, "backend", "business-logic"), prefix: codecoverage.BaseModule + "/backend/business-logic"})
	modules, err := appModules(src, list)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range modules {
		pkgs = append(pkgs, m.module+"/...")
		sources = append(sources, coverageSource{dir: m.dir, prefix: m.module})
	}
	return []string{"-cover", "-covermode=atomic", "-coverpkg=" + strings.Join(pkgs, ",")}, sources, nil
}

// appModule: an app's Go module in the merged tree — its folder and module path
type appModule struct {
	dir    string
	module string
}

// appModules: the Go modules of the build list's apps (apps without Go code left out)
func appModules(src string, list fapps.BuildList) ([]appModule, error) {
	var modules []appModule
	for _, app := range list.Apps {
		dir := filepath.Join(src, "apps", app.ID)
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if errors.Is(err, os.ErrNotExist) {
			continue // no Go code
		}
		if err != nil {
			return nil, err
		}
		module := goModulePath(data)
		if module == "" {
			return nil, fmt.Errorf("%s: no module line in its go.mod", app.Name)
		}
		modules = append(modules, appModule{dir: dir, module: module})
	}
	return modules, nil
}

// goModulePath: the module path of a go.mod file
func goModulePath(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return ""
}

// copyCoverageSources copies the counted .go files (not tests) into the bundle's
// coverage-source directory by their name in the coverage data
func copyCoverageSources(bundle string, sources []coverageSource) error {
	for _, source := range sources {
		err := filepath.WalkDir(source.dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(source.dir, path)
			if err != nil {
				return err
			}
			to := filepath.Join(bundle, codecoverage.SourceDir, filepath.FromSlash(source.prefix), rel)
			err = os.MkdirAll(filepath.Dir(to), 0o755)
			if err != nil {
				return err
			}
			return copyFile(path, to)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// run runs a command in dir, its output into the log
func (b *builder) run(ctx context.Context, dir string, log *buildLog, name string, args ...string) error {
	return b.runEnv(ctx, dir, log, nil, name, args...)
}

// runEnv runs a command in dir with extra environment, its output into the log
func (b *builder) runEnv(ctx context.Context, dir string, log *buildLog, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(append(append(os.Environ(), "CGO_ENABLED=0"), b.env...), env...)
	cmd.Stdout = log
	cmd.Stderr = log
	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args[:min(len(args), 2)], " "), err)
	}
	return nil
}

// skipSource: what of the base source a build does not need
func skipSource(rel string, d os.DirEntry) bool {
	name := d.Name()
	if d.IsDir() {
		return name == ".git" || name == "node_modules" || rel == "frontend" || rel == "apps"
	}
	return strings.HasSuffix(name, ".db") || name == "go.work" || name == "go.work.sum" || name == appbundle.BinaryName && rel == name
}

// copyTree copies a folder tree — its folders and regular files, without what skip says
func copyTree(from, to string, skip func(rel string, d os.DirEntry) bool) error {
	return filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel != "." && skip != nil && skip(filepath.ToSlash(rel), d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	err = os.MkdirAll(filepath.Dir(to), 0o755)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// parallelCompiles: the packages go build compiles at a time in a low-memory build (Go's
// default is one per CPU)
const parallelCompiles = 2

// stepTimer times the steps of a build in its log: each step's time when it ends, and all of
// them in the last line, so the log tells where a build spends its time
type stepTimer struct {
	log     *buildLog
	name    string
	started time.Time
	done    []string
}

// start ends the step running and starts the next
func (s *stepTimer) start(name, heading string) {
	s.stop()
	s.log.Printf("== %s", heading)
	s.name, s.started = name, time.Now()
}

// stop ends the step running
func (s *stepTimer) stop() {
	if s.name == "" {
		return
	}
	took := roundDuration(time.Since(s.started))
	s.log.Printf("   (%s took %s)", s.name, took)
	s.done = append(s.done, s.name+" "+took.String())
	s.name = ""
}

// summary: the steps ended and their times ("copy 2s, merge 9s, …")
func (s *stepTimer) summary() string {
	return strings.Join(s.done, ", ")
}

// roundDuration: whole seconds, tenths below ten seconds
func roundDuration(d time.Duration) time.Duration {
	if d < 10*time.Second {
		return d.Round(100 * time.Millisecond)
	}
	return d.Round(time.Second)
}

// checkStartTimeout: how long the program may take for its check start
const checkStartTimeout = 2 * time.Minute

// checkStart starts the bundle's program once in its check mode (api-server check-start), in the
// bundle's folder: it runs the apps' init and Register and reads the definitions, without a
// database. It runs with an environment of its own — none of the builder's settings, tokens or
// passwords reach the apps' code.
func checkStart(ctx context.Context, dir string, log *buildLog) error {
	ctx, cancel := context.WithTimeout(ctx, checkStartTimeout)
	defer cancel()
	home, err := os.MkdirTemp("", "check-start-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(home) }()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, appbundle.BinaryName), "check-start")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + home}
	cmd.Stdout = log
	cmd.Stderr = log
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("the program did not start within %s", checkStartTimeout)
	}
	if err != nil {
		return fmt.Errorf("the program does not start (%v): its output is above", err)
	}
	return nil
}
