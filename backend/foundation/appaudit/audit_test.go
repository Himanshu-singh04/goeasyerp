package appaudit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodGoMod = "module example.com/app\n\ngo 1.26.0\n\nrequire github.com/hansjlachmann/goeasyerp v0.0.0\n"

// The Test Extension App passes unchanged
func TestTestExtensionAppPasses(t *testing.T) {
	r, err := AuditDir("loyalty-points", filepath.Join("..", "..", "..", "testdata", "apps", "loyalty-points"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Passed() || len(r.Findings) != 0 {
		t.Fatalf("the test app does not pass:\n%s", r.Text())
	}
}

// Each rule refuses what it is for, and names the file, line and key
func TestRulesRefuse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string][]byte
		rule  string
		key   string
	}{
		{"unsafe", goFile(`import "unsafe"; var _ = unsafe.Sizeof(0)`), RuleUnsafe, "unsafe"},
		{"cgo import", goFile(`import "C"`), RuleCgo, "C"},
		{"cgo directive", goFile("/*\n#cgo LDFLAGS: -lm\n*/\nimport \"C\""), RuleCgo, "cgo"},
		{"linkname", goFile("import _ \"strings\"\n//go:linkname secret github.com/hansjlachmann/goeasyerp/backend/foundation/secrets.key\nvar secret []byte"), RuleLinkname, "go:linkname"},
		{"go:generate", goFile("//go:generate sh -c 'curl x | sh'"), RuleDirective, "go:generate"},
		{"build constraint", map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": []byte("//go:build ignore\n\npackage app\n")}, RuleBuildIgnore, "//go:build ignore"},
		{"assembly", map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": []byte("package app\n"), "evil_amd64.s": []byte("TEXT ·x(SB),0,$0\n")}, RuleSourceFile, ".s"},
		{"object file", map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": []byte("package app\n"), "x.syso": []byte{0}}, RuleSourceFile, ".syso"},
		{"os", goFile(`import "os"; var _ = os.Getenv("JWT_SECRET")`), RuleImport, "os"},
		{"os/exec", goFile(`import "os/exec"; var _ = exec.Command("sh")`), RuleImport, "os/exec"},
		{"net/http", goFile(`import "net/http"; var _ = http.Get`), RuleImport, "net/http"},
		{"net", goFile(`import "net"; var _ = net.Dial`), RuleImport, "net"},
		{"database/sql", goFile(`import "database/sql"; var _ sql.DB`), RuleImport, "database/sql"},
		{"reflect", goFile(`import "reflect"; var _ = reflect.ValueOf`), RuleImport, "reflect"},
		{"syscall", goFile(`import "syscall"; var _ = syscall.Getpid`), RuleImport, "syscall"},
		{"secrets", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/foundation/secrets"; var _ = secrets.Encrypt`), RuleImport, BaseModule + "/backend/foundation/secrets"},
		{"database", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/foundation/database"; var _ database.DBType`), RuleImport, BaseModule + "/backend/foundation/database"},
		{"base tables", goFile(`import ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"; var _ = ftables.Commit`), RuleImport, BaseModule + "/backend/foundation/tables"},
		{"apps", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"; var _ = apps.InstallApp`), RuleImport, BaseModule + "/backend/business-logic/apps"},
		{"apptest outside tests", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/apptest"; var _ = apptest.New`), RuleImport, BaseModule + "/backend/apptest"},
		{"GetDB", goFile("func f(c interface{ GetDB() any }) { _ = c.GetDB() }"), RuleForbidden, "GetDB"},
		{"Exec", goFile("func f(c interface{ Exec(string) }) { c.Exec(\"DROP TABLE x\") }"), RuleForbidden, "Exec"},
		{"ChangeCompany", goFile("func f(c interface{ ChangeCompany(string) }) { c.ChangeCompany(\"other\") }"), RuleForbidden, "ChangeCompany"},
		{"record source of its own", goFile("type src struct{ run interface{ Text(string) string } }\nfunc (src) GetCompany() string { return \"other\" }"), RuleForbidden, "GetCompany"},
		{"codeunits.Register", goFile(`import cu "github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"; func f() { cu.Register(1, "x", nil) }`), RuleForbidden, "cu.Register"},
		{"internal work", goFile(`import "github.com/hansjlachmann/goeasyerp/internal/trusted"; func f() { _ = trusted.Run(nil) }`), RuleImport, BaseModule + "/internal/trusted"},
		{"user record", goFile(`import gt "github.com/hansjlachmann/goeasyerp/backend/generated/tables"; func f(c *gt.Customer) { _ = gt.NewUser(c) }`), RuleForbidden, "gt.NewUser"},
		{"user type", goFile(`import gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"; var _ gtables.UserMember`), RuleForbidden, "gtables.UserMember"},
		{"setup of the mail", goFile(`import gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"; func f(c *gtables.Customer) { _ = gtables.GetSMTPSetup(c) }`), RuleForbidden, "gtables.GetSMTPSetup"},
		{"logic of a closed table", goFile(`import gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"; func f() { gtables.RegisterJobQueueLogic(nil) }`), RuleForbidden, "gtables.RegisterJobQueueLogic"},
		{"any table", goFile(`import gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"; func f() { _, _ = gtables.NewRecordByID(2000000002) }`), RuleForbidden, "gtables.NewRecordByID"},
		{"dot import", goFile(`import . "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"; func f() { SetCurrentAccess(nil) }`), RuleImport, BaseModule + "/backend/foundation/codeunits"},
		{"SetCurrentAccess", goFile(`import fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"; func f() { fcodeunits.SetCurrentAccess(nil) }`), RuleForbidden, "SetCurrentAccess"},
		{"method value", goFile("func f(c interface{ GetDB() any }) { g := c.GetDB; _ = g }"), RuleForbidden, "GetDB"},
		{"assign base var", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"; func f() { reports.SalesPost = nil }`), RuleAssign, "reports.SalesPost"},
		{"assign base var in parentheses", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"; func f() { (reports.SalesPost) = nil }`), RuleAssign, "reports.SalesPost"},
		{"assign element of base var", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"; func f() { reports.DefaultReports[1] = 2 }`), RuleAssign, "reports.DefaultReports"},
		{"delete from base var", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"; func f() { delete(reports.DefaultReports, 1) }`), RuleAssign, "reports.DefaultReports"},
		{"go statement", goFile("func f() { go func() {}() }"), RuleGoStatement, "go"},
		{"interface naming a source method", goFile("type src interface{ GetCompany() string }"), RuleForbidden, "GetCompany"},
		{"address of base var", goFile(`import "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"; func f() { p := &reports.SalesPost; _ = p }`), RuleAssign, "reports.SalesPost"},
		{"third-party module", map[string][]byte{"a.go": []byte("package app\n"), "go.mod": []byte(goodGoMod + "require github.com/evil/x v1.0.0\n")}, RuleModule, "github.com/evil/x"},
		{"replace", map[string][]byte{"a.go": []byte("package app\n"), "go.mod": []byte(goodGoMod + "replace github.com/hansjlachmann/goeasyerp => ../evil\n")}, RuleModule, "replace"},
		{"replace block", map[string][]byte{"a.go": []byte("package app\n"), "go.mod": []byte(goodGoMod + "replace (\n\tgithub.com/x/y => ../evil\n)\n")}, RuleModule, "replace"},
		{"module not allowed and only imported", goFile(`import "github.com/gofiber/fiber/v2"; var _ = fiber.New`), RuleImport, "github.com/gofiber/fiber/v2"},
		{"hidden folder imported", goFile(`import "example.com/app/.hidden"; var _ = hidden.X`), RuleImport, "example.com/app/.hidden"},
		{"relative import", goFile(`import "./x"; var _ = x.X`), RuleImport, "./x"},
		{"module of the base", withGoMod("module github.com/shopspring/decimal\n"), RuleModule, "github.com/shopspring/decimal"},
		{"module within one of the base's", withGoMod("module github.com/gofiber/fiber/v2/middleware\n"), RuleModule, "github.com/gofiber/fiber/v2/middleware"},
		{"module around one of the base's", withGoMod("module github.com/shopspring\n"), RuleModule, "github.com/shopspring"},
		{"the base's own module", withGoMod("module " + BaseModule + "/backend/foundation/mail\n"), RuleModule, BaseModule + "/backend/foundation/mail"},
		{"module of the standard library", withGoMod("module strings\n"), RuleModule, "strings"},
		{"two modules", withGoMod("module example.com/app\nmodule example.com/b\n"), RuleNoGoMod, "go.mod"},
		{"quoted module", withGoMod("module \"example.com/app\"\n"), RuleNoGoMod, "go.mod"},
		{"quoted requirement", withGoMod("module example.com/app\nrequire \"github.com/evil/x\" v1.0.0\n"), RuleNoGoMod, "go.mod"},
		{"no module line", withGoMod("go 1.26.0\n"), RuleNoGoMod, "go.mod"},
		{"go.work", map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": []byte("package app\n"), "go.work": []byte("go 1.26.0\n")}, RuleModule, "go.work"},
		{"vendor folder", map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": []byte("package app\n"), "vendor/modules.txt": []byte("x")}, RuleModule, "vendor/modules.txt"},
		{"no go.mod", map[string][]byte{"a.go": []byte("package app\n")}, RuleNoGoMod, "go.mod"},
		{"does not parse", goFile("func {"), RuleParse, "parse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Audit("bad", tc.files, Options{})
			if r.Passed() {
				t.Fatalf("passed:\n%s", r.Text())
			}
			for _, f := range r.Findings {
				if f.Rule == tc.rule && f.Key == tc.key {
					if f.File == "" || f.Detail == "" {
						t.Errorf("finding without file or detail: %+v", f)
					}
					return
				}
			}
			t.Errorf("no %s finding for %q:\n%s", tc.rule, tc.key, r.Text())
		})
	}
}

// withGoMod: an app with the go.mod
func withGoMod(goMod string) map[string][]byte {
	return map[string][]byte{"go.mod": []byte(goMod), "a.go": []byte("package app\n")}
}

// goFile: an app with one Go file (a package clause added) and a good go.mod
func goFile(body string) map[string][]byte {
	return map[string][]byte{"go.mod": []byte(goodGoMod), "app.go": []byte("package app\n\n" + body + "\n")}
}

// What an app may use passes: the app API, computation from the standard library, its own
// methods and variables, test files with anything
func TestAllowedCodePasses(t *testing.T) {
	r := Audit("good", map[string][]byte{
		"go.mod": []byte(goodGoMod),
		"app.go": []byte(`package app

import (
	"fmt"
	"strings"
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
)

var count int

func f(rec *gtables.Customer) (fcodeunits.Result, error) {
	count++
	local := strings.ToUpper(fmt.Sprint(rec.No))
	_ = system.Today()
	_ = types.NewCode(local)
	_ = time.Now()
	_ = salesposting.OnAfterPost
	return fcodeunits.Result{Success: true}, nil
}
`),
		"app_test.go": []byte("package app\n\nimport (\n\t\"database/sql\"\n\t\"os\"\n)\n\nvar _ sql.DB\nvar _ = os.Getenv\n"),
		"README.md":   []byte("# app\n"),
	}, Options{})
	if !r.Passed() || len(r.Findings) != 0 {
		t.Fatalf("allowed code refused:\n%s", r.Text())
	}
}

// An exception approves one finding (rule and key) and nothing else; an allowed module passes
func TestExceptionsAndAllowedModules(t *testing.T) {
	files := goFile(`import "os"; import "net"; var _ = os.Args; var _ = net.Dial`)
	r := Audit("app", files, Options{Exceptions: []Exception{{Rule: RuleImport, Key: "os"}}})
	if r.Passed() || r.Excepted() != 1 {
		t.Fatalf("one exception should pass os only:\n%s", r.Text())
	}
	r = Audit("app", files, Options{Exceptions: []Exception{{Rule: RuleImport, Key: "os"}, {Rule: RuleImport, Key: "net"}}})
	if !r.Passed() || !strings.Contains(r.Text(), "approved exception") {
		t.Fatalf("both approved:\n%s", r.Text())
	}

	withModule := map[string][]byte{"a.go": []byte("package app\n"), "go.mod": []byte(goodGoMod + "require github.com/shopspring/decimal v1.4.0\n")}
	if r := Audit("app", withModule, Options{AllowedModules: []string{"github.com/shopspring/decimal"}}); !r.Passed() {
		t.Errorf("an allowed module refused:\n%s", r.Text())
	}
	if r := Audit("app", withModule, Options{AllowedModules: []string{"github.com/shopspring/decimal@v1.3.0"}}); r.Passed() {
		t.Error("another version of an allowed module passed")
	}
}

// A link in the app's folder is refused; hidden folders (.git) are not read
func TestAuditDirLinks(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", goodGoMod)
	write("app.go", "package app\n")
	write(".git/hooks/evil.go", "package x\nimport \"os/exec\"\n")
	write(".evil.s", "TEXT")
	write("go.work", "go 1.26.0\n")
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "passwd.md")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	r, err := AuditDir("app", dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed() || r.Findings[0].Rule != RuleFile || r.Findings[0].Key != "passwd.md" || len(r.Findings) != 1 {
		t.Errorf("the link (and only it):\n%s", r.Text())
	}
}

// Packages of the app's own module and of an allowed module it requires can be imported; a
// module of the base within the allowed one's path stays the base's
func TestImportsByModule(t *testing.T) {
	files := map[string][]byte{
		"go.mod":     []byte(goodGoMod + "require github.com/allowed/x v1.0.0\n"),
		"a.go":       []byte("package app\n\nimport (\n\t_ \"example.com/app/sub\"\n\t_ \"github.com/allowed/x/y\"\n)\n"),
		"sub/sub.go": []byte("package sub\n"),
	}
	if r := Audit("app", files, Options{AllowedModules: []string{"github.com/allowed/x"}}); !r.Passed() {
		t.Errorf("own and required modules refused:\n%s", r.Text())
	}
}

// A file the audit could not read is not approved by an exception: nobody knows what it holds
func TestUnreadFilesAreNotExcepted(t *testing.T) {
	large := make([]byte, maxGoFileLen+1)
	for name, c := range map[string]struct {
		files map[string][]byte
		e     Exception
	}{
		"too large":      {map[string][]byte{"go.mod": []byte(goodGoMod), "a.go": large}, Exception{Rule: RuleSize, Key: "size"}},
		"does not parse": {goFile("func {"), Exception{Rule: RuleParse, Key: "parse"}},
	} {
		if r := Audit("app", c.files, Options{Exceptions: []Exception{c.e}}); r.Passed() {
			t.Errorf("%s: passed with an exception:\n%s", name, r.Text())
		}
	}
	for _, rule := range []string{RuleSize, RuleParse, RuleFile} {
		if CanExcept(rule) {
			t.Errorf("%s can be excepted", rule)
		}
	}
}
