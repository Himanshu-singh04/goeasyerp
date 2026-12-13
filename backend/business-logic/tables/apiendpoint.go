package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// aPIEndpointLogic is the business logic of table 2000000161 API_Endpoint.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/apiendpoint/apiendpoint_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type aPIEndpointLogic struct{}

func init() { gtables.RegisterAPIEndpointLogic(aPIEndpointLogic{}) }

// OnInsert runs before a new record is inserted
func (aPIEndpointLogic) OnInsert(rec *gtables.APIEndpoint) error {
	return nil
}

// OnModify runs before a record is modified
func (aPIEndpointLogic) OnModify(rec *gtables.APIEndpoint) error {
	return nil
}

// OnDelete runs before a record is deleted
func (aPIEndpointLogic) OnDelete(rec *gtables.APIEndpoint) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (aPIEndpointLogic) OnRename(rec *gtables.APIEndpoint) error {
	return nil
}
