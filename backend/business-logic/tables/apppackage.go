package tables

import (
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appPackageLogic is the business logic of table 2000000155 App_Package: the packages are written
// by Upload App and the development publish; a user who is not SUPER in all companies changes
// none through the API.
type appPackageLogic struct{}

func init() { gtables.RegisterAppPackageLogic(appPackageLogic{}) }

// CheckWrite: a user who is SUPER in all companies only
func (appPackageLogic) CheckWrite(rec *gtables.AppPackage, change ftables.ChangeType) error {
	return appAdminSuperOnly(rec)
}
