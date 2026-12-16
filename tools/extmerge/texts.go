package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/reportlayout"
)

// The texts an app needs (the translation helper): every caption its definitions need — its
// tables' captions, the fields and option values it adds (to its own tables and to others'), its
// pages' captions and calculated fields, the actions, sections and menu entries it adds — in
// every language of the base application, unless the base (or an app it depends on) has the
// text already; and every key the app has in one language (its messages too) in the others. A
// merge prints a warning when texts are missing; extmerge --check-texts lists them and fails.

// textNeed is a text the app needs: its key, the translation file it belongs in, what needs it
type textNeed struct {
	Key  string `json:"key"`
	File string `json:"file"`
	Why  string `json:"why"`
}

// missingText is a text the app lacks in a language, with a suggestion to start from (the
// app's text in another language, else the name in its definition)
type missingText struct {
	Language   string `json:"language"`
	Key        string `json:"key"`
	File       string `json:"file"` // translations/<language>/<file> of the app
	Why        string `json:"why"`
	Suggestion string `json:"suggestion"`
}

// unusedText is a key of the app's translations that none of its definitions needs (a typo in
// the key, or a removed object): a warning, since the app's code may read it
type unusedText struct {
	Language string `json:"language"`
	Key      string `json:"key"`
	File     string `json:"file"`
}

// textReport is the result for one app
type textReport struct {
	App     string        `json:"app"`
	Missing []missingText `json:"missing"`
	Unused  []unusedText  `json:"unused"`
}

// textFileOf: the translation file a key belongs in
func textFileOf(key string) string {
	section := strings.SplitN(key, ".", 2)[0]
	switch section {
	case "tables", "pages", "common", "messages", "errors", "reports", "codeunits":
		return section + ".yaml"
	}
	return "messages.yaml"
}

// checkAppTexts checks one app's texts against the merged definitions and translations (the
// base's, the apps' it depends on and its own)
func checkAppTexts(ext *apps.App, dir, mergedDefs, mergedTranslations string) (*textReport, error) {
	needs, suggestions, err := appTextNeeds(dir, mergedDefs)
	if err != nil {
		return nil, err
	}
	merged, err := translationKeys(mergedTranslations)
	if err != nil {
		return nil, err
	}
	own, ownFiles, err := appTranslations(filepath.Join(dir, "translations"))
	if err != nil {
		return nil, err
	}
	languages := make([]string, 0, len(merged))
	for lang := range merged {
		languages = append(languages, lang)
	}
	sort.Strings(languages)

	// every key the app has in one language is needed in all of them
	needed := map[string]textNeed{}
	definitionKeys := map[string]bool{}
	for _, n := range needs {
		needed[n.Key] = n
		definitionKeys[n.Key] = true
	}
	for lang, keys := range own {
		for key := range keys {
			if !codeText(key) {
				continue // a caption nothing needs: a warning below, not a text to add elsewhere
			}
			if _, ok := needed[key]; !ok {
				needed[key] = textNeed{Key: key, File: textFileOf(key), Why: "the app has it in " + lang}
			}
		}
	}
	keys := make([]string, 0, len(needed))
	for k := range needed {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	report := &textReport{App: ext.Name}
	for _, lang := range languages {
		for _, key := range keys {
			if _, ok := merged[lang][key]; ok {
				continue
			}
			if _, ok := merged[lang][sharedReportText(key)]; ok {
				continue // a text all reports share (reports.shared.texts)
			}
			n := needed[key]
			report.Missing = append(report.Missing, missingText{
				Language: lang, Key: key, File: "translations/" + lang + "/" + n.File, Why: n.Why,
				Suggestion: suggest(key, own, suggestions),
			})
		}
	}
	for _, lang := range sortedKeys(own) {
		for _, key := range sortedKeys(own[lang]) {
			if codeText(key) {
				continue // read by the app's code
			}
			if definitionKeys[key] {
				continue
			}
			report.Unused = append(report.Unused, unusedText{Language: lang, Key: key, File: "translations/" + lang + "/" + ownFiles[lang][key]})
		}
	}
	return report, nil
}

// sharedReportText: the key a report's text falls back to ("" when the key is not one)
func sharedReportText(key string) string {
	parts := strings.SplitN(key, ".", 3)
	if len(parts) != 3 || parts[0] != "reports" || !strings.HasPrefix(parts[2], "texts.") {
		return ""
	}
	return "reports.shared." + parts[2]
}

// codeText: a text the app's code reads (messages, errors, its routines' and reports' texts),
// not a caption of its definitions — needed in every language once it is in one
func codeText(key string) bool {
	section := strings.SplitN(key, ".", 2)[0]
	return section != "tables" && section != "pages" && section != "common"
}

// suggest: the app's text in en-US, else in another language, else the definition's name
func suggest(key string, own map[string]map[string]string, fromDefinitions map[string]string) string {
	if text, ok := own["en-US"][key]; ok {
		return text
	}
	for _, lang := range sortedKeys(own) {
		if text, ok := own[lang][key]; ok {
			return text
		}
	}
	return fromDefinitions[key]
}

// appTranslations reads the app's own texts: language → key → text, and the file of each key
func appTranslations(dir string) (map[string]map[string]string, map[string]map[string]string, error) {
	texts := map[string]map[string]string{}
	files := map[string]map[string]string{}
	languages, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return texts, files, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, l := range languages {
		if !l.IsDir() {
			continue
		}
		lang := l.Name()
		texts[lang] = map[string]string{}
		files[lang] = map[string]string{}
		paths, err := filepath.Glob(filepath.Join(dir, lang, "*.yaml"))
		if err != nil {
			return nil, nil, err
		}
		for _, p := range paths {
			flat, err := flatTranslations(p)
			if err != nil {
				return nil, nil, err
			}
			for k, v := range flat {
				texts[lang][k] = v
				files[lang][k] = filepath.Base(p)
			}
		}
	}
	return texts, files, nil
}

// appTextNeeds lists the texts the app's definitions need, and a suggestion for each (the name
// in the definition, made readable)
func appTextNeeds(dir, mergedDefs string) ([]textNeed, map[string]string, error) {
	var needs []textNeed
	suggestions := map[string]string{}
	add := func(key, why, name string) {
		needs = append(needs, textNeed{Key: key, File: textFileOf(key), Why: why})
		if _, ok := suggestions[key]; !ok {
			suggestions[key] = readable(name)
		}
	}
	tableFields := func(tableKey, tableName string, fields []interface{}) {
		for _, f := range fields {
			m, _ := f.(map[string]interface{})
			name := fieldString(m, "name")
			if name == "" {
				continue
			}
			caption := fieldString(m, "caption")
			if caption == "" {
				caption = name
			}
			add("tables."+tableKey+".fields."+name, fmt.Sprintf("field %s of table %s", name, tableName), caption)
			options, _ := m["options"].([]interface{})
			values := make([]string, len(options))
			for i, o := range options {
				values[i] = fmt.Sprint(o)
			}
			for i, key := range i18n.OptionKeys(values) {
				if key == "" {
					continue // the blank option " " shows blank
				}
				add("tables."+tableKey+".options."+name+"."+key, fmt.Sprintf("option %q of field %s of table %s", values[i], name, tableName), values[i])
			}
		}
	}

	// the app's own tables
	err := eachAppYAML(filepath.Join(dir, "custom", "tables"), false, func(file string, def map[string]interface{}) error {
		table, _ := def["table"].(map[string]interface{})
		name := registryName(table)
		if name == "" {
			return nil
		}
		key := i18n.Key(name)
		add("tables."+key+".caption", "table "+name, strings.TrimPrefix(name, strings.SplitN(name, "_", 2)[0]+"_"))
		fields, _ := table["fields"].([]interface{})
		tableFields(key, name, fields)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// the fields it adds to other tables
	tables, err := baseTables(mergedDefs)
	if err != nil {
		return nil, nil, err
	}
	err = eachAppYAML(filepath.Join(dir, "tables"), true, func(file string, def map[string]interface{}) error {
		ref, ok := parseObjectRef(def["extends_table"])
		if !ok {
			return nil
		}
		table, err := resolveObject("table", ref, tables)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		name := table.names[len(table.names)-1] // the API name when it has one: the registry's name
		fields, _ := def["fields"].([]interface{})
		tableFields(i18n.Key(name), name, fields)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// pages: its own and what it adds to others
	pageTexts := func(pageKey, pageName string, def map[string]interface{}, own bool) {
		if own {
			add("pages."+pageKey+".caption", "page "+pageName, strings.TrimPrefix(pageName, strings.SplitN(pageName, " ", 2)[0]+" "))
		}
		walkPage(def, func(kind, name string) {
			switch kind {
			case "action":
				add("common.actions."+i18n.Key(name), fmt.Sprintf("action %q on page %s", name, pageName), name)
			case "section":
				add("common.sections."+i18n.Key(name), fmt.Sprintf("section %q on page %s", name, pageName), name)
			case "calculated":
				add("pages."+pageKey+".fields."+name, fmt.Sprintf("calculated field %s on page %s", name, pageName), name)
			}
		})
	}
	err = eachAppYAML(filepath.Join(dir, "custom", "pages"), false, func(file string, def map[string]interface{}) error {
		page, _ := def["page"].(map[string]interface{})
		name := fieldString(page, "name")
		if name == "" {
			return nil
		}
		pageTexts(i18n.Key(name), name, page, true)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	pages, err := basePages(mergedDefs)
	if err != nil {
		return nil, nil, err
	}
	err = eachAppYAML(filepath.Join(dir, "pages"), true, func(file string, def map[string]interface{}) error {
		ref, ok := parseObjectRef(def["extends"])
		if !ok {
			return nil
		}
		page, err := resolveObject("page", ref, pages)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		pageTexts(i18n.Key(page.names[0]), page.names[0], def, false)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// menu entries
	err = eachAppYAML(filepath.Join(dir, "menus"), true, func(file string, def map[string]interface{}) error {
		var walk func(items interface{})
		walk = func(items interface{}) {
			list, _ := items.([]interface{})
			for _, it := range list {
				m, _ := it.(map[string]interface{})
				if name := fieldString(m, "name"); name != "" {
					add("common.menu."+i18n.Key(name), fmt.Sprintf("menu entry %q (%s)", name, fieldString(def, "extends")), name)
				}
				walk(m["items"])
			}
		}
		walk(def["items"])
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// the printed reports: their captions and the texts their layouts print
	layouts, err := reportlayout.ReadDir(filepath.Join(dir, "custom", "reports"))
	if err != nil {
		return nil, nil, fmt.Errorf("custom/reports: %w", err)
	}
	for id, layout := range layouts {
		report := fmt.Sprintf("reports.%d.", id)
		add(report+"caption", fmt.Sprintf("printed report %d (%s)", id, layout.File), layout.Name)
		for _, key := range layout.TextKeys() {
			add(report+"texts."+key, fmt.Sprintf("text %s of the layout %s", key, layout.File), key)
		}
	}

	// the routines its pages and menu entries run (the base's have their captions)
	for _, d := range []struct {
		dir        string
		extensions bool
	}{{filepath.Join("custom", "pages"), false}, {"pages", true}, {"menus", true}} {
		err = eachAppYAML(filepath.Join(dir, d.dir), d.extensions, func(file string, def map[string]interface{}) error {
			walkRoutines(def, func(id, name string) {
				add("codeunits."+id+".caption", fmt.Sprintf("routine %s (%s)", id, file), name)
			})
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return needs, suggestions, nil
}

// walkRoutines calls fn for every routine a definition runs (run_object: "codeunit:50210") with
// the name of the action or menu entry that runs it
func walkRoutines(v interface{}, fn func(id, name string)) {
	switch t := v.(type) {
	case map[string]interface{}:
		id, isRoutine := strings.CutPrefix(fieldString(t, "run_object"), "codeunit:")
		_, err := strconv.Atoi(id)
		if isRoutine && err == nil { // not a function of one ("codeunit:229.PrintSalesHeader")
			fn(id, fieldString(t, "name"))
		}
		for _, sub := range t {
			walkRoutines(sub, fn)
		}
	case []interface{}:
		for _, item := range t {
			walkRoutines(item, fn)
		}
	}
}

// registryName: a table's name in the registry and the translations — its api_name, else its name
func registryName(table map[string]interface{}) string {
	if api := fieldString(table, "api_name"); api != "" {
		return api
	}
	return fieldString(table, "name")
}

// walkPage calls fn for the actions (and menu items), sections and calculated fields of a page
// definition or page extension
func walkPage(def map[string]interface{}, fn func(kind, name string)) {
	var walk func(v interface{}, parent string)
	walk = func(v interface{}, parent string) {
		switch t := v.(type) {
		case map[string]interface{}:
			if t["calculated"] == true {
				if source := fieldString(t, "source"); source != "" {
					fn("calculated", source)
				}
			}
			for k, sub := range t {
				walk(sub, k)
			}
		case []interface{}:
			for _, item := range t {
				m, _ := item.(map[string]interface{})
				name := fieldString(m, "name")
				switch {
				case name == "":
				case parent == "actions" || parent == "items":
					fn("action", name)
				case parent == "sections":
					fn("section", name)
				}
				walk(item, parent)
			}
		}
	}
	walk(def, "")
}

// eachAppYAML calls fn for the app's definitions in dir: extension files (*.extend.yaml) or new
// objects (the other *.yaml); a missing dir has none
func eachAppYAML(dir string, extensions bool, fn func(file string, def map[string]interface{}) error) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".extend.yaml") != extensions {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		var def map[string]interface{}
		err = yaml.Unmarshal(data, &def)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		err = fn(filepath.Join(filepath.Base(dir), name), def)
		if err != nil {
			return err
		}
	}
	return nil
}

// readable: a definition's name as a first suggestion ("delivery_days" → "Delivery days")
func readable(name string) string {
	s := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// printTextReport writes the report for people: per language and file the missing keys with
// what needs them, then a snippet to paste into the file; the unused keys as warnings
func printTextReport(w io.Writer, r *textReport) {
	if len(r.Missing) == 0 {
		fmt.Fprintf(w, "✓ %s has every text in every language\n", r.App)
	} else {
		fmt.Fprintf(w, "%s lacks %d text(s):\n", r.App, len(r.Missing))
	}
	byFile := map[string][]missingText{}
	for _, m := range r.Missing {
		byFile[m.File] = append(byFile[m.File], m)
	}
	for _, file := range sortedKeys(byFile) {
		list := byFile[file]
		fmt.Fprintf(w, "\n%s — %d text(s) missing:\n", file, len(list))
		for _, m := range list {
			fmt.Fprintf(w, "  %s  (%s)\n", m.Key, m.Why)
		}
		fmt.Fprintf(w, "  to add (translate the suggestions):\n")
		for _, line := range strings.Split(strings.TrimRight(snippet(list), "\n"), "\n") {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
	if len(r.Unused) > 0 {
		fmt.Fprintf(w, "\nwarning: %d text(s) the app's definitions do not use (a misspelt key?):\n", len(r.Unused))
		for _, u := range r.Unused {
			fmt.Fprintf(w, "  %s: %s\n", u.File, u.Key)
		}
	}
}

// snippet: the missing keys as nested YAML with their suggestions
func snippet(list []missingText) string {
	root := map[string]interface{}{}
	for _, m := range list {
		parts := strings.Split(m.Key, ".")
		node := root
		for _, p := range parts[:len(parts)-1] {
			child, ok := node[p].(map[string]interface{})
			if !ok {
				child = map[string]interface{}{}
				node[p] = child
			}
			node = child
		}
		node[parts[len(parts)-1]] = m.Suggestion
	}
	var b strings.Builder
	var write func(m map[string]interface{}, indent string)
	write = func(m map[string]interface{}, indent string) {
		for _, k := range sortedKeys(m) {
			switch v := m[k].(type) {
			case map[string]interface{}:
				fmt.Fprintf(&b, "%s%s:\n", indent, k)
				write(v, indent+"  ")
			default:
				quoted, _ := json.Marshal(fmt.Sprint(v))
				fmt.Fprintf(&b, "%s%s: %s\n", indent, k, quoted)
			}
		}
	}
	write(root, "")
	return b.String()
}

// checkTexts merges the apps into a temporary folder (every check of a merge) and reports each
// app's texts; it fails when one lacks texts
func checkTexts(opts options, asJSON bool, w io.Writer) error {
	if opts.translations == "" {
		return fmt.Errorf("--check-texts needs --translations (the base translations)")
	}
	tmp, err := os.MkdirTemp("", "extmerge-texts-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	opts.output = filepath.Join(tmp, "definitions")
	opts.translationsOutput = filepath.Join(tmp, "translations")
	opts.goRoot = ""
	opts.quietTexts = true
	err = merge(opts)
	if err != nil {
		return err
	}
	if _, err := os.Stat(opts.translationsOutput); err != nil {
		// no app has translations: the merge copied nothing
		err = copyDir(opts.translations, opts.translationsOutput, false)
		if err != nil {
			return err
		}
	}
	reports, err := textReports(opts)
	if err != nil {
		return err
	}
	missing := 0
	for _, r := range reports {
		missing += len(r.Missing)
		if r.Missing == nil {
			r.Missing = []missingText{}
		}
		if r.Unused == nil {
			r.Unused = []unusedText{}
		}
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		err = enc.Encode(reports)
		if err != nil {
			return err
		}
	} else {
		for _, r := range reports {
			printTextReport(w, r)
		}
	}
	if missing > 0 {
		return fmt.Errorf("%d text(s) missing", missing)
	}
	return nil
}

// textReports checks every app of a merge (the merged outputs written)
func textReports(opts options) ([]*textReport, error) {
	var reports []*textReport
	for _, dir := range opts.apps {
		ext, err := apps.Load(filepath.Join(dir, "application.yaml"))
		if err != nil {
			return nil, err
		}
		r, err := checkAppTexts(ext, dir, opts.output, opts.translationsOutput)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ext.Name, err)
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// warnMissingTexts: after a merge, a warning per app that lacks texts (the build goes on: the
// pages show the names instead)
func warnMissingTexts(opts options, w io.Writer) error {
	if opts.translationsOutput == "" || opts.quietTexts {
		return nil
	}
	if _, err := os.Stat(opts.translationsOutput); err != nil {
		return nil
	}
	reports, err := textReports(opts)
	if err != nil {
		return err
	}
	for _, r := range reports {
		if len(r.Missing) > 0 {
			fmt.Fprintf(w, "warning: %s lacks %d text(s) in the base's languages (extmerge --check-texts lists them)\n", r.App, len(r.Missing))
		}
	}
	return nil
}
