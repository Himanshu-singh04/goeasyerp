package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appPackageLogic is the business logic of table 2000000155 App_Package: the packages are written
// by Upload App and the development publish; a user who is not SUPER in all companies changes
// none through the API.
type appPackageLogic struct{}

func init() { gtables.RegisterAppPackageLogic(appPackageLogic{}) }

// OnInsert runs before a new record is inserted
func (appPackageLogic) OnInsert(rec *gtables.AppPackage) error {
	return appAdminSuperOnly(rec)
}

// OnModify runs before a record is modified
func (appPackageLogic) OnModify(rec *gtables.AppPackage) error {
	return appAdminSuperOnly(rec)
}

// OnDelete runs before a record is deleted
func (appPackageLogic) OnDelete(rec *gtables.AppPackage) error {
	return appAdminSuperOnly(rec)
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (appPackageLogic) OnRename(rec *gtables.AppPackage) error {
	return appAdminSuperOnly(rec)
}
