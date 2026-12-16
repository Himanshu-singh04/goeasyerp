package reports

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/projectroot"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/reportlayout"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// A printed report has a layout: backend/definitions/reports/<id>-<name>.yaml — the form of the
// file, its sections and elements, is documented in foundation/reportlayout.

// Layout is a printed report's layout
type Layout = reportlayout.Layout

var (
	layoutsOnce sync.Once
	layouts     map[int]*Layout
	layoutsErr  error
)

// loadLayouts reads every layout once
func loadLayouts() (map[int]*Layout, error) {
	layoutsOnce.Do(func() {
		root, err := projectroot.Find()
		if err != nil {
			layoutsErr = err
			return
		}
		layouts, layoutsErr = reportlayout.Load(filepath.Join(root, "backend", "definitions", "reports"))
	})
	return layouts, layoutsErr
}

// CheckLayout checks a layout against its report: its data items exist, the fields its
// elements print exist in their tables
func CheckLayout(layout *Layout) error {
	factory, ok := Get(layout.ID)
	if !ok {
		return fmt.Errorf("layout %s: report %d does not exist", layout.File, layout.ID)
	}
	def := factory().Definition()
	tables := map[string]string{}
	groups := map[string][]string{}
	for _, item := range allDataItems(def.DataItems) {
		tables[item.Name] = item.Table
		groups[item.Name] = item.GroupFields
	}
	fields := func(table string) map[string]bool {
		names := map[string]bool{}
		if table == IntegerTable {
			names["number"] = true
			return names
		}
		f, ok := gtables.GetTableFactory(table)
		if !ok {
			return names
		}
		for _, field := range f().GetFields() {
			names[field.Name] = true
		}
		return names
	}
	for _, item := range layout.DataItems {
		_, ok := tables[item.Name]
		if !ok {
			return fmt.Errorf("layout %s: report %d has no data item %s", layout.File, layout.ID, item.Name)
		}
		if item.NewPagePerGroup && len(groups[item.Name]) == 0 {
			return fmt.Errorf("layout %s: %s: new_page_per_group without GroupFields", layout.File, item.Name)
		}
		for _, s := range item.Sections {
			if s.Group != "" && !slices.Contains(groups[item.Name], s.Group) {
				return fmt.Errorf("layout %s: %s: %s section of group %s: the data item's GroupFields are %v", layout.File, item.Name, s.Type, s.Group, groups[item.Name])
			}
			for _, e := range s.Elements {
				for _, ref := range []string{e.Field, e.Caption, e.Total} {
					if ref == "" {
						continue
					}
					refItem, field := item.Name, ref
					name, f, ok := strings.Cut(ref, ".")
					if ok {
						refItem, field = name, f
					}
					refTable, ok := tables[refItem]
					if !ok || layout.Item(refItem) == nil {
						return fmt.Errorf("layout %s: %s: %s: no data item %s in the layout", layout.File, item.Name, ref, refItem)
					}
					if !fields(refTable)[field] {
						return fmt.Errorf("layout %s: %s: %s: table %s has no field %s", layout.File, item.Name, ref, refTable, field)
					}
				}
			}
		}
	}
	return nil
}

// Layouts returns the layouts read (all reports with a layout are printed)
func Layouts() (map[int]*Layout, error) {
	return loadLayouts()
}

// testLayouts: layouts tests give their reports (setTestLayout)
var testLayouts = map[int]*Layout{}

// layoutOf returns a report's layout; nil for a processing-only report
func layoutOf(id int) (*Layout, error) {
	layout, ok := testLayouts[id]
	if ok {
		return layout, nil
	}
	all, err := loadLayouts()
	if err != nil {
		return nil, err
	}
	return all[id], nil
}

// appLayoutsChecked: the checks of the extension apps' layouts, made once per layout
var appLayoutsChecked sync.Map

// checkAppLayout checks an extension app's layout against its report before it prints (the base
// application's are checked by a test): a field or data item that does not exist is an error
// that names it, not an empty place on the paper
func checkAppLayout(layout *Layout) error {
	if layout == nil || !fromApp(layout.ID) {
		return nil
	}
	checked, ok := appLayoutsChecked.Load(layout)
	if !ok {
		checked, _ = appLayoutsChecked.LoadOrStore(layout, layoutCheck{CheckLayout(layout)})
	}
	return checked.(layoutCheck).err
}

type layoutCheck struct{ err error }

// Printed reports whether a report has a layout (prints)
func Printed(id int) bool {
	layout, err := layoutOf(id)
	return err == nil && layout != nil
}
