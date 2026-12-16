package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const listLayout = `report:
  id: 50020
  name: X List
  data_items:
    - name: X
      sections:
        - type: header
          elements:
            - {text: TITLE}
            - {text: TOTAL, x: 50}
`

// The layouts of an app's printed reports are merged; one with a mistake, with a number that is
// not the app's or in the wrong folder stops the merge
func TestMergeReportLayouts(t *testing.T) {
	merge := func(file, text string) (string, error) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "core", "application.yaml"), baseApp)
		writeFile(t, filepath.Join(dir, "core", "tables", "customer.yaml"), coreCustomer)
		writeFile(t, filepath.Join(dir, "core", "reports", "101-customer-list.yaml"), "report:\n  id: 101\n")
		writeFile(t, filepath.Join(dir, "app", "application.yaml"), extApp)
		writeFile(t, filepath.Join(dir, "app", file), text)
		out := filepath.Join(dir, "out")
		return out, run(filepath.Join(dir, "core"), filepath.Join(dir, "app"), out, false)
	}
	out, err := merge("custom/reports/50020-x-list.yaml", listLayout)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"50020-x-list.yaml", "101-customer-list.yaml"} {
		_, err = os.Stat(filepath.Join(out, "reports", name))
		if err != nil {
			t.Error(err)
		}
	}
	for name, c := range map[string]struct{ file, text, want string }{
		"a base report":   {"custom/reports/101-mine.yaml", strings.Replace(listLayout, "50020", "101", 1), "outside the object series"},
		"unknown key":     {"custom/reports/50020-x-list.yaml", strings.Replace(listLayout, "x: 50", "left: 50", 1), "left"},
		"the file's name": {"custom/reports/x-list.yaml", listLayout, "50020"},
		"wrong folder":    {"reports/50020-x-list.yaml", listLayout, "custom/reports"},
	} {
		_, err = merge(c.file, c.text)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A layout's texts are needed in every language, but not those all reports share
func TestLayoutTextsChecked(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "core", "application.yaml"), baseApp)
	writeFile(t, filepath.Join(dir, "core", "tables", "customer.yaml"), coreCustomer)
	writeFile(t, filepath.Join(dir, "core", "pages", "21-customer-card.yaml"), coreCard)
	writeFile(t, filepath.Join(dir, "translations", "en-US", "reports.yaml"), "reports:\n  shared:\n    texts:\n      TOTAL: Total\n")
	writeFile(t, filepath.Join(dir, "app", "application.yaml"), extApp)
	writeFile(t, filepath.Join(dir, "app", "custom", "reports", "50020-x-list.yaml"), listLayout)
	keys, _ := missingKeys(t, options{core: filepath.Join(dir, "core"), apps: []string{filepath.Join(dir, "app")},
		translations: filepath.Join(dir, "translations")})
	got := strings.Join(keys, " ")
	if !strings.Contains(got, "reports.50020.caption") || !strings.Contains(got, "reports.50020.texts.TITLE") || strings.Contains(got, "TOTAL") {
		t.Errorf("missing: %s", got)
	}
}
