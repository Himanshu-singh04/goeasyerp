// Package registrationtest checks what an extension app may register. Its tests install a test
// app for the whole test binary, so they are kept apart from the other packages' tests.
package registrationtest

import (
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables" // the base's functions

	"errors"
	"fmt"
	"strings"
	"testing"

	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

const (
	testApp     = "33333333-3333-4333-8333-333333333333"
	appReport   = 50990
	appRoutine  = 50991
	baseReport  = 6   // Trial Balance
	baseRoutine = 901 // Create Demo Data
)

type emptyReport struct{}

func (emptyReport) Definition() *reports.Definition { return &reports.Definition{} }

func newEmptyReport() reports.Report { return emptyReport{} }

// panics runs fn and returns what it panicked with ("" when it did not)
func panics(fn func()) (message string) {
	defer func() {
		if r := recover(); r != nil {
			message = fmt.Sprint(r)
		}
	}()
	fn()
	return ""
}

// The test app registers a report and a routine of its series
func init() {
	extensions.Install(testApp, func() {
		reports.Register(appReport, "App Report", newEmptyReport)
		codeunits.RegisterRoutine(codeunits.Routine{ID: appRoutine, Name: "App Routine", Run: func(*codeunits.RoutineRun) error { return nil }})
	})
}

// An app never replaces a report, a routine or a page function another app or the base
// registered, nor the base an app's
func TestAppsDoNotReplaceRegistrations(t *testing.T) {
	checks := map[string]func(){
		"base report": func() { reports.Register(baseReport, "Replaced", newEmptyReport) },
		"base routine": func() {
			codeunits.RegisterRoutine(codeunits.Routine{ID: baseRoutine, Name: "Replaced", Run: func(*codeunits.RoutineRun) error { return nil }})
		},
		"base function": func() {
			functions.Register("table", "Customer_ledger_entry", "ShowDoc", functions.For(func(*gtables.CustomerLedgerEntry) (fcodeunits.Result, error) { return fcodeunits.Result{}, nil }))
		},
	}
	for name, register := range checks {
		var message string
		func() {
			defer func() {
				if r := recover(); r != nil {
					message = fmt.Sprint(r)
				}
			}()
			extensions.Install(fmt.Sprintf("44444444-4444-4444-8444-%012d", len(name)), register)
		}()
		if !strings.Contains(message, "registered") {
			t.Errorf("%s: an app replaced it (%q)", name, message)
		}
	}
	// the base does not replace the app's report
	if message := panics(func() { reports.Register(appReport, "Base Replacing", newEmptyReport) }); message == "" {
		t.Error("the base replaced an app's report")
	}
}

// A disabled app's report and routine do not run, also when code runs them
func TestDisabledAppsObjectsDoNotRun(t *testing.T) {
	extensions.SetDisabled(testApp)
	t.Cleanup(func() { extensions.SetDisabled() })

	_, err := reports.Execute(appReport, nil, "test", database.DBTypeSQLite, reports.RunOptions{})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAppDisabled {
		t.Errorf("a disabled app's report ran: %v", err)
	}
	rec := gtables.NewCustomer(ftables.DBSource(nil, "test", database.DBTypeSQLite))
	_, err = codeunits.Run(appRoutine, rec)
	if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrAppDisabled {
		t.Errorf("a disabled app's routine ran: %v", err)
	}
}

// Routines and reports are in the series of the app that registered them: one of another
// app's series, or of the base's, is refused
func TestObjectNumbersOfTheRegisteringApp(t *testing.T) {
	base, err := fapps.LoadBase()
	if err != nil {
		t.Fatal(err)
	}
	own := &fapps.App{ID: testApp}
	own.NumberSeries.Objects = []fapps.Range{{From: 50990, To: 50999}}
	other := &fapps.App{ID: "55555555-5555-4555-8555-555555555555"}
	other.NumberSeries.Objects = []fapps.Range{{From: 50980, To: 50999}}
	err = blapps.CheckObjectNumbers([]*fapps.App{base, own})
	if err != nil {
		t.Errorf("the app's objects in its series: %v", err)
	}
	// the app with an empty series of its own, its numbers in another app's
	own.NumberSeries.Objects = []fapps.Range{{From: 50970, To: 50979}}
	err = blapps.CheckObjectNumbers([]*fapps.App{base, own, other})
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("report %d App Report (registered by app %s)", appReport, testApp)) ||
		!strings.Contains(err.Error(), fmt.Sprintf("codeunit %d App Routine (registered by app %s)", appRoutine, testApp)) {
		t.Errorf("objects in another app's series: %v", err)
	}
}
