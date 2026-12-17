package appaudit

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/hansjlachmann/goeasyerp"
)

// An app's go.mod and the modules its imports come from. The build joins the base's module and
// the apps' modules into one program (go.work), where a module of the workspace takes the place
// of a dependency with the same path — so an app's module may not be named like one of the
// base's, and an import must be of the app's own module or of one its go.mod says it requires
// (otherwise the base's modules could be imported without anybody allowing it).

// auditGoMod checks the app's go.mod: one module line with a name of the app's own, only the
// base (and modules App Build Setup allows) required, no replace, exclude or other directives
func auditGoMod(r *Report, files map[string][]byte, allowed []string) {
	data, ok := files["go.mod"]
	if !ok {
		r.add(Finding{Rule: RuleNoGoMod, File: "go.mod", Key: "go.mod", Detail: "an app with Go code needs a go.mod at its root"})
		return
	}
	mod := readGoMod(string(data))
	for _, d := range mod.directives {
		r.add(Finding{Rule: RuleModule, File: "go.mod", Line: d.line, Key: d.name,
			Detail: d.name + " directives are not allowed: the build decides where the base comes from"})
	}
	for _, p := range mod.problems {
		r.add(Finding{Rule: RuleNoGoMod, File: "go.mod", Line: p.line, Key: "go.mod", Detail: p.name})
	}
	if len(mod.problems) == 0 {
		if err := CheckModulePath(mod.module); err != nil {
			r.add(Finding{Rule: RuleModule, File: "go.mod", Key: mod.module, Detail: err.Error()})
		}
	}
	for _, req := range mod.requires {
		if req.path == BaseModule || moduleAllowed(req.path, req.version, allowed) {
			continue
		}
		r.add(Finding{Rule: RuleModule, File: "go.mod", Line: req.line, Key: req.path,
			Detail: "the module is not allowed (App Build Setup: Allowed Go Modules): its code would be built into the server unaudited"})
	}
}

// moduleAllowed: path (at version) is on the list ("path" any version, "path@version" that one)
func moduleAllowed(path, version string, allowed []string) bool {
	for _, a := range allowed {
		a = strings.TrimSpace(a)
		if a == path || a == path+"@"+version {
			return true
		}
	}
	return false
}

type goModRequire struct {
	path, version string
	line          int
}

type goModDirective struct {
	name string
	line int
}

// goMod is what a go.mod says: its module, the modules it requires, its other directives, and
// the lines that are not written as a go.mod's are
type goMod struct {
	module     string
	requires   []goModRequire
	directives []goModDirective
	problems   []goModDirective
}

// modulePathRe: a module path as an app writes it (no quotes), its first element a domain name —
// a path without one is the standard library's
var modulePathRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*)+(/[A-Za-z0-9_~-][A-Za-z0-9._~-]*)*$`)

// moduleVersionRe: a module version
var moduleVersionRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

// CheckModulePath: the path can be an app's own module — a module path that is not the base's
// or one of the modules the base is built from, nor within or around one of them
func CheckModulePath(module string) error {
	if !modulePathRe.MatchString(module) {
		return fmt.Errorf("%q is not a module path for an app (example.com/my-app)", module)
	}
	for _, other := range baseModules() {
		if ModulesOverlap(module, other) {
			return fmt.Errorf("the module %s would take the place of %s, which GoEasyERP is built from: give the app a module path of its own", module, other)
		}
	}
	return nil
}

// ModulesOverlap: the two module paths are the same or one is within the other (upper and lower
// case are the same: they are on some file systems)
func ModulesOverlap(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// baseModules: the base's module and every module it is built from (its go.mod and go.sum)
var baseModules = sync.OnceValue(func() []string {
	seen := map[string]bool{BaseModule: true}
	for _, req := range readGoMod(goeasyerp.GoMod).requires {
		seen[req.path] = true
	}
	for _, line := range strings.Split(goeasyerp.GoSum, "\n") {
		if fields := strings.Fields(line); len(fields) == 3 {
			seen[fields[0]] = true
		}
	}
	modules := make([]string, 0, len(seen))
	for m := range seen {
		modules = append(modules, m)
	}
	return modules
})

// importRefused: why a package of another module may not be imported ("" allowed): it must be
// in the app's own module, or in a module the app's go.mod requires (checked by auditGoMod)
func (m goMod) importRefused(importPath string) string {
	for _, part := range strings.Split(importPath, "/") {
		if strings.HasPrefix(part, ".") || part == "" {
			return "a hidden folder or relative path cannot be imported: it is not part of the app"
		}
	}
	if m.module != "" && within(importPath, m.module) {
		return ""
	}
	// the module the Go tool takes the package from: the one with the longest path
	best, required := "", false
	for _, other := range baseModules() {
		if within(importPath, other) && len(other) > len(best) {
			best = other
		}
	}
	for _, req := range m.requires {
		if req.path != BaseModule && within(importPath, req.path) && len(req.path) >= len(best) {
			best, required = req.path, true
		}
	}
	if !required {
		return "the package is in no module the app's go.mod requires (App Build Setup: Allowed Go Modules)"
	}
	return ""
}

// within: the package is the module's root package or in one of its folders
func within(importPath, module string) bool {
	return importPath == module || strings.HasPrefix(importPath, module+"/")
}

// readGoMod reads a go.mod strictly (single lines and blocks, comments ignored): what is not
// written plainly — quoted texts, unknown characters, a second module line — is a problem, so
// that the audit and the Go tool never read the file differently
func readGoMod(text string) goMod {
	var mod goMod
	modules := 0
	problem := func(line int, what string) {
		mod.problems = append(mod.problems, goModDirective{name: what, line: line})
	}
	block := ""
	for i, raw := range strings.Split(text, "\n") {
		line, _, _ := strings.Cut(strings.TrimSuffix(raw, "\r"), "//")
		if strings.ContainsFunc(line, func(c rune) bool { return c != '\t' && (c < ' ' || c > '~' || c == '"' || c == '`') }) {
			problem(i+1, "the line has a character a plain go.mod has not (quotes, control or special characters)")
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		verb := block
		switch {
		case block != "" && len(fields) == 1 && fields[0] == ")":
			block = ""
			continue
		case block == "" && len(fields) == 2 && fields[1] == "(":
			block = fields[0]
			continue
		case block == "":
			verb, fields = fields[0], fields[1:]
		}
		switch verb {
		case "module":
			modules++
			if len(fields) != 1 || modules > 1 {
				problem(i+1, "a go.mod has one line: module <path>")
				continue
			}
			mod.module = fields[0]
		case "require":
			if len(fields) != 2 || strings.ContainsAny(fields[0], "()[]{},") || !moduleVersionRe.MatchString(fields[1]) {
				problem(i+1, "not a requirement: require <module path> <version>")
				continue
			}
			mod.requires = append(mod.requires, goModRequire{path: fields[0], version: fields[1], line: i + 1})
		case "go", "toolchain":
			if len(fields) != 1 {
				problem(i+1, "a go.mod has one version after "+verb)
			}
		default:
			mod.directives = append(mod.directives, goModDirective{name: verb, line: i + 1})
		}
	}
	if modules == 0 && text != "" {
		problem(1, "the go.mod has no module line")
	}
	return mod
}

// AppModule is what an app's go.mod says that passed the audit's reading
type AppModule struct {
	Module string
	// Requires: the modules it requires besides the base
	Requires []string
	// BaseVersion: the base version it requires ("" none)
	BaseVersion string
}

// ReadAppModule reads an app's go.mod for the build, refusing what the audit refuses about the
// file itself and the module's name
func ReadAppModule(data []byte) (AppModule, error) {
	mod := readGoMod(string(data))
	if len(mod.problems) > 0 {
		return AppModule{}, fmt.Errorf("go.mod:%d: %s", mod.problems[0].line, mod.problems[0].name)
	}
	if mod.module == "" {
		return AppModule{}, fmt.Errorf("go.mod has no module line")
	}
	if err := CheckModulePath(mod.module); err != nil {
		return AppModule{}, err
	}
	out := AppModule{Module: mod.module}
	for _, req := range mod.requires {
		if req.path == BaseModule {
			out.BaseVersion = req.version
			continue
		}
		out.Requires = append(out.Requires, req.path)
	}
	return out, nil
}
