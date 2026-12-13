package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// codeCoverageLineLogic is the business logic of table 2000000167 Code_Coverage_Line.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/codecoverageline/codecoverageline_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type codeCoverageLineLogic struct{}

func init() { gtables.RegisterCodeCoverageLineLogic(codeCoverageLineLogic{}) }

// OnInsert runs before a new record is inserted
func (codeCoverageLineLogic) OnInsert(rec *gtables.CodeCoverageLine) error {
	return nil
}

// OnModify runs before a record is modified
func (codeCoverageLineLogic) OnModify(rec *gtables.CodeCoverageLine) error {
	return nil
}

// OnDelete runs before a record is deleted
func (codeCoverageLineLogic) OnDelete(rec *gtables.CodeCoverageLine) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (codeCoverageLineLogic) OnRename(rec *gtables.CodeCoverageLine) error {
	return nil
}
