package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// missingKeys: "language key" of a check's missing texts, sorted
func missingKeys(t *testing.T, opts options) ([]string, []*textReport) {
	t.Helper()
	var out bytes.Buffer
	err := checkTexts(opts, true, &out)
	var reports []*textReport
	if jerr := json.Unmarshal(out.Bytes(), &reports); jerr != nil {
		t.Fatalf("%v: %s", jerr, out.String())
	}
	var keys []string
	for _, r := range reports {
		for _, m := range r.Missing {
			keys = append(keys, m.Language+" "+m.Key)
		}
	}
	sort.Strings(keys)
	if (err != nil) != (len(keys) > 0) {
		t.Errorf("error %v with %d missing", err, len(keys))
	}
	return keys, reports
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The check lists the captions the apps' definitions need in every language of the base — also
// for a field added to another app's table — and a code text the app has in one language only
func TestCheckTextsListsMissing(t *testing.T) {
	dir, opts := twoApps(t, rewardsApp)
	loyalty := filepath.Join(dir, "apps", "loyalty")
	writeFile(t, filepath.Join(loyalty, "translations", "en-US", "messages.yaml"), "messages:\n  LP_HELLO: Hello\n")

	keys, reports := missingKeys(t, opts)
	for _, want := range []string{
		"en-US tables.lp_tier.fields.code",     // Loyalty's own field
		"nb-NO tables.lp_tier.caption",         // its table, in a language it has no texts for
		"en-US pages.lp_tiers.caption",         // its page
		"en-US tables.lp_tier.fields.rw_bonus", // Rewards' field on Loyalty's table
		"nb-NO messages.LP_HELLO",              // a message in one language only
	} {
		if !has(keys, want) {
			t.Errorf("not listed: %s (got %v)", want, keys)
		}
	}
	for _, notWanted := range []string{"en-US tables.lp_tier.caption", "en-US messages.LP_HELLO"} {
		if has(keys, notWanted) {
			t.Errorf("listed, but the app has it: %s", notWanted)
		}
	}
	for _, r := range reports {
		for _, m := range r.Missing {
			if m.Key == "tables.lp_tier.caption" && m.Suggestion != "Loyalty Tier" {
				t.Errorf("suggestion %q: the app's en-US text expected", m.Suggestion)
			}
			if !strings.HasPrefix(m.File, "translations/"+m.Language+"/") || m.Why == "" {
				t.Errorf("file %q, why %q", m.File, m.Why)
			}
		}
	}
}

// An app with every text passes; a caption key no definition needs (misspelt) is a warning, not
// a text the other languages must have
func TestCheckTextsCompleteAndUnused(t *testing.T) {
	dir, opts := twoApps(t, rewardsApp)
	loyalty := filepath.Join(dir, "apps", "loyalty")
	rw := filepath.Join(dir, "apps", "rewards")
	for _, lang := range []string{"en-US", "nb-NO"} {
		writeFile(t, filepath.Join(loyalty, "translations", lang, "tables.yaml"),
			"tables:\n  lp_tier:\n    caption: Tier\n    fields:\n      code: Code\n      cdoe: Typo\n")
		writeFile(t, filepath.Join(loyalty, "translations", lang, "pages.yaml"), "pages:\n  lp_tiers:\n    caption: Tiers\n")
	}
	writeFile(t, filepath.Join(rw, "translations", "en-US", "tables.yaml"), "tables:\n  lp_tier:\n    fields:\n      rw_bonus: Bonus\n")
	writeFile(t, filepath.Join(rw, "translations", "nb-NO", "tables.yaml"), "tables:\n  lp_tier:\n    fields:\n      rw_bonus: Bonus\n")

	keys, reports := missingKeys(t, opts)
	if len(keys) != 0 {
		t.Fatalf("missing %v", keys)
	}
	unused := 0
	for _, r := range reports {
		for _, u := range r.Unused {
			unused++
			if u.Key != "tables.lp_tier.fields.cdoe" {
				t.Errorf("unused %s", u.Key)
			}
		}
	}
	if unused != 2 { // in both languages
		t.Errorf("%d unused", unused)
	}
}

// Option values, actions (also menu items), sections and menu entries the app adds; a text the
// base has already (an existing section) is not needed again
func TestTextNeeds(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app", "custom", "tables", "50000-x.yaml"),
		"table:\n  id: 50000\n  name: LP_X\n  fields:\n    - name: kind\n      no: 50000\n      type: Option\n      options: [\" \", \"Gold Card\", \"Gold-Card\"]\n")
	writeFile(t, filepath.Join(dir, "app", "custom", "pages", "50000-lp-x.yaml"),
		"page:\n  id: 50000\n  type: Card\n  name: LP X\n  source_table: LP_X\n  layout:\n    sections:\n      - name: Details\n        fields:\n          - source: total\n            calculated: true\n  actions:\n    - name: Tools\n      items:\n        - name: Recalculate\n")
	writeFile(t, filepath.Join(dir, "app", "menus", "admin.extend.yaml"),
		"extends: admin.yaml\nitems:\n  - name: Loyalty\n    items:\n      - name: X Cards\n        page_id: 50000\n      - name: Expire Points\n        run_object: \"codeunit:50010\"\n      - name: Print\n        run_object: \"codeunit:229.PrintSalesHeader\"\n")
	writeFile(t, filepath.Join(dir, "app", "custom", "reports", "50020-list.yaml"),
		"report:\n  id: 50020\n  name: X List\n  data_items:\n    - name: X\n      sections:\n        - type: header\n          elements:\n            - {text: TITLE}\n")
	writeFile(t, filepath.Join(dir, "defs", "tables", "x.yaml"), "table:\n  id: 1\n  name: Other\n")
	writeFile(t, filepath.Join(dir, "defs", "pages", "1-other.yaml"), "page:\n  id: 1\n  name: Other\n")

	needs, suggestions, err := appTextNeeds(filepath.Join(dir, "app"), filepath.Join(dir, "defs"))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, n := range needs {
		keys = append(keys, n.Key)
	}
	for _, want := range []string{
		"tables.lp_x.caption", "tables.lp_x.fields.kind",
		"tables.lp_x.options.kind.gold_card", "tables.lp_x.options.kind.gold_card_2",
		"pages.lp_x.caption", "pages.lp_x.fields.total", "common.sections.details",
		"common.actions.tools", "common.actions.recalculate",
		"common.menu.loyalty", "common.menu.x_cards",
		"codeunits.50010.caption",
		"reports.50020.caption", "reports.50020.texts.TITLE",
	} {
		if !has(keys, want) {
			t.Errorf("not needed: %s (got %v)", want, keys)
		}
	}
	if has(keys, "tables.lp_x.options.kind.") {
		t.Error("the blank option needs no text")
	}
	if has(keys, "codeunits.229.PrintSalesHeader.caption") || suggestions["codeunits.50010.caption"] != "Expire Points" {
		t.Errorf("routines: suggestion %q, keys %v", suggestions["codeunits.50010.caption"], keys)
	}
	if suggestions["tables.lp_x.caption"] != "X" || suggestions["pages.lp_x.caption"] != "X" {
		t.Errorf("suggestions %q, %q", suggestions["tables.lp_x.caption"], suggestions["pages.lp_x.caption"])
	}
}

// The report for people names the files and gives YAML to paste
func TestPrintTextReport(t *testing.T) {
	var out bytes.Buffer
	printTextReport(&out, &textReport{App: "Loyalty", Missing: []missingText{
		{Language: "nb-NO", Key: "tables.lp_tier.fields.code", File: "translations/nb-NO/tables.yaml", Why: "field code", Suggestion: "Code"},
		{Language: "nb-NO", Key: "tables.lp_tier.caption", File: "translations/nb-NO/tables.yaml", Why: "table", Suggestion: `Tier "A"`},
	}})
	text := out.String()
	for _, want := range []string{"Loyalty lacks 2 text(s)", "translations/nb-NO/tables.yaml — 2 text(s) missing", "      lp_tier:\n        caption: \"Tier \\\"A\\\"\"\n        fields:\n          code: \"Code\""} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}
