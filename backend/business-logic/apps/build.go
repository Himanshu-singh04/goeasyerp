package apps

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// Building the extension apps in the installation (App Build Setup: Builds By = Local Builder).
// Build Apps records a build request (App Build, Requested) with the build list as it is then;
// the builder (cmd/app-builder) builds the program with the apps into a bundle and records the
// result, and the backend switches to the bundle by itself.

func init() {
	functions.Register("table", gtables.AppBuildTableName, "ShowLog", functions.For(ShowLog))
	functions.Register("table", gtables.InstalledAppTableName, "BuildApps", functions.For(BuildApps))
}

// ShowLog gives the builder's output of a build as a text file
func ShowLog(rec *gtables.AppBuild) (fcodeunits.Result, error) {
	lang := fcodeunits.CurrentLanguage()
	err := superOnly(rec, lang)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	if len(rec.Log) == 0 {
		return fcodeunits.Result{}, errors.New(i18n.GetInstance().Message("ERR_APP_BUILD_NO_LOG", lang))
	}
	return fcodeunits.Result{Success: true, Data: map[string]interface{}{
		"file":     base64.StdEncoding.EncodeToString(rec.Log),
		"filename": fmt.Sprintf("app-build-%d.log", rec.Entry_no),
	}}, nil
}

// BuildApps asks the installation's builder to build the program with the planned apps (App
// Build Setup: Builds By = Local Builder): an App Build request with the build list as it is now
func BuildApps(rec *gtables.InstalledApp) (fcodeunits.Result, error) {
	ts := i18n.GetInstance()
	lang := fcodeunits.CurrentLanguage()
	err := superOnly(rec, lang)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	setup := gtables.GetAppBuildSetup(rec)
	if setup.Builds_by != gtables.AppBuildSetup_Builds_by.LocalBuilder {
		return fcodeunits.Result{}, errors.New(ts.Message("ERR_APP_LOCAL_BUILDER_ONLY", lang))
	}
	build, err := RequestBuild(rec, gtables.AppBuild_Trigger.User)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	recordAdministration(fmt.Sprintf("build apps (build %d: %s)", build.Entry_no, build.Apps.String()))
	text := ts.MessageWithParams("APP_BUILD_REQUESTED", lang, fmt.Sprint(build.Entry_no), build.Apps.String())
	return fcodeunits.Result{Success: true, Message: text}, nil
}

// RequestBuild records a build request of the planned apps (refused while another build is
// requested or running)
func RequestBuild(src *gtables.InstalledApp, trigger gtables.AppBuildTrigger) (*gtables.AppBuild, error) {
	err := refusePending(src)
	if err != nil {
		return nil, err
	}
	list, err := plannedBuild(src)
	if err != nil {
		return nil, err
	}
	return insertBuild(src, list, trigger)
}

// refusePending refuses a request while another build is requested or running
func refusePending(src *gtables.InstalledApp) error {
	pending := gtables.NewAppBuild(src)
	pending.SetFilter("status", fmt.Sprintf("%d|%d", gtables.AppBuild_Status.Requested, gtables.AppBuild_Status.Running))
	if pending.FindFirst() {
		lang := fcodeunits.CurrentLanguage()
		return errors.New(i18n.GetInstance().MessageWithParams("ERR_APP_BUILD_PENDING", lang, fmt.Sprint(pending.Entry_no)))
	}
	return nil
}

// RequestUpgradeBuild: a server of a new version found no bundle of its version while apps are
// installed (it waits in maintenance) — the apps as installed and chosen, read from their
// application.yaml in Installed App, are built for this version (Base Upgrade). Nothing when a
// build is already requested or running.
//
// leaveOut (the server setting APP_BUILD_LEAVE_OUT: app IDs or names) are left out of the build:
// an app whose build fails, or whose program does not start, would keep the server in
// maintenance. They become Pending Install — kept in Installed Apps, not built in — so a SUPER
// user can uninstall them or build them again (another version) once the server runs.
func RequestUpgradeBuild(db database.Executor, dbType database.DBType, leaveOut []string) (*gtables.AppBuild, error) {
	var src gtables.InstalledApp
	src.InitWithDBType(db, "", dbType)
	if refusePending(&src) != nil {
		return nil, nil
	}
	base, err := fapps.LoadBase()
	if err != nil {
		return nil, err
	}
	var planned []*fapps.App
	var leaving []string
	rec := gtables.NewInstalledApp(&src)
	for found := rec.FindSet(); found; found = rec.Next() {
		if rec.App_id.String() == base.ID || rec.Status == gtables.InstalledApp_Status.PendingRemoval {
			continue
		}
		if leftOut(rec, leaveOut) {
			leaving = append(leaving, rec.App_id.String())
			continue
		}
		app, err := fapps.Parse(rec.Manifest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rec.Name, err)
		}
		planned = append(planned, app)
	}
	list, err := buildListOf(&src, base, planned)
	if err != nil {
		return nil, err
	}
	// the server itself asks for this build
	var build *gtables.AppBuild
	err = trusted.Run(func() error {
		for _, id := range leaving {
			app := gtables.NewInstalledApp(&src)
			if app.Get(types.NewText(id)) && app.Status != gtables.InstalledApp_Status.PendingInstall {
				app.Status = gtables.InstalledApp_Status.PendingInstall
				err := app.ModifyOrError(false)
				if err != nil {
					return err
				}
			}
		}
		build, err = insertBuild(&src, list, gtables.AppBuild_Trigger.BaseUpgrade)
		return err
	})
	return build, err
}

// EnvLeaveOut: the server setting naming the apps a build after an upgrade leaves out (app IDs
// or names, separated by commas)
const EnvLeaveOut = "APP_BUILD_LEAVE_OUT"

// LeaveOut reads EnvLeaveOut
func LeaveOut() []string {
	var names []string
	for _, part := range strings.Split(os.Getenv(EnvLeaveOut), ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			names = append(names, part)
		}
	}
	return names
}

// leftOut: the app is named in leaveOut (its ID or its name, upper and lower case alike)
func leftOut(rec *gtables.InstalledApp, leaveOut []string) bool {
	for _, name := range leaveOut {
		if strings.EqualFold(name, rec.App_id.String()) || strings.EqualFold(name, rec.Name.String()) {
			return true
		}
	}
	return false
}

// insertBuild records a build request of the build list
func insertBuild(src *gtables.InstalledApp, list fapps.BuildList, trigger gtables.AppBuildTrigger) (*gtables.AppBuild, error) {
	lang := fcodeunits.CurrentLanguage()
	snapshot, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	build := gtables.NewAppBuild(src)
	entryNo := 1
	if build.FindLast() {
		entryNo = build.Entry_no + 1
	}
	build.Init()
	build.Entry_no = entryNo
	build.Status = gtables.AppBuild_Status.Requested
	build.Base_version = types.NewText(list.Base.Version)
	build.Trigger = trigger
	build.Requested_by = types.NewCode(system.CopyStr(fcodeunits.CurrentUserID(), 1, 50))
	build.Requested_at = types.NewDateTimeFromTime(time.Now())
	build.Apps = types.NewText(system.CopyStr(buildAppsText(list, lang), 1, 250))
	build.Build_list = snapshot
	err = build.InsertOrError(false)
	if err != nil {
		return nil, err
	}
	return build, nil
}

// buildAppsText: the apps of a build list as text (Name version, …)
func buildAppsText(list fapps.BuildList, lang string) string {
	if len(list.Apps) == 0 {
		return i18n.GetInstance().Message("APP_BUILD_NO_APPS", lang)
	}
	parts := make([]string, len(list.Apps))
	for i, a := range list.Apps {
		parts[i] = a.Name + " " + a.Version
	}
	return strings.Join(parts, ", ")
}
