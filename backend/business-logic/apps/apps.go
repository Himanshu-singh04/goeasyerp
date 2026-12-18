// Package apps connects the installed apps (application.yaml, backend/foundation/apps) with
// the objects of this installation: every table, page and codeunit number must be in the
// series of an installed app, and the table Installed_App lists the apps.
package apps

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	fobjects "github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// CheckObjectNumbers returns an error listing every table, page, report and codeunit (registered
// or declared) whose number is not in the series of one of the installed apps
func CheckObjectNumbers(installed []*fapps.App) error {
	err := fapps.CheckOverlap(installed)
	if err != nil {
		return err
	}
	allowed := func(objectType string, id int) bool {
		for _, a := range installed {
			if a.ObjectAllowed(objectType, id) {
				return true
			}
		}
		return false
	}
	var outside []string
	for id, rec := range gtables.NewRecords() {
		if !allowed(fapps.Table, id) {
			outside = append(outside, fmt.Sprintf("table %d %s", id, rec.GetTableName()))
		}
	}
	for id, page := range pages.GetRegistry().GetAllPages() {
		if !allowed(fapps.Page, id) {
			outside = append(outside, fmt.Sprintf("page %d %s", id, page.Page.Name))
		}
	}
	// routines and reports: in the series of the app that registered them (the base
	// application's are its own — the first of installed), so an app cannot register a number
	// another app or the base owns, and a disabled app's objects are known by their numbers
	byID := map[string]*fapps.App{}
	for _, a := range installed {
		byID[a.ID] = a
	}
	registeredBy := func(app string) (*fapps.App, string) {
		if app == "" {
			if len(installed) == 0 {
				return nil, ""
			}
			return installed[0], ""
		}
		return byID[app], fmt.Sprintf(" (registered by app %s)", app)
	}
	routineApps := codeunits.Apps()
	for id, name := range codeunits.List() {
		owner, by := registeredBy(routineApps[id])
		if owner == nil || !owner.ObjectAllowed(fapps.Codeunit, id) {
			outside = append(outside, fmt.Sprintf("codeunit %d %s%s", id, name, by))
		}
	}
	reportApps := reports.Apps()
	for id, name := range reports.List() {
		owner, by := registeredBy(reportApps[id])
		if owner == nil || !owner.ObjectAllowed(fapps.Report, id) {
			outside = append(outside, fmt.Sprintf("report %d %s%s", id, name, by))
		}
	}
	// the objects the business-logic packages declare (library codeunits)
	for _, d := range fobjects.Declared() {
		if d.Type == fobjects.TypeCodeunit && !allowed(fapps.Codeunit, d.ID) {
			outside = append(outside, fmt.Sprintf("codeunit %d %s (%s)", d.ID, d.Name, d.Package))
		}
	}
	if len(outside) > 0 {
		sort.Strings(outside)
		return fmt.Errorf("objects outside the number series of the installed apps (or of the app that registered them): %s", strings.Join(outside, "; "))
	}
	return nil
}

// SyncInstalledApps writes one Installed_App row per installed app (inserted the first time,
// updated when the app's data changed) and removes the rows of apps no longer built in. An app
// chosen to install (Pending Install) keeps its row until a build includes it — in the version
// chosen, it is then Installed; an app built in that was chosen to uninstall stays Pending
// Removal until a build leaves it out.
func SyncInstalledApps(db database.Executor, dbType database.DBType, installed []*fapps.App) error {
	setInstalled(installed)
	now := types.NewDateTimeFromTime(time.Now())
	installedIDs := map[string]bool{}
	for _, a := range installed {
		installedIDs[a.ID] = true
	}
	var old gtables.InstalledApp
	old.InitWithDBType(db, "", dbType)
	var removed []string
	for found := old.FindSet(); found; found = old.Next() {
		if !installedIDs[old.App_id.String()] && old.Status != gtables.InstalledApp_Status.PendingInstall {
			removed = append(removed, old.App_id.String())
		}
	}
	for _, id := range removed {
		var rec gtables.InstalledApp
		rec.InitWithDBType(db, "", dbType)
		if rec.Get(types.NewText(id)) {
			err := trusted.Run(func() error { return rec.DeleteOrError(false) })
			if err != nil {
				return fmt.Errorf("installed app %s: %w", id, err)
			}
		}
	}
	for _, a := range installed {
		var rec gtables.InstalledApp
		rec.InitWithDBType(db, "", dbType)
		exists := rec.Get(types.NewText(a.ID))
		if !exists {
			rec.InitRecord()
			rec.App_id = types.NewText(a.ID)
			rec.Installed_at = now
		}
		// an update chosen (Pending Install of another version) waits for its build
		if exists && rec.Status == gtables.InstalledApp_Status.PendingInstall && rec.Version.String() != a.Version {
			continue
		}
		before := rec.ToMap()
		if rec.Status == gtables.InstalledApp_Status.PendingInstall {
			rec.Status = gtables.InstalledApp_Status.Installed
			clearBuiltSource(&rec)
		}
		setAppData(&rec, a)
		if exists && sameApp(before, rec.ToMap()) {
			continue
		}
		rec.Updated_at = now
		err := trusted.Run(func() error {
			if exists {
				return rec.ModifyOrError(true)
			}
			return rec.InsertOrError(true)
		})
		if err != nil {
			return fmt.Errorf("installed app %s: %w", a.Name, err)
		}
	}
	return nil
}

func sameApp(a, b map[string]interface{}) bool {
	for _, f := range []string{"name", "publisher", "contact", "version", "object_series", "field_series", "system_tables", "status"} {
		if fmt.Sprint(a[f]) != fmt.Sprint(b[f]) {
			return false
		}
	}
	return true
}

func seriesText(ranges []fapps.Range) string {
	parts := make([]string, len(ranges))
	for i, r := range ranges {
		parts[i] = r.String()
	}
	return strings.Join(parts, ", ")
}
