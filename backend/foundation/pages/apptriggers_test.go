package pages

import (
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
)

type testRecord struct{ no string }

// An app's triggers add to the page what the base application's left open: they lock more
// fields and unlock none, fill calculated fields nobody filled, filter fields nobody filtered;
// they stop with their app, and one that panics is an error
func TestAppTriggers(t *testing.T) {
	const page = 456 // No. Series: calculated fields in its list
	def, err := GetRegistry().GetPage(page)
	if err != nil {
		t.Fatal(err)
	}
	var calculated []string
	for _, f := range def.Page.Layout.Repeater.Fields {
		if f.Calculated {
			calculated = append(calculated, f.Source)
		}
	}
	if len(calculated) < 2 {
		t.Fatalf("calculated fields of page %d: %v", page, calculated)
	}
	byBase, byApp := calculated[0], calculated[1]

	var show func(page *Control)
	var open func(page *Open) error
	OnAfterGetRecord(page, func(_ *testRecord, page *Control) {
		page.SetEditable("locked", false)
		page.SetVisible("hidden", false)
		page.SetEditable("open", true)
		page.SetValue(byBase, "base")
	})
	OnOpenPage(page, func(_ *testRecord, page *Open) error {
		page.SetFilter("type", 1)
		page.SetParam("batch", "DEFAULT")
		return nil
	})
	const app = "page-trigger-test"
	extensions.Install(app, func() {
		AddAfterGetRecord(page, func(_ *testRecord, page *Control) { show(page) }, 0)
		AddNewRecord(page, func(rec, _ *testRecord, _ bool) { rec.no = "APP" }, 0)
		AddOpenPage(page, func(_ *testRecord, page *Open) error { return open(page) }, 0)
	})
	t.Cleanup(func() { extensions.SetDisabled() })

	show = func(page *Control) {
		page.SetEditable("locked", true)
		page.SetVisible("hidden", true)
		page.SetEditable("open", false)
		page.SetEditable("own", true)
		page.SetValue(byApp, "app")
	}
	control, err := RunAfterGetRecordControl(page, &testRecord{})
	if err != nil {
		t.Fatal(err)
	}
	states := control.States()
	if *states["locked"].Editable || *states["hidden"].Visible || *states["open"].Editable || !*states["own"].Editable {
		t.Errorf("field states %v", states)
	}
	if control.Values()[byBase] != "base" || control.Values()[byApp] != "app" {
		t.Errorf("values %v", control.Values())
	}

	for name, tc := range map[string]struct {
		show func(page *Control)
		want string
	}{
		"a field of the table":   {func(page *Control) { page.SetValue("description", "x") }, "not a calculated field"},
		"the base's value":       {func(page *Control) { page.SetValue(byBase, "x") }, "already has a value"},
		"a trigger that crashes": {func(*Control) { panic("boom") }, "crashed: boom"},
	} {
		show = tc.show
		_, err = RunAfterGetRecordControl(page, &testRecord{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	open = func(page *Open) error {
		page.SetFilterExpression("status", "<2")
		page.SetParam("own", "1")
		return nil
	}
	opened, err := RunOpenPage(page, &testRecord{}, map[string]string{"batch": "X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opened.Filters()) != 2 || opened.Param("own") != "1" || opened.Param("batch") != "DEFAULT" {
		t.Errorf("opened with %v, %v", opened.Filters(), opened.Params())
	}
	for name, trigger := range map[string]func(page *Open) error{
		"the base's filter":    func(page *Open) error { page.SetFilter("Type", 2); return nil },
		"the base's parameter": func(page *Open) error { page.SetParam("batch", "OTHER"); return nil },
	} {
		open = trigger
		_, err = RunOpenPage(page, &testRecord{}, nil)
		if err == nil || !strings.Contains(err.Error(), "already has a") {
			t.Errorf("%s replaced: %v", name, err)
		}
	}

	rec := &testRecord{}
	if err := RunNewRecord(page, rec, &testRecord{}, false); err != nil || rec.no != "APP" || !HasNewRecordTriggers(page) {
		t.Errorf("new record %+v, %v", rec, err)
	}
	extensions.SetDisabled(app)
	rec = &testRecord{}
	if err := RunNewRecord(page, rec, &testRecord{}, false); err != nil || rec.no != "" || HasNewRecordTriggers(page) {
		t.Errorf("disabled app: new record %+v, %v", rec, err)
	}
	control, err = RunAfterGetRecordControl(page, &testRecord{})
	if err != nil || control.Values()[byApp] != nil || !HasRecordTriggers(page) {
		t.Errorf("disabled app: values %v, %v", control.Values(), err)
	}
}
