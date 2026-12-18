package codeunits

import (
	"fmt"
	"sync"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"

	// The table triggers (business logic) run for the records written here
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
)

var (
	registry       = make(map[int]fcodeunits.Factory)
	registryByName = make(map[string]int)
	routineNames   = make(map[int]string)
	routineApps    = make(map[int]string) // the extension app that registered it ("" the base application)
	registryMu     sync.RWMutex
)

// Register adds a codeunit factory to the registry; a number or name registered twice is a
// programming error (the second would replace the first)
func Register(id int, name string, factory fcodeunits.Factory) {
	registryMu.Lock()
	other, taken := registryByName[name]
	registryByName[name] = id
	registryMu.Unlock()
	if taken {
		panic(fmt.Sprintf("codeunit name %q registered twice (%d and %d)", name, other, id))
	}
	register(id, name, factory, 1)
}

// register adds a routine under its number; skip: the functions between the one that registers
// and this one (its file is the routine's, for Code Coverage)
func register(id int, name string, factory fcodeunits.Factory, skip int) {
	app := extensions.Registering(fmt.Sprintf("routine %d %s", id, name))
	objects.NoteSource(objects.TypeCodeunit, id, "", skip+1)
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, ok := registry[id]; ok {
		panic(fmt.Sprintf("codeunit %d registered twice (%s)", id, name))
	}
	registry[id] = factory
	routineNames[id] = name
	routineApps[id] = app
}

// Enabled reports whether a routine may run: the base application's always, an extension app's
// while the app is enabled
func Enabled(id int) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return extensions.Enabled(routineApps[id])
}

// Apps returns the app that registered each routine ("" the base application)
func Apps() map[int]string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	result := make(map[int]string, len(routineApps))
	for id, app := range routineApps {
		result[id] = app
	}
	return result
}

// Get retrieves a codeunit factory by ID
func Get(id int) (fcodeunits.Factory, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	factory, ok := registry[id]
	return factory, ok
}

// GetByName retrieves a codeunit factory by name
func GetByName(name string) (fcodeunits.Factory, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	id, ok := registryByName[name]
	if !ok {
		return nil, false
	}
	return registry[id], true
}

// List returns all registered codeunit IDs and names
func List() map[int]string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	result := make(map[int]string)
	for id, name := range routineNames {
		result[id] = name
	}
	return result
}

// Run runs a codeunit by its ID on a record (Codeunit.Run): the codeunit works in the
// record's database and company. It is an error when no codeunit has that ID, or when the
// record is not of the codeunit's source table.
func Run(id int, record interface {
	GetTableName() string
	GetDB() database.Executor
	GetCompany() string
	GetDBType() database.DBType
}) (fcodeunits.Result, error) {
	factory, ok := Get(id)
	if !ok {
		return fcodeunits.Result{}, fmt.Errorf("codeunit %d does not exist", id)
	}
	// a disabled app's routine does not run, however it is started
	if !Enabled(id) {
		return fcodeunits.Result{}, apperrors.AppDisabled()
	}
	cu := factory(record.GetDB(), record.GetCompany(), record.GetDBType())
	source := cu.SourceTable()
	if source != "" {
		newRecord, ok := gtables.GetTableFactory(source)
		if !ok || newRecord().GetTableName() != record.GetTableName() {
			return fcodeunits.Result{}, fmt.Errorf("codeunit %d %s runs on %s, not on %s", id, cu.Name(), source, record.GetTableName())
		}
	}
	return cu.Run(record)
}
