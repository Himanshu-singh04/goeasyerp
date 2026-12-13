package objects

import (
	"runtime"
	"sync"
)

// Source is the file business logic of an object was registered from: a table's logic
// (Register<Table>Logic), a routine or report (Register), a page trigger, a page function.
// Code Coverage puts the lines it records under the object of their file.
type Source struct {
	File  string // the caller's file as the program knows it (with -trimpath: module path + path)
	Type  string // TypeTable, TypePage, TypeReport, TypeCodeunit
	ID    int    // the object number (0 for a table given by name)
	Table string // a table's registry name, when ID is not known where it is registered
	Weak  bool   // a page function's file: used only when no table logic, routine, report or page trigger is registered in it
}

var (
	sourcesMu sync.Mutex
	sources   []Source
)

// NoteSource records the file of the caller skip frames up (0: the function calling NoteSource)
// as business logic of an object. It runs at startup only (init), once per registration.
func NoteSource(objectType string, id int, table string, skip int) {
	note(objectType, id, table, false, skip+1)
}

// NoteFunctionSource is NoteSource for a page function (functions.Register): the weaker source
// of a file.
func NoteFunctionSource(objectType string, id int, table string, skip int) {
	note(objectType, id, table, true, skip+1)
}

func note(objectType string, id int, table string, weak bool, skip int) {
	_, file, _, ok := runtime.Caller(skip + 1)
	if !ok {
		return
	}
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	sources = append(sources, Source{File: file, Type: objectType, ID: id, Table: table, Weak: weak})
}

// Sources returns the noted sources in registration order.
func Sources() []Source {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	return append([]Source(nil), sources...)
}
