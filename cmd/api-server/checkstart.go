package main

import (
	"fmt"
	"io"

	blapps "github.com/hansjlachmann/goeasyerp/backend/business-logic/apps"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// commandCheckStart: the app builder starts a new build's program once with it before the build
// counts as successful (cmd/app-builder): a program that stops while it starts — an app that
// panics in its init or Register — fails the build instead of being started by the server.
const commandCheckStart = "check-start"

// runCheckStart: what the program does when it starts, without a database. The packages' init
// functions — every app's Register (backend/installedapps) — ran before main; then the
// installed apps, their object numbers, the tables and the pages. It runs in the bundle's
// folder (its definitions and translations).
func runCheckStart(out io.Writer) int {
	installed, err := fapps.LoadInstalled()
	if err != nil {
		_, _ = fmt.Fprintf(out, "check-start: the installed apps: %v\n", err)
		return 1
	}
	err = blapps.CheckObjectNumbers(installed)
	if err != nil {
		_, _ = fmt.Fprintf(out, "check-start: %v\n", err)
		return 1
	}
	tables := len(gtables.NewRecords())
	pageCount := len(pages.GetRegistry().GetAllPages())
	_, _ = fmt.Fprintf(out, "check-start: the program starts — %d app(s), %d tables, %d pages\n", len(installed), tables, pageCount)
	return 0
}
