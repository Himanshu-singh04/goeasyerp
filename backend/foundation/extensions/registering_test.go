package extensions

import (
	"strings"
	"testing"
)

// Which functions on the stack are an app's: other modules' (a host name first), not the
// standard library's, program main's or the base's; an app's own tests are not counted
func TestAppFrame(t *testing.T) {
	for _, c := range []struct {
		function, file string
		app            bool
	}{
		{"example.com/my-app.Register", "example.com/my-app/app.go", true},
		{"example.com/my-app/sub.(*T).f.func1", "/src/app/sub/t.go", true},
		{"example.com/my-app.TestX", "/src/app/app_test.go", false},
		{baseModulePrefix + "backend/business-logic/reports.Register", "report.go", false},
		{"main.main", "main.go", false},
		{"runtime.doInit1", "proc.go", false},
		{"encoding/json.Unmarshal", "decode.go", false},
		{"sync.(*Once).doSlow", "once.go", false},
		{"gopkg.in/yaml.v3.Unmarshal", "yaml.go", true},
	} {
		if got := appFrame(c.function, c.file); got != c.app {
			t.Errorf("appFrame(%s, %s) = %v, want %v", c.function, c.file, got, c.app)
		}
	}
}

// registerFromApp stands for an app's code that registers something (appCodeForTests)
func registerFromApp(what string) string {
	return Registering(what)
}

// An app registers only while its Register runs: outside it, an app's code is refused (it
// would be taken for the base's); inside it, what it registers is the app's
func TestRegisteringOnlyInRegister(t *testing.T) {
	appCodeForTests = baseModulePrefix + "backend/foundation/extensions.registerFromApp"
	t.Cleanup(func() { appCodeForTests = "" })

	if got := Registering("base logic"); got != "" {
		t.Errorf("the base's registration is %q", got)
	}
	func() {
		defer func() {
			r := recover()
			if r == nil || !strings.Contains(r.(string), "report 50100 is registered by an extension app outside its Register") {
				t.Errorf("an app's registration outside Register: %v", r)
			}
		}()
		registerFromApp("report 50100")
	}()
	var inside string
	Install("registering-test-app", func() { inside = registerFromApp("report 50100") })
	if inside != "registering-test-app" {
		t.Errorf("inside Register the registration is the app's: %q", inside)
	}
}
