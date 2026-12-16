// Package reportlayout is the form of a printed report's layout file: its types, reading it and
// the checks that need only the file. The report engine (business-logic/reports) prints with it,
// and tools/extmerge checks an extension app's layouts with it before they are in a build.
package reportlayout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// A printed report has a layout: backend/definitions/reports/<id>-<name>.yaml, the page and,
// per data item, its sections (classic Header, GroupHeader, Body, GroupFooter, Footer,
// TransHeader, TransFooter) with the elements printed in them:
//
//	report:
//	  id: 204
//	  page: {size: A4, orientation: portrait, margins: {top: 12, bottom: 12, left: 15, right: 12}}
//	  data_items:
//	    - name: PageLoop
//	      sections:
//	        - type: header
//	          print_on_every_page: true
//	          elements:
//	            - {lines: company_address, x: 0, y: 0, width: 80}
//	            - {text: QUOTE, x: 120, y: 0, width: 63, align: right, size: 16, bold: true}
//
// Positions and sizes are millimetres from the section's top left corner (inside the page
// margins). An element prints one of: text (a text of the report, reports.<id>.texts.<key>),
// caption (a field caption: <field> of the section's data item or <DataItem>.<field>), field
// (a field's value, formatted in the user's language), value (a report value the triggers set
// with Run.SetValue), total (the sum of a field of the data item over the records printed so
// far — in a group footer over the group's records), total_value (the same of a value its
// trigger sets per record), lines (a value holding lines, one under the other), image (a value holding a
// picture), page_no, line (a line of the width, or of the height: vertical), box.

// Layout is a printed report's layout
type Layout struct {
	ID        int         `yaml:"id"`
	Name      string      `yaml:"name"`
	Page      PageSetup   `yaml:"page"`
	FontSize  float64     `yaml:"font_size"` // points (default 9)
	DataItems []*DataItem `yaml:"data_items"`
	File      string      `yaml:"-"` // the YAML file's name
	items     map[string]*DataItem
}

// PageSetup is the paper of a layout
type PageSetup struct {
	Size        string  `yaml:"size"`        // A4 (default) or Letter
	Orientation string  `yaml:"orientation"` // portrait (default) or landscape
	Margins     Margins `yaml:"margins"`
}

// Margins of the page in millimetres
type Margins struct {
	Top    float64 `yaml:"top"`
	Bottom float64 `yaml:"bottom"`
	Left   float64 `yaml:"left"`
	Right  float64 `yaml:"right"`
}

// DataItem is what a data item of the report prints
type DataItem struct {
	Name string `yaml:"name"` // the data item's name in the report's Definition
	// NewPagePerRecord: each record (after the first) starts on a new page
	NewPagePerRecord bool `yaml:"new_page_per_record"`
	// NewPagePerGroup: each group of the outermost group field (after the first) starts on a
	// new page
	NewPagePerGroup bool       `yaml:"new_page_per_group"`
	Sections        []*Section `yaml:"sections"`
	Totals          []string   `yaml:"-"` // the fields its total elements sum
	TotalValues     []string   `yaml:"-"` // the values its total_value elements sum
}

// Section types
const (
	SectionHeader = "header" // before the first record; with print_on_every_page at the top of every page too
	SectionBody   = "body"   // for each record
	SectionFooter = "footer" // after the last record
	// The groups of the data item's GroupFields: a group header before the first record of a
	// group (with print_on_every_page at the top of every page the group goes on to too), a
	// group footer after its last record — printed with that record's fields and values
	SectionGroupHeader = "group_header"
	SectionGroupFooter = "group_footer"
	SectionTransHeader = "trans_header" // at the top of a page the data item goes on to (carried-over totals)
	SectionTransFooter = "trans_footer" // at the bottom of a page the data item goes on from
)

var sectionTypes = map[string]bool{SectionHeader: true, SectionGroupHeader: true, SectionBody: true, SectionGroupFooter: true, SectionFooter: true, SectionTransHeader: true, SectionTransFooter: true}

// Section is a part of the printout of a data item
type Section struct {
	Type             string     `yaml:"type"`
	Group            string     `yaml:"group"`               // group_header, group_footer: the group field (of the data item's GroupFields)
	PrintOnEveryPage bool       `yaml:"print_on_every_page"` // header, group_header: at the top of every page
	Height           float64    `yaml:"height"`              // millimetres; 0: as high as its elements
	PrintIf          string     `yaml:"print_if"`            // printed only when this value is set (not blank, not 0, true)
	PrintUnless      string     `yaml:"print_unless"`        // not printed when this value is set
	Elements         []*Element `yaml:"elements"`
}

// Element is a thing printed in a section
type Element struct {
	// A text of the report: reports.<id>.texts.<key>, else reports.shared.texts.<key>
	Text string `yaml:"text"`
	// A field's caption: <field> of the section's data item, or <DataItem>.<field>
	Caption string `yaml:"caption"`
	// A field's value: <field> of the section's data item, or <DataItem>.<field>
	Field string `yaml:"field"`
	// A report value the triggers set with Run.SetValue
	Value string `yaml:"value"`
	// The sum of a field over the records printed so far (in a group footer: the group's)
	Total string `yaml:"total"`
	// TotalValue: the sum of a report value over the data item's records printed so far (the
	// value each record's trigger set)
	TotalValue string `yaml:"total_value"`
	// A report value holding lines (an address), printed one under the other
	Lines string `yaml:"lines"`
	// A report value holding a picture; needs width and height
	Image  string `yaml:"image"`
	PageNo bool   `yaml:"page_no"` // the page number
	Line   bool   `yaml:"line"`    // a line of the width; with a height and no width a vertical one
	Box    bool   `yaml:"box"`     // a frame; needs width and height

	X      float64 `yaml:"x"`      // millimetres from the left margin
	Y      float64 `yaml:"y"`      // millimetres from the section's top
	Width  float64 `yaml:"width"`  // millimetres; 0: to the right margin
	Height float64 `yaml:"height"` // millimetres
	Align  string  `yaml:"align"`  // left (default), right, center
	Bold   bool    `yaml:"bold"`
	Size   float64 `yaml:"size"` // points (default: the layout's font size)
	// DecimalPlaces of a decimal ("2:2": at least 2, at most 2 digits after the separator);
	// default: the field's, else 2:2 for values and totals
	DecimalPlaces string `yaml:"decimal_places"`
	// DecimalPlacesValue: a report value holding the decimal places when the report decides
	// them at run time (amounts rounded to whole numbers or thousands: "0:0"); when it is set it
	// takes the place of decimal_places
	DecimalPlacesValue string `yaml:"decimal_places_value"`
	BlankZero          bool   `yaml:"blank_zero"`   // a zero prints nothing
	Wrap               bool   `yaml:"wrap"`         // a long text goes on in lines below (the section grows)
	PrintIf            string `yaml:"print_if"`     // printed only when this report value is set (not blank, not 0, true)
	PrintUnless        string `yaml:"print_unless"` // not printed when this report value is set
}

// kinds: the sources that are set (a checked layout has one)
func (e *Element) kinds() []string {
	var kinds []string
	add := func(set bool, kind string) {
		if set {
			kinds = append(kinds, kind)
		}
	}
	add(e.Text != "", "text")
	add(e.Caption != "", "caption")
	add(e.Field != "", "field")
	add(e.Value != "", "value")
	add(e.Total != "", "total")
	add(e.TotalValue != "", "total_value")
	add(e.Lines != "", "lines")
	add(e.Image != "", "image")
	add(e.PageNo, "page_no")
	add(e.Line, "line")
	add(e.Box, "box")
	return kinds
}

// Kind is which of the element's sources is set ("" when none or several)
func (e *Element) Kind() string {
	kinds := e.kinds()
	if len(kinds) != 1 {
		return ""
	}
	return kinds[0]
}

// Tag names the element for tests ("field:amount", "text:TOTAL", "page_no")
func (e *Element) Tag() string {
	switch e.Kind() {
	case "text":
		return "text:" + e.Text
	case "caption":
		return "caption:" + e.Caption
	case "field":
		return "field:" + e.Field
	case "value":
		return "value:" + e.Value
	case "total":
		return "total:" + e.Total
	case "total_value":
		return "total_value:" + e.TotalValue
	case "lines":
		return "lines:" + e.Lines
	}
	return e.Kind()
}

var decimalPlacesPattern = regexp.MustCompile(`^\d+:\d+$`)

// Item returns the layout of a data item (nil when the data item prints nothing)
func (l *Layout) Item(name string) *DataItem {
	return l.items[name]
}

// SectionsOf returns the data item's sections of a type
func (i *DataItem) SectionsOf(sectionType string) []*Section {
	var sections []*Section
	for _, s := range i.Sections {
		if s.Type == sectionType {
			sections = append(sections, s)
		}
	}
	return sections
}

// GroupSectionsOf returns the data item's sections of a type of a group
func (i *DataItem) GroupSectionsOf(sectionType, group string) []*Section {
	var sections []*Section
	for _, s := range i.Sections {
		if s.Type == sectionType && s.Group == group {
			sections = append(sections, s)
		}
	}
	return sections
}

// ReadDir reads the layout files of a directory (none when it does not exist)
func ReadDir(dir string) (map[int]*Layout, error) {
	result := map[int]*Layout{}
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	for _, file := range files {
		layout, err := Read(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		other, ok := result[layout.ID]
		if ok {
			return nil, fmt.Errorf("%s: report %d already has the layout %s", filepath.Base(file), layout.ID, other.File)
		}
		result[layout.ID] = layout
	}
	return result, nil
}

// Read reads and checks the form of a layout file (reports.CheckLayout checks it
// against its report)
func Read(file string) (*Layout, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Report *Layout `yaml:"report"`
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	err = dec.Decode(&doc)
	if err != nil {
		return nil, err
	}
	layout := doc.Report
	if layout == nil {
		return nil, errors.New("the file has no report section")
	}
	layout.File = filepath.Base(file)
	prefix, _, _ := strings.Cut(layout.File, "-")
	id, err := strconv.Atoi(prefix)
	if err != nil || id != layout.ID {
		return nil, fmt.Errorf("the file name must start with the report number %d", layout.ID)
	}
	switch strings.ToLower(layout.Page.Size) {
	case "", "a4", "letter":
	default:
		return nil, fmt.Errorf("page size %q: A4 or Letter", layout.Page.Size)
	}
	switch strings.ToLower(layout.Page.Orientation) {
	case "", "portrait", "landscape":
	default:
		return nil, fmt.Errorf("orientation %q: portrait or landscape", layout.Page.Orientation)
	}
	if layout.FontSize == 0 {
		layout.FontSize = 9
	}
	layout.items = map[string]*DataItem{}
	for _, item := range layout.DataItems {
		if _, ok := layout.items[item.Name]; ok {
			return nil, fmt.Errorf("data item %s twice", item.Name)
		}
		layout.items[item.Name] = item
		totals := map[string]bool{}
		for i, s := range item.Sections {
			if !sectionTypes[s.Type] {
				return nil, fmt.Errorf("data item %s: section %d: type %q", item.Name, i+1, s.Type)
			}
			if s.PrintOnEveryPage && s.Type != SectionHeader && s.Type != SectionGroupHeader {
				return nil, fmt.Errorf("data item %s: section %d: print_on_every_page is for headers", item.Name, i+1)
			}
			grouped := s.Type == SectionGroupHeader || s.Type == SectionGroupFooter
			if grouped != (s.Group != "") {
				return nil, fmt.Errorf("data item %s: section %d (%s): group is for group_header and group_footer, which need it", item.Name, i+1, s.Type)
			}
			for j, e := range s.Elements {
				kinds := e.kinds()
				if len(kinds) != 1 {
					return nil, fmt.Errorf("data item %s: section %d (%s): element %d: one of text, caption, field, value, total, total_value, lines, image, page_no, line, box (has %v)", item.Name, i+1, s.Type, j+1, kinds)
				}
				switch e.Align {
				case "", "left", "right", "center":
				default:
					return nil, fmt.Errorf("data item %s: section %d: element %d: align %q", item.Name, i+1, j+1, e.Align)
				}
				if e.DecimalPlaces != "" && !decimalPlacesPattern.MatchString(e.DecimalPlaces) {
					return nil, fmt.Errorf("data item %s: section %d: element %d: decimal_places %q", item.Name, i+1, j+1, e.DecimalPlaces)
				}
				if (e.Image != "" || e.Box) && (e.Width <= 0 || e.Height <= 0) {
					return nil, fmt.Errorf("data item %s: section %d: element %d: an image or box needs width and height", item.Name, i+1, j+1)
				}
				if e.Total != "" && !totals["field:"+e.Total] {
					totals["field:"+e.Total] = true
					item.Totals = append(item.Totals, e.Total)
				}
				if e.TotalValue != "" && !totals["value:"+e.TotalValue] {
					totals["value:"+e.TotalValue] = true
					item.TotalValues = append(item.TotalValues, e.TotalValue)
				}
			}
		}
	}
	return layout, nil
}

// TextKeys returns the texts a layout prints (reports.<id>.texts.<key>), sorted
func (l *Layout) TextKeys() []string {
	seen := map[string]bool{}
	var keys []string
	for _, item := range l.DataItems {
		for _, s := range item.Sections {
			for _, e := range s.Elements {
				if e.Text != "" && !seen[e.Text] {
					seen[e.Text] = true
					keys = append(keys, e.Text)
				}
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// overlay: a directory whose layouts take the place of the application's (SetOverlay)
var overlay string

// SetOverlay reads the layouts of dir over the application's: an app's own, when its tests run
// in its folder (apptest), so that a changed layout counts without merging the app again. Set
// before the first report runs.
func SetOverlay(dir string) { overlay = dir }

// Load reads the application's layouts in dir, and the overlay's over them
func Load(dir string) (map[int]*Layout, error) {
	layouts, err := ReadDir(dir)
	if err != nil || overlay == "" {
		return layouts, err
	}
	own, err := ReadDir(overlay)
	if err != nil {
		return nil, err
	}
	for id, layout := range own {
		layouts[id] = layout
	}
	return layouts, nil
}
