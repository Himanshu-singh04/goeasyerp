package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// codeCoverageObjectLogic is the business logic of table 2000000166 Code_Coverage_Object.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/codecoverageobject/codecoverageobject_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type codeCoverageObjectLogic struct{}

func init() { gtables.RegisterCodeCoverageObjectLogic(codeCoverageObjectLogic{}) }

// OnInsert runs before a new record is inserted
func (codeCoverageObjectLogic) OnInsert(rec *gtables.CodeCoverageObject) error {
	return nil
}

// OnModify runs before a record is modified
func (codeCoverageObjectLogic) OnModify(rec *gtables.CodeCoverageObject) error {
	return nil
}

// OnDelete runs before a record is deleted
func (codeCoverageObjectLogic) OnDelete(rec *gtables.CodeCoverageObject) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (codeCoverageObjectLogic) OnRename(rec *gtables.CodeCoverageObject) error {
	return nil
}
