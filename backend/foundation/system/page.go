package system

import (
	"reflect"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
)

// Action is how the user closed a page opened with RunModal
type Action int

const (
	ActionCancel       Action = iota // closed without OK (Esc), not in lookup mode
	ActionOK                         // closed with OK, not in lookup mode
	ActionLookupCancel               // lookup: closed without picking a record
	ActionLookupOK                   // lookup: OK or picked a record — read it with GetRecord
)

// PageRecord is a record a page is opened with (a generated record)
type PageRecord interface {
	FilterExpressions() []tables.FieldFilter
	KeyText() string
	GetFields() []tables.FieldInfo
	Get(primaryKey interface{}) bool
}

// Page is a page variable (Page): set it up, run it modally, and read the record the user
// picked — the classic pattern:
//
//	custList := system.NewPage(22) // Customer List
//	custList.SetTableView(&cust)   // the page shows cust's filters
//	custList.SetRecord(&cust)      // … positioned on cust
//	custList.LookupMode(true)      // OK and Cancel buttons
//	if custList.RunModal() == system.ActionLookupOK {
//		custList.GetRecord(&cust)
//	}
//
// The variable keeps its state after RunModal (it is not cleared); NewPage gives a fresh one.
type Page struct {
	id      int
	filters []tables.FieldFilter
	// fixedFilters: the record's filters of the groups other than 0 — the page keeps them, the
	// user cannot remove them (code's filter group 2)
	fixedFilters []tables.FieldFilter
	flowFilters  []tables.FieldFilter
	selectKey    string
	lookupMode   bool
	pickedKey    string
	pickedRow    string
	picked       bool
	params       map[string]string
}

// groupFilterRecord is a record that tells its filters per filter group (generated)
type groupFilterRecord interface {
	FilterExpressionsByGroup() map[int][]tables.FieldFilter
}

// flowFilterRecord is a record with FlowFilters (generated): SetTableView passes them on
type flowFilterRecord interface {
	FlowFilterExpressions() []tables.FieldFilter
}

// NewPage returns a page variable for a page (by its number)
func NewPage(pageID int) *Page {
	return &Page{id: pageID}
}

// SetTableView applies a record's filters and FlowFilters to the page (SetTableView): the
// filters of group 0 as the user's (the user changes them), the other groups' as the page's
// fixed filters (kept; two filters on one field in different groups both apply); a card page's period grid starts with the FlowFilters (Location Filter,
// Variant Filter, Bin Filter; the Date Filter's end is the period it starts on)
func (p *Page) SetTableView(rec PageRecord) {
	p.filters, p.fixedFilters = rec.FilterExpressions(), nil
	byGroup, ok := rec.(groupFilterRecord)
	if ok {
		p.filters = nil
		for group, filters := range byGroup.FilterExpressionsByGroup() {
			if group == 0 {
				p.filters = filters
			} else {
				p.fixedFilters = append(p.fixedFilters, filters...)
			}
		}
	}
	p.flowFilters = nil
	ff, ok := rec.(flowFilterRecord)
	if ok {
		p.flowFilters = ff.FlowFilterExpressions()
	}
}

// SetRecord makes the page open on a record (SetRecord)
func (p *Page) SetRecord(rec PageRecord) {
	p.selectKey = rec.KeyText()
}

// LookupMode switches lookup mode on or off (LookupMode): in lookup mode the page has OK and
// Cancel buttons and RunModal returns ActionLookupOK or ActionLookupCancel
// SetParam gives the page a parameter its functions and triggers read with PageParam (classic
// SetGenJnlLine on a page: Apply Customer Entries gets the journal line's Applies-to ID)
func (p *Page) SetParam(name, value string) {
	if p.params == nil {
		p.params = map[string]string{}
	}
	p.params[name] = value
}

// PageParam returns a parameter of the page the running code was started from ("" when none)
func PageParam(name string) string {
	return codeunits.CurrentPageParam(name)
}

func (p *Page) LookupMode(on bool) {
	p.lookupMode = on
}

// RunModal opens the page over the running codeunit and waits until the user closes it
// (RunModal). In lookup mode: OK, or picking a record with Enter or a double-click, returns
// ActionLookupOK; Cancel, the close button or Esc returns ActionLookupCancel. Otherwise the
// page has no Cancel button: closing it returns ActionOK. Without a dialog (a scheduled run) it
// returns ActionLookupCancel / ActionCancel; every run from a page has one.
func (p *Page) RunModal() Action {
	p.picked, p.pickedKey, p.pickedRow = false, "", ""
	answer := codeunits.RunPageFixed(p.id, p.filters, p.fixedFilters, p.flowFilters, p.selectKey, p.lookupMode, p.params)
	switch {
	case p.lookupMode && answer["action"] == "LookupOK":
		p.picked, p.pickedKey, p.pickedRow = true, answer["key"], answer["row"]
		return ActionLookupOK
	case p.lookupMode:
		return ActionLookupCancel
	case answer["action"] == "OK":
		return ActionOK
	}
	return ActionCancel
}

// GetRecord reads the record the user picked (the page's current record when it was closed)
// into rec (GetRecord); false when no record was picked, it no longer exists or it is outside
// the page's fixed filters. The key comes from the browser, so the filters the user must keep
// (filter group 2) are checked here; those of group 0 are the user's to change. A record of a
// table the user may not read is never read (the routine's own rights do not show its records).
func (p *Page) GetRecord(rec PageRecord) bool {
	return p.picked && canReadPicked(rec) && p.withinFixedFilters(rec) && getByKeyText(rec, p.pickedKey)
}

// canReadPicked reports whether the user may read the table of the record picked
func canReadPicked(rec PageRecord) bool {
	named, ok := rec.(interface{ GetTableName() string })
	if !ok {
		return false
	}
	return codeunits.CanRead(named.GetTableName())
}

// withinFixedFilters reports whether the picked record is one the page could show: within its
// fixed filters. It is looked up with a record of its own, so rec keeps its filters
func (p *Page) withinFixedFilters(rec PageRecord) bool {
	if len(p.fixedFilters) == 0 {
		return true
	}
	src, ok := rec.(tables.Source)
	if !ok {
		return false
	}
	check, ok := reflect.New(reflect.TypeOf(rec).Elem()).Interface().(filteredRecord)
	if !ok {
		return false
	}
	check.InitWithDBType(src.GetDB(), src.GetCompany(), src.GetDBType())
	if !getByKeyText(check, p.pickedKey) {
		return false
	}
	for _, f := range p.flowFilters {
		if check.SetFlowFilter(f.Field, f.Expression) != nil {
			return false
		}
	}
	// a group for each filter: two on one field both apply
	for i, f := range p.fixedFilters {
		check.FilterGroup(checkFilterGroup + i)
		if tables.ApplyFilter(check, f) != nil {
			return false
		}
	}
	return check.Find("=")
}

// checkFilterGroup is the first filter group withinFixedFilters uses
const checkFilterGroup = 10

// filteredRecord is a record the fixed filters can be checked on (a generated record)
type filteredRecord interface {
	tables.Table
	PageRecord
	FilterGroup(group ...int) int
	Find(which ...string) bool
}

// GetLastRow returns the row the user picked in a card page's period grid when it was closed
// with OK in lookup mode: a period's start date (ISO, classic GetLastDate) or the row's record
// key — a location, variant or bin (GetLastLocation, GetLastVariant, GetLastBin); "" when none
func (p *Page) GetLastRow() string {
	if !p.picked {
		return ""
	}
	return p.pickedRow
}

// RunModal opens a page with a record in one call (Page.RunModal(number, rec)): the record's
// filters and current record, and in lookup mode the picked record is read into rec when the
// result is ActionLookupOK. The same as a Page variable with SetTableView, SetRecord,
// LookupMode, RunModal and GetRecord.
func RunModal(pageID int, rec PageRecord, lookupMode bool) Action {
	page := NewPage(pageID)
	page.SetTableView(rec)
	page.SetRecord(rec)
	page.LookupMode(lookupMode)
	action := page.RunModal()
	if action == ActionLookupOK && !page.GetRecord(rec) {
		return ActionLookupCancel
	}
	return action
}

// getByKeyText reads the record with a key in KeyText form ("C01", or "A,B" for a composite
// primary key)
func getByKeyText(rec PageRecord, key string) bool {
	var pk []string
	for _, f := range rec.GetFields() {
		if f.PrimaryKey {
			pk = append(pk, f.Name)
		}
	}
	if len(pk) <= 1 {
		return rec.Get(key)
	}
	parts := strings.Split(key, ",")
	if len(parts) != len(pk) {
		return false
	}
	values := make(map[string]interface{}, len(pk))
	for i, name := range pk {
		values[name] = parts[i]
	}
	return rec.Get(values)
}
