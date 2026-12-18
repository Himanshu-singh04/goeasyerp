// Package attacks is an app that tries what the app audit's type check must refuse (S67, S68):
// TestTypeCheckRefusesAttacks lists the findings it expects, by key. Each line is a path a
// security review found; an app passing the source scan could take it.
package attacks

import (
	"unicode"

	blcodeunits "github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/copytaxsetup"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/genjnl"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/salesposting"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/setupchecklist"
	bltables "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// a record source of the app's own through embedded fields (the run's GetDB, GetDBType)
type deeper struct{ *blcodeunits.RoutineRun }

// … and an interface naming one of the methods
type companyOnly interface{ GetCompany() string }

type source struct {
	companyOnly
	deeper
}

// an interface of the app that reaches a method the app API leaves out
type valuesOf interface{ Values() map[string]any }

func run(r *blcodeunits.RoutineRun, page *pages.Control) error {
	cust := gtables.NewCustomer(r)              // allowed
	_ = cust.FindSet()                          // allowed
	lang := gtables.NewLanguage(r)              // allowed: reading the languages
	_ = lang.FindFirst()                        // allowed
	_ = lang.Rename("XX")                       // the users' language codes follow a rename
	post := genjnl.NewGenJnlPostLine(r)         // allowed
	_ = post.Run(gtables.NewGenJournalLine(r))  // allowed: the line is checked
	_ = post.RunWithoutCheck(nil)               // posting a line nobody checked
	_ = cust.TableFields()                      // the shared field metadata
	_ = fcodeunits.CurrentAccess()              // the live session
	_ = fcodeunits.GetCurrentContext()          // the live run context
	smtp := gtables.GetSMTPSetup(r)             // a closed table
	_, _ = smtp.PlainPassword()                 // a secret
	_ = bltables.AIAgentOpenMailbox             // a network client
	_, _ = reports.Layouts()                    // the live layouts
	_, _ = functions.Lookup("table:Customer.X") // another registered function
	_ = gtables.RegisterTableFactory            // replacing a table
	_ = setupchecklist.NoOfRecords(r, "other", 18)
	copytaxsetup.CopyTaxInfo(r, "other", [4]bool{}, nil)
	_ = i18n.GetInstance().LoadDir("/etc")
	_ = blcodeunits.Run
	_ = unicode.Upper
	_ = salesposting.OnAfterPost.Publish(nil)
	var v valuesOf = page
	_ = v
	_ = source{}
	go func() {}()
	(salesposting.OnAfterPost) = nil
	ev := salesposting.OnAfterPost
	*ev = *ev
	return nil
}
