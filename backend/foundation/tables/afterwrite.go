package tables

import "sync"

// Written is one record's successful write, for the functions of OnWritten
type Written struct {
	Change  ChangeType
	changed func(field string) bool
}

// Changed reports whether the write changed the field (always for an insertion or deletion)
func (w Written) Changed(field string) bool {
	return w.Change != ChangeModification || w.changed(field)
}

var (
	writtenMu    sync.RWMutex
	writtenHooks = map[int]func(w Written) (key string, after func()){}
)

// OnWritten registers what follows a write of a record of the table, with or without triggers:
// after the statement hook says what to run — nil for nothing — once the write can be read by
// others (AfterCommit, once per key and transaction). A trigger runs before the write: what
// it tells the rest of the server may be read there before the change is.
func OnWritten(tableID int, hook func(w Written) (key string, after func())) {
	writtenMu.Lock()
	defer writtenMu.Unlock()
	writtenHooks[tableID] = hook
}

// written runs the table's OnWritten hook after a write (old: the record as read for a
// modification, nil when it is not known)
func (r *Rec) written(change ChangeType, old map[string]any) {
	if r.Temporary || r.TableID == 0 {
		return
	}
	writtenMu.RLock()
	hook := writtenHooks[r.TableID]
	writtenMu.RUnlock()
	if hook == nil {
		return
	}
	key, after := hook(Written{Change: change, changed: func(field string) bool {
		return old == nil || r.Fields.Changed(r.Ref, old, field)
	}})
	if after != nil {
		AfterCommit(r.Exec, key, after)
	}
}
