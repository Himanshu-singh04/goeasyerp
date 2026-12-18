package tables

import (
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// changeLogSetupTableLogic is the business logic of table 403 Change_Log_Setup_Table: per
// table which changes the change log records (S47) — SUPER users only
type changeLogSetupTableLogic struct{}

func init() { gtables.RegisterChangeLogSetupTableLogic(changeLogSetupTableLogic{}) }

// CheckWrite: SUPER only; the change log reads its setup again
func (changeLogSetupTableLogic) CheckWrite(rec *gtables.ChangeLogSetupTable, change ftables.ChangeType) error {
	return changeLogSetupChange(rec)
}

// OnDelete deletes the table's field lines with it
func (changeLogSetupTableLogic) OnDelete(rec *gtables.ChangeLogSetupTable) error {
	changeLogSetupField := gtables.NewChangeLogSetupField(rec)
	changeLogSetupField.SetRange("table_no", rec.Table_no)
	_ = trusted.Run(func() error {
		changeLogSetupField.DeleteAll()
		return nil
	})
	return nil
}
