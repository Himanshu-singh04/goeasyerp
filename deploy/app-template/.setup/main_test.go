package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyTemplate copies the template (without the setup program) into a new folder
func copyTemplate(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := ".."
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == ".setup" || d.Name() == ".git" || d.Name() == ".claude" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestApplyMakesANewApp(t *testing.T) {
	dir := copyTemplate(t)
	opts := Options{
		Name: "Delivery Planning", Publisher: "Example AS", Contact: "https://example.org/dp",
		Prefix: "dp", Series: 60200, Module: "github.com/example/goeasyerp-delivery-planning",
		ID: "11111111-2222-4333-8444-555555555555",
	}
	err := Apply(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := string(data)
		rel, _ := filepath.Rel(dir, p)
		for _, old := range []string{templateID, templateName, templatePublisher, templateContact, templateModule, "myapp", "MYAPP", "Myapp", "setup:start"} {
			if strings.Contains(text, old) || strings.Contains(rel, old) {
				t.Errorf("%s still has %q", rel, old)
			}
		}
		if isNumbered(p) && numberPattern.MatchString(text) {
			t.Errorf("%s still has a number of the template's series: %s", rel, numberPattern.FindString(text))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	app, err := os.ReadFile(filepath.Join(dir, "application.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"id: " + opts.ID, "name: Delivery Planning", "publisher: Example AS", "prefix: dp", "{from: 60200, to: 60299}"} {
		if !strings.Contains(string(app), want) {
			t.Errorf("application.yaml has no %q:\n%s", want, app)
		}
	}
	table, err := os.ReadFile(filepath.Join(dir, "custom", "tables", "60200-dp-delivery-zone.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"id: 60200", `name: "DP_Delivery_Zone"`, "no: 60204", "field: dp_delivery_zone_code"} {
		if !strings.Contains(string(table), want) {
			t.Errorf("the table has no %q", want)
		}
	}
	code, err := os.ReadFile(filepath.Join(dir, "app.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"package dp", "OnValidate_Dp_delivery_zone_code", "gtables.NewDPDeliveryZone", `"DP_ZONE_BLOCKED"`} {
		if !strings.Contains(string(code), want) {
			t.Errorf("app.go has no %q", want)
		}
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "module github.com/example/goeasyerp-delivery-planning\n") {
		t.Errorf("go.mod:\n%s", mod)
	}
}

// The agent skill has an example app with an id, names and numbers of its own: the setup leaves it
func TestApplyLeavesTheAgentSkill(t *testing.T) {
	dir := copyTemplate(t)
	skill := filepath.Join(dir, ".claude", "skills", "goeasyerp-app")
	err := os.MkdirAll(skill, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	text := "publisher: My Company, prefix myapp, number 50010\n"
	file := filepath.Join(skill, "50010-myapp.yaml")
	err = os.WriteFile(file, []byte(text), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	err = Apply(dir, Options{Name: "X", Publisher: "Y", Prefix: "dp", Series: 60200, Module: "example.org/x", ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != text {
		t.Errorf("the skill's file: %q, %v", got, err)
	}
}

func TestOptionsAreChecked(t *testing.T) {
	good := Options{Name: "X", Publisher: "Y", Prefix: "ab", Series: 50000, Module: "example.com/x"}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Options){
		"no name":           func(o *Options) { o.Name = " " },
		"no publisher":      func(o *Options) { o.Publisher = "" },
		"upper case":        func(o *Options) { o.Prefix = "Ab" },
		"one letter":        func(o *Options) { o.Prefix = "a" },
		"starts with digit": func(o *Options) { o.Prefix = "1ab" },
		"base numbers":      func(o *Options) { o.Series = 900 },
		"past the end":      func(o *Options) { o.Series = 99950 },
		"no module":         func(o *Options) { o.Module = "" },
	} {
		o := good
		change(&o)
		if o.check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDefaults(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/Example/goeasyerp-delivery-planning.git": "github.com/example/goeasyerp-delivery-planning",
		"git@github.com:example/zones.git":                           "github.com/example/zones",
		"https://gitlab.com/example/zones":                           "",
	} {
		if got := repositoryFromURL(url); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
	if got := titleFromRepository("github.com/example/goeasyerp-delivery-planning"); got != "Delivery Planning" {
		t.Errorf("title %q", got)
	}
	for name, want := range map[string]string{"Delivery Planning": "dp", "Loyalty": "loyal", "Ø": "", "3D Print": ""} {
		if got := prefixFromName(name); got != want {
			t.Errorf("prefix of %q: %q, want %q", name, got, want)
		}
	}
	if id := newGUID(); len(id) != 36 || id[14] != '4' {
		t.Errorf("GUID %q", id)
	}
}
