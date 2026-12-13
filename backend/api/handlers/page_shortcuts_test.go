package handlers

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
)

// Keyboard shortcuts of the page actions:
//   - every action that is not a menu button has one (menu items may: the menu's underlined
//     letters reach the rest — frontend utils/mnemonics.ts);
//   - written as the frontend matches it (utils/shortcuts.ts getShortcutKey): Ctrl, Alt, Shift,
//     then the key;
//   - one action per key on a page;
//   - one key per action name on every page (Statistics is F7 everywhere);
//   - never a key the browsers keep or the pages use themselves.

// Keys the browsers keep or act on, and the pages' own keys (list and card built-ins)
var reservedShortcuts = map[string]string{
	"F1": "browser help", "F3": "browser find", "F5": "browser reload", "F6": "browser address bar / parts of a card",
	"F10": "browser menu", "F12": "developer tools", "Ctrl+F4": "closes the tab", "Alt+F4": "closes the window",
	"Ctrl+N": "browser", "Ctrl+T": "browser", "Ctrl+W": "browser", "Ctrl+Q": "browser", "Ctrl+L": "browser",
	"Ctrl+R": "browser", "Ctrl+H": "browser", "Ctrl+J": "browser", "Ctrl+K": "browser", "Ctrl+U": "browser",
	"Ctrl+G": "browser", "Ctrl+S": "browser",
	"Alt+D": "browser address bar", "Alt+E": "browser menu", "Alt+F": "browser menu", "Alt+V": "browser menu",
	"Alt+S": "browser menu", "Alt+B": "browser menu", "Alt+T": "browser menu", "Alt+H": "browser menu",
	"Ctrl+F": "find in the list", "Ctrl+F7": "the list's filter pane", "Ctrl+A": "select all", "Ctrl+C": "copy",
	"Ctrl+V": "paste", "Ctrl+O": "switch company", "F2": "edit a cell", "F4": "open a lookup", "F8": "copy from above",
	"Shift+F2": "assist edit", "Shift+F10": "row menu", "Ctrl+Shift+F12": "full screen modal",
	"Shift+F6": "parts of a card", "Alt+Shift+X": "the list's Export menu", "Ctrl+F8": "Zoom (every field of the record)",
}

// Ctrl+Alt+<letter> is AltGr on Windows with many keyboards (AltGr+Q types @ with Nordic ones):
// only the one already in use; F-keys with Ctrl+Alt switch the console on Linux
var allowedCtrlAlt = map[string]bool{"Ctrl+Alt+Q": true, "Ctrl+Alt+F9": true}

var shortcutForm = regexp.MustCompile(`^(Ctrl\+)?(Alt\+)?(Shift\+)?([A-Z0-9]|F([1-9]|1[0-2])|Esc|Insert|Delete|Enter)$`)

func TestPageActionShortcuts(t *testing.T) {
	registry := pages.GetRegistry()
	if err := registry.LoadPages(); err != nil {
		t.Fatalf("load pages: %v", err)
	}
	keysByName := map[string]map[string][]int{} // name → key → pages
	for _, page := range registry.GetAllPages() {
		id := page.Page.ID
		onPage := map[string]string{}
		var check func(actions []pages.Action, inMenu bool)
		check = func(actions []pages.Action, inMenu bool) {
			for _, a := range actions {
				if len(a.Items) > 0 {
					check(a.Items, true)
					continue
				}
				if a.Shortcut == "" {
					if !inMenu {
						t.Errorf("page %d: action %q has no shortcut", id, a.Name)
					}
					continue
				}
				k := a.Shortcut
				if !shortcutForm.MatchString(k) {
					t.Errorf("page %d: action %q: shortcut %q is not in the form Ctrl+Alt+Shift+Key", id, a.Name, k)
				}
				if why, ok := reservedShortcuts[k]; ok {
					t.Errorf("page %d: action %q: %s is kept for %s", id, a.Name, k, why)
				}
				if strings.HasPrefix(k, "Ctrl+Alt+") && !allowedCtrlAlt[k] {
					t.Errorf("page %d: action %q: %s is AltGr on many keyboards", id, a.Name, k)
				}
				if other, ok := onPage[k]; ok && other != a.Name {
					t.Errorf("page %d: %s is on %q and %q", id, k, other, a.Name)
				}
				onPage[k] = a.Name
				if keysByName[a.Name] == nil {
					keysByName[a.Name] = map[string][]int{}
				}
				keysByName[a.Name][k] = append(keysByName[a.Name][k], id)
			}
		}
		check(page.Page.Actions, false)
		for _, s := range page.Page.Layout.Sections {
			if s.Matrix != nil {
				check(s.Matrix.Actions, false)
			}
		}
	}
	for name, keys := range keysByName {
		if len(keys) < 2 {
			continue
		}
		var parts []string
		for k, ids := range keys {
			parts = append(parts, fmt.Sprintf("%s on pages %v", k, ids))
		}
		sort.Strings(parts)
		t.Errorf("action %q has different shortcuts: %s", name, strings.Join(parts, "; "))
	}
}
