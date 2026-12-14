package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// developmentCopyLogic is the business logic of table 2000000169 Development_Copy.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/developmentcopy/developmentcopy_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type developmentCopyLogic struct{}

func init() { gtables.RegisterDevelopmentCopyLogic(developmentCopyLogic{}) }

// OnInsert runs before a new record is inserted
func (developmentCopyLogic) OnInsert(rec *gtables.DevelopmentCopy) error {
	return nil
}

// OnModify runs before a record is modified
func (developmentCopyLogic) OnModify(rec *gtables.DevelopmentCopy) error {
	return nil
}

// OnDelete runs before a record is deleted
func (developmentCopyLogic) OnDelete(rec *gtables.DevelopmentCopy) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (developmentCopyLogic) OnRename(rec *gtables.DevelopmentCopy) error {
	return nil
}
