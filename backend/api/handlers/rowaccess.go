package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Row restrictions: a table whose rows a user may see through the table API depends on more
// than the permissions on the table itself (Document Attachment: the rows of the tables the
// user may read). A restriction gives the field and the values the user may see; the list
// queries (list, ids, copy, delete-many) get it as a filter in a group of its own, and a
// single record (card, modify, delete) outside it is not found.

// RowRestriction gives the field and its allowed values for the user; restricted false: every
// row. The values are whole numbers (any number of them), or one text, matched exactly.
type RowRestriction func(sess *session.Session) (field string, allowed []any, restricted bool)

// rowAccessFilterGroup is the filter group of a restriction (below the groups code uses and
// FindKeyFilterGroup)
const rowAccessFilterGroup = -2

var (
	rowMu           sync.RWMutex
	rowRestrictions = map[string]RowRestriction{}
)

// RestrictRows sets the restriction of a table (its registry name)
func RestrictRows(table string, fn RowRestriction) {
	rowMu.Lock()
	defer rowMu.Unlock()
	rowRestrictions[strings.ToUpper(table)] = fn
}

func rowRestriction(table string, sess *session.Session) (string, []any, bool) {
	rowMu.RLock()
	fn := rowRestrictions[strings.ToUpper(table)]
	rowMu.RUnlock()
	if fn == nil || sess == nil {
		return "", nil, false
	}
	return fn(sess)
}

// applyRowRestriction filters a list query to the rows the user may see
func applyRowRestriction(table ftables.Table, tableName string, sess *session.Session) {
	field, allowed, restricted := rowRestriction(tableName, sess)
	if !restricted {
		return
	}
	grouped, ok := table.(interface{ FilterGroup(group ...int) int })
	if !ok {
		return
	}
	previous := grouped.FilterGroup(rowAccessFilterGroup)
	defer grouped.FilterGroup(previous)
	if len(allowed) == 1 {
		text, isText := allowed[0].(string)
		if isText {
			// a text is matched exactly, never read as filter syntax; no such field: no row
			if !ftables.SetExactFilter(table, field, text) {
				table.SetFilter(field, "-2147483648")
			}
			return
		}
	}
	parts := make([]string, 0, len(allowed))
	for _, v := range allowed {
		n, isInt := v.(int)
		if isInt {
			parts = append(parts, strconv.Itoa(n))
		}
	}
	filter := strings.Join(parts, "|")
	if filter == "" {
		filter = "-2147483648" // no table: no row
	}
	table.SetFilter(field, filter)
}

// rowAllowed reports whether the user may see the record the table holds
func rowAllowed(table ftables.Table, tableName string, sess *session.Session) bool {
	field, allowed, restricted := rowRestriction(tableName, sess)
	if !restricted {
		return true
	}
	rec, ok := table.(interface{ FieldValue(no int) (any, bool) })
	if !ok {
		return false
	}
	for _, f := range table.GetFields() {
		if f.Name != field {
			continue
		}
		value, _ := rec.FieldValue(f.No)
		for _, a := range allowed {
			if sameRowValue(value, a) {
				return true
			}
		}
		return false
	}
	return false
}

// sameRowValue: a record's value equals an allowed one (a whole number, or a text exactly)
func sameRowValue(value, allowed any) bool {
	n, isInt := allowed.(int)
	if isInt {
		v, ok := value.(int)
		return ok && v == n
	}
	text, isText := allowed.(string)
	if !isText {
		return false
	}
	stringer, ok := value.(fmt.Stringer)
	if ok {
		return stringer.String() == text
	}
	v, ok := value.(string)
	return ok && v == text
}

// companyRows restricts a global log that names the company of each row (Change Log Entry,
// Bulk Delete Log, Security Event): a user sees the rows of the session's company, and every
// row only with the right in all companies — SUPER, or Read on the table, from a membership
// for all companies. A role in one company never shows other companies' rows.
func companyRows(table string) RowRestriction {
	return func(sess *session.Session) (string, []any, bool) {
		if sess.DB != nil && sess.UserID != "" {
			db := sess.DB.GetConnection()
			if db != nil {
				hasRoles, isSuper, perms := session.LoadPermissionsInAllCompanies(db, sess.DB.GetDBType(), strings.ToUpper(sess.UserID))
				if isSuper && !sess.OneCompany {
					return "", nil, false
				}
				all := &session.Session{}
				all.SetPermissions(hasRoles, isSuper, perms)
				if hasRoles && !sess.OneCompany && all.HasPermission(table, session.PermRead) {
					return "", nil, false
				}
			}
		}
		return "company", []any{sess.Company}, true
	}
}

func init() {
	for _, table := range []string{gtables.ChangeLogEntryTableName, gtables.BulkDeleteLogTableName, gtables.SecurityEventTableName} {
		RestrictRows(table, companyRows(table))
	}
	// Document Attachment: the attachments of the tables the user may read
	RestrictRows(gtables.DocumentAttachmentTableName, func(sess *session.Session) (string, []any, bool) {
		if sess.IsSuper {
			return "", nil, false
		}
		var allowed []any
		for id := range gtables.NewRecords() {
			name, ok := gtables.RegistryNameByID(id)
			if ok && sess.HasPermission(name, session.PermRead) {
				allowed = append(allowed, id)
			}
		}
		return "table_id", allowed, true
	})
}
