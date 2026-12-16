package reports

import (
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
)

// An extension app's layout that prints a field its report does not have is refused when the
// report runs, naming the field — not printed with an empty place
func TestAppLayoutIsCheckedWhenItPrints(t *testing.T) {
	const id, app = 99952, "99999999-0000-4000-8000-000000000052"
	extensions.Install(app, func() {
		Register(id, "app-layout-test", func() Report { return &printTest{copies: 1, lines: 1} })
	})
	layout := "report:\n  id: 99952\n  data_items:\n    - name: Line\n      sections:\n        - type: body\n          elements:\n            - {field: FIELD}\n"
	setTestLayout(t, id, "99952-wrong.yaml", strings.Replace(layout, "FIELD", "colour", 1))
	_, err := Execute(id, nil, "", database.DBTypeSQLite, RunOptions{})
	if err == nil || !strings.Contains(err.Error(), "colour") || !strings.Contains(err.Error(), "99952-wrong.yaml") {
		t.Errorf("error %v", err)
	}
	setTestLayout(t, id, "99952-right.yaml", strings.Replace(layout, "FIELD", "number", 1))
	_, err = Execute(id, nil, "", database.DBTypeSQLite, RunOptions{})
	if err != nil {
		t.Errorf("a right layout: %v", err)
	}
}
