package tables

import (
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// changeLogSetupLogic is the business logic of table 402 Change_Log_Setup: whether the change
// log records changes (S47; changelog.go) — SUPER users only
type changeLogSetupLogic struct{}

func init() { gtables.RegisterChangeLogSetupLogic(changeLogSetupLogic{}) }

// CheckWrite: SUPER only; the change log reads its setup again
func (changeLogSetupLogic) CheckWrite(rec *gtables.ChangeLogSetup, change ftables.ChangeType) error {
	return changeLogSetupChange(rec)
}

// changeLogSetupChange: a change of the setup is a SUPER user's, and the change log reads the
// setup again
func changeLogSetupChange(src ftables.Source) error {
	err := changeLogSuperOnly(src)
	if err != nil {
		return err
	}
	changeLogSetupChanged()
	return nil
}
