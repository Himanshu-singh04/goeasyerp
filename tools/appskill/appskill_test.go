// Package appskill checks the agent skill for extension apps (deploy/app-skill): the code its
// instructions show is the example app's, which scripts/check-app-skill.sh builds and tests
// with the base application.
package appskill

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const skillDir = "../../deploy/app-skill/skills/goeasyerp-app"

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// instructionFiles: SKILL.md and its references, relative to the skill's folder
func instructionFiles(t *testing.T) []string {
	t.Helper()
	refs, err := filepath.Glob(filepath.Join(skillDir, "references", "*.md"))
	if err != nil || len(refs) == 0 {
		t.Fatalf("no references (%v)", err)
	}
	files := []string{"SKILL.md"}
	for _, r := range refs {
		files = append(files, "references/"+filepath.Base(r))
	}
	return files
}

// The frontmatter is what an agent reads to decide whether to use the skill; the name must be
// the folder's
func TestFrontmatter(t *testing.T) {
	parts := strings.SplitN(read(t, filepath.Join(skillDir, "SKILL.md")), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatal("SKILL.md has no frontmatter")
	}
	var head struct {
		Name        string            `yaml:"name"`
		Description string            `yaml:"description"`
		Metadata    map[string]string `yaml:"metadata"`
	}
	err := yaml.Unmarshal([]byte(parts[1]), &head)
	if err != nil {
		t.Fatal(err)
	}
	if head.Name != filepath.Base(skillDir) {
		t.Errorf("name %q, want the folder's", head.Name)
	}
	if head.Description == "" || len(head.Description) > 1024 {
		t.Errorf("description of %d characters, want 1 to 1024", len(head.Description))
	}
	version := head.Metadata["base-version"]
	if version == "" || !strings.Contains(parts[2], "**"+version+"**") {
		t.Errorf("the text does not name the base version %q", version)
	}
	if !strings.Contains(read(t, filepath.Join(skillDir, "example", "application.yaml")), "min_version: "+version+"\n") {
		t.Errorf("the example does not target the base version %s", version)
	}
}

// Go and YAML code in the instructions names the example's file it is from and is in it,
// line for line
func TestCodeIsFromTheExample(t *testing.T) {
	block := regexp.MustCompile("(?ms)^```(go|yaml)([^\n]*)\n(.*?)^```$")
	n := 0
	for _, file := range instructionFiles(t) {
		for _, m := range block.FindAllStringSubmatch(read(t, filepath.Join(skillDir, file)), -1) {
			n++
			from := strings.TrimSpace(m[2])
			if !strings.HasPrefix(from, "example/") {
				t.Errorf("%s: a %s block does not name its example file: %.60q", file, m[1], m[3])
				continue
			}
			if !strings.Contains(read(t, filepath.Join(skillDir, from)), m[3]) {
				t.Errorf("%s: the block from %s is not in that file: %.60q", file, from, m[3])
			}
		}
	}
	if n < 10 {
		t.Errorf("only %d code blocks found", n)
	}
}

// Links to files of the skill, and to headings in them, lead somewhere
func TestLinks(t *testing.T) {
	link := regexp.MustCompile(`\]\(([^)#]*)(#[^)]*)?\)`)
	heading := regexp.MustCompile(`(?m)^#+ (.*)$`)
	notAnchor := regexp.MustCompile(`[^a-z0-9 -]`)
	for _, file := range instructionFiles(t) {
		for _, m := range link.FindAllStringSubmatch(read(t, filepath.Join(skillDir, file)), -1) {
			if strings.HasPrefix(m[1], "http") {
				continue
			}
			path := filepath.Join(skillDir, filepath.Dir(file), m[1])
			if m[1] == "" {
				path = filepath.Join(skillDir, file)
			}
			_, err := os.Stat(path)
			if err != nil {
				t.Errorf("%s: %v", file, err)
				continue
			}
			if m[2] == "" {
				continue
			}
			found := false
			for _, h := range heading.FindAllStringSubmatch(read(t, path), -1) {
				anchor := strings.ReplaceAll(notAnchor.ReplaceAllString(strings.ToLower(h[1]), ""), " ", "-")
				found = found || "#"+anchor == m[2]
			}
			if !found {
				t.Errorf("%s: no heading %s in %s", file, m[2], m[1])
			}
		}
	}
}
