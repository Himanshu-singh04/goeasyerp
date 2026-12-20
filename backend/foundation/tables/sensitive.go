package tables

import (
	"fmt"
	"strings"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
)

// Sensitive fields (YAML `sensitive: true`, e.g. User.password_hash) never leave the server
// through the generic table API and cannot be used to query it: a filter, sort or search on
// one would reveal its value piece by piece without ever returning it.
//
// Masked fields (YAML `masked: true`, ExtendedDatatype Masked, e.g. SMTP_Setup.password)
// are write-only secrets: the API sends MaskedValue instead of a value that is set ("" when
// empty) and accepts writes — MaskedValue sent back means "unchanged". They cannot be
// queried either.

// MaskedValue stands for the value of a masked field that has one (eight bullets).
const MaskedValue = "••••••••"

// sameFieldName reports whether a name from outside means the field name: the rule of
// TableFields.Index, which finds the column (lower case, not strings.EqualFold — the two differ
// for a few letters outside ASCII). Every check of a field by its name uses it, so that a name
// the column lookup accepts never passes a check.
func sameFieldName(name, given string) bool {
	return name == given || strings.ToLower(name) == strings.ToLower(given) //nolint:staticcheck // not EqualFold: see above
}

// CanonicalFieldNames gives the keys of data (a record from a client) that name a field of table
// in another spelling ("User_Name") the field's own name, so that everything after it can look
// fields up by their exact names. Two spellings of one field are refused: nobody can say which
// value counts. Keys that are no field are left alone.
func CanonicalFieldNames(table Table, data map[string]interface{}) error {
	if len(data) == 0 {
		return nil
	}
	fields := table.GetFields()
	names := make(map[string]string, len(fields))
	for _, f := range fields {
		names[strings.ToLower(f.Name)] = f.Name
	}
	var renamed []string
	for key := range data {
		if name, ok := names[strings.ToLower(key)]; ok && name != key {
			renamed = append(renamed, key)
		}
	}
	for _, key := range renamed {
		name := names[strings.ToLower(key)]
		if _, twice := data[name]; twice {
			return apperrors.InvalidRequestBody()
		}
		data[name] = data[key]
		delete(data, key)
	}
	return nil
}

// IsSensitive reports whether field is a sensitive field of table.
func IsSensitive(table Table, field string) bool {
	for _, f := range table.GetFields() {
		if sameFieldName(f.Name, field) {
			return f.Sensitive
		}
	}
	return false
}

// IsMasked reports whether field is a masked field of table.
func IsMasked(table Table, field string) bool {
	for _, f := range table.GetFields() {
		if sameFieldName(f.Name, field) {
			return f.Masked
		}
	}
	return false
}

// IsQueryableColumn reports whether field may be named in a filter, sort or search: a real
// column of the table (field names end up in SQL text) that is neither sensitive nor masked.
func IsQueryableColumn(table Table, field string) bool {
	return table.HasColumn(field) && !IsSensitive(table, field) && !IsMasked(table, field)
}

// DropMaskedPlaceholders removes masked fields sent back as MaskedValue from data (a write):
// the stored secret stays as it is.
func DropMaskedPlaceholders(table Table, data map[string]interface{}) {
	for _, f := range table.GetFields() {
		if f.Masked && data[f.Name] == MaskedValue {
			delete(data, f.Name)
		}
	}
}

// PublicMap is table.ToMap() without the sensitive fields and with masked fields as
// MaskedValue: use it for every record sent to a client.
func PublicMap(table Table) map[string]interface{} {
	m := table.ToMap()
	for _, f := range table.GetFields() {
		switch {
		case f.Sensitive:
			delete(m, f.Name)
		case f.Type == FieldTypeBlob:
			// a picture is served by its own endpoint: the record says whether there is one
			data, _ := m[f.Name].([]byte)
			m[f.Name] = len(data) > 0
		case f.Masked:
			if v, ok := m[f.Name]; ok && fmt.Sprint(v) != "" {
				m[f.Name] = MaskedValue
			} else {
				m[f.Name] = ""
			}
		}
	}
	return m
}

// IsReadOnly reports whether a field is read-only for the pages (YAML editable: false,
// classic Editable=No)
func IsReadOnly(table Table, field string) bool {
	for _, f := range table.GetFields() {
		if sameFieldName(f.Name, field) {
			return f.ReadOnly
		}
	}
	return false
}

// DropReadOnlyFields removes the read-only fields (editable: false) and pictures (BLOB) from data (a write from a
// page): an insert gets their initial value, a modify keeps the stored one — only business
// logic sets them (e.g. Last Date Modified). A read-only key field is kept on insert (keepKeys):
// its value comes from the list's filter or the subpage link (the currency of its exchange
// rates); on modify it is dropped, so it is never renamed.
func DropReadOnlyFields(table Table, data map[string]interface{}, keepKeys bool) {
	for _, f := range table.GetFields() {
		if f.ReadOnly && !(keepKeys && f.PrimaryKey) || f.Type == FieldTypeBlob {
			// a picture (BLOB) is written by its own endpoint only
			delete(data, f.Name)
		}
	}
}
