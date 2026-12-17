package tables

import (
	"errors"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// installedAppLogic is the business logic of table 2000000153 Installed_App.
// The apps are installed, removed, enabled and disabled by the SUPER-only functions of page 907
// (Install App, Uninstall App, Disable App …) and written by the server itself at startup; a
// user who is not SUPER in all companies changes no row directly through the table API.
type installedAppLogic struct{}

func init() { gtables.RegisterInstalledAppLogic(installedAppLogic{}) }

// OnInsert: a user who is SUPER in all companies only (code without a user — the server's own sync — may)
func (installedAppLogic) OnInsert(rec *gtables.InstalledApp) error {
	return appAdminSuperOnly(rec)
}

// OnModify: a user who is SUPER in all companies only
func (installedAppLogic) OnModify(rec *gtables.InstalledApp) error {
	return appAdminSuperOnly(rec)
}

// OnDelete: a user who is SUPER in all companies only
func (installedAppLogic) OnDelete(rec *gtables.InstalledApp) error {
	return appAdminSuperOnly(rec)
}

// OnRename: a user who is SUPER in all companies only
func (installedAppLogic) OnRename(rec *gtables.InstalledApp) error {
	return appAdminSuperOnly(rec)
}

// appAdminSuperOnly refuses a user who is not SUPER in all companies (internal code without a
// user is allowed): apps are installed for the whole installation
func appAdminSuperOnly(src ftables.Source) error {
	if !SuperInAllCompanies(src) {
		return errors.New(i18n.GetInstance().Message("ERR_APP_SUPER_ONLY", fcodeunits.CurrentLanguage()))
	}
	return nil
}
