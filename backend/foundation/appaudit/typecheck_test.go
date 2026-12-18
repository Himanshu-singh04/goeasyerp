package appaudit

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestTypeCheckRefusesAttacks: the type check (S67, S68) refuses what the security review found
// an app could reach past the source scan, and passes what the app API allows — on the real
// base, joined to the test app testdata/typecheck/attacks by a workspace of its own
func TestTypeCheckRefusesAttacks(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the base's packages")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	app, err := filepath.Abs("testdata/typecheck/attacks")
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(t.TempDir(), "go.work")
	err = os.WriteFile(work, []byte("go 1.26.0\n\nuse (\n\t"+root+"\n\t"+app+"\n)\n\nreplace "+BaseModule+" v0.0.0 => "+root+"\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	r, err := TypeCheck(context.Background(), "attacks", root, app, []string{"GOWORK=" + work}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range r.Findings {
		got[f.Rule+" "+f.Key] = true
	}
	want := []string{
		RuleRecordSource + " deeper.GetCompany",    // the embedded run
		RuleRecordSource + " interface.GetCompany", // an interface naming it
		RuleRecordSource + " source.GetCompany",    // promoted from both
		RuleAPI + " backend/generated/tables/internal/customer.Customer.TableFields",
		RuleAPI + " backend/generated/tables/internal/language.Language.Rename",
		RuleAPI + " backend/business-logic/genjnl.GenJnlPostLine.RunWithoutCheck",
		RuleAPI + " backend/foundation/codeunits.CurrentAccess",
		RuleAPI + " backend/foundation/codeunits.GetCurrentContext",
		RuleAPI + " backend/generated/tables.GetSMTPSetup",
		RuleAPI + " backend/generated/tables/internal/smtpsetup.SMTPSetup.PlainPassword",
		RuleAPI + " backend/business-logic/tables.AIAgentOpenMailbox",
		RuleAPI + " backend/business-logic/reports.Layouts",
		RuleAPI + " backend/foundation/functions.Lookup",
		RuleAPI + " backend/generated/tables.RegisterTableFactory",
		RuleAPI + " backend/business-logic/setupchecklist.NoOfRecords",
		RuleAPI + " backend/business-logic/copytaxsetup.CopyTaxInfo",
		RuleAPI + " backend/foundation/i18n.TranslationService.LoadDir",
		RuleAPI + " backend/business-logic/codeunits.Run",
		RuleAPI + " unicode.Upper",
		RuleAPI + " backend/foundation/events.Event.Publish",
		RuleAPI + " backend/foundation/pages.Control.Values", // through the app's interface
		RuleGoStatement + " go",
		RuleAssign + " " + BaseModule + "/backend/business-logic/salesposting.OnAfterPost",
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("not refused: %s", w)
		}
	}
	pointer := slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Rule == RuleAssign && strings.HasPrefix(f.Key, "*") })
	if !pointer {
		t.Error("the overwrite through a pointer (*ev = *ev) is not refused")
	}
	for _, f := range r.Findings {
		for _, ok := range []string{"customer.Customer.FindSet", "tables.NewCustomer", "language.Language.FindFirst", "tables.NewLanguage", "genjnl.GenJnlPostLine.Run\x00", "genjnl.NewGenJnlPostLine", "codeunits.RoutineRun\x00"} {
			if strings.HasSuffix(f.Key+"\x00", ok) {
				t.Errorf("refused what the app API allows: %s", f)
			}
		}
	}
	t.Log(r.Text())
}
