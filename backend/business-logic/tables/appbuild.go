package tables

import (
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// appBuildLogic is the business logic of table 2000000154 App_Build.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/appbuild/appbuild_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type appBuildLogic struct{}

func init() { gtables.RegisterAppBuildLogic(appBuildLogic{}) }

// CheckWrite: a user who is SUPER in all companies only (the builder finishes a build)
func (appBuildLogic) CheckWrite(rec *gtables.AppBuild, change ftables.ChangeType) error {
	return appAdminSuperOnly(rec)
}
