package pages

import (
	"fmt"
	"log"
	"runtime/debug"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
)

// trigger is a registered page trigger and the extension app that registered it ("" the base
// application). An app's trigger adds to what the triggers before it did to the page, it does
// not undo it: a field they made read-only or hid stays so, and their values, filters and
// parameters are not replaced. It does not run while its app is disabled.
type trigger[F any] struct {
	app string
	fn  F
}

// add appends a trigger of the app whose Register is running
func add[F any](triggers []trigger[F], fn F) []trigger[F] {
	return append(triggers, trigger[F]{app: extensions.Registering("a page trigger"), fn: fn})
}

// enabled returns the triggers without those of disabled apps (the list itself when none is)
func enabled[F any](triggers []trigger[F]) []trigger[F] {
	for i, t := range triggers {
		if extensions.Enabled(t.app) {
			continue
		}
		out := append([]trigger[F](nil), triggers[:i]...)
		for _, t := range triggers[i:] {
			if extensions.Enabled(t.app) {
				out = append(out, t)
			}
		}
		return out
	}
	return triggers
}

// run runs a trigger. One of an app that panics fails with an error, and the app's errors are
// logged with its id: a card does not show the error of a trigger.
func (t trigger[F]) run(pageID int, name string, fn func() error) (err error) {
	if t.app == "" {
		return fn()
	}
	defer func() {
		r := recover()
		if r != nil {
			log.Printf("page %d: %s of extension app %s panicked: %v\n%s", pageID, name, t.app, r, debug.Stack())
			err = fmt.Errorf("page %d: %s of an extension app crashed: %v", pageID, name, r)
		}
	}()
	err = fn()
	if err != nil {
		log.Printf("page %d: %s of extension app %s: %v", pageID, name, t.app, err)
	}
	return err
}

// runAfterGetRecord runs an OnAfterGetRecord trigger on the page; an app's on a page of its
// own, whose changes join the page
func (t trigger[F]) runAfterGetRecord(pageID int, rec any, page *Control) error {
	fn := any(t.fn).(func(rec any, page *Control) error)
	return t.run(pageID, "OnAfterGetRecord", func() error {
		if t.app == "" {
			return fn(rec, page)
		}
		own := &Control{}
		err := fn(rec, own)
		if err != nil {
			return err
		}
		return page.join(pageID, own)
	})
}

// join adds what an app's trigger set: only more read-only and hidden fields than before, and
// values of calculated fields without one
func (c *Control) join(pageID int, own *Control) error {
	for field, state := range own.states {
		before := c.states[field]
		if state.Editable != nil && (before.Editable == nil || *before.Editable) {
			c.SetEditable(field, *state.Editable)
		}
		if state.Visible != nil && (before.Visible == nil || *before.Visible) {
			c.SetVisible(field, *state.Visible)
		}
	}
	if len(own.values) == 0 {
		return nil
	}
	def, err := GetRegistry().GetPage(pageID)
	if err != nil {
		return err
	}
	for field, value := range own.values {
		if !def.Page.hasCalculatedField(field) {
			return fmt.Errorf("page %d: SetValue: %s is not a calculated field of the page (calculated: true)", pageID, field)
		}
		_, filled := c.values[field]
		if filled {
			return fmt.Errorf("page %d: SetValue: %s already has a value from another trigger", pageID, field)
		}
		c.SetValue(field, value)
	}
	return nil
}

// runOpenPage runs an OnOpenPage trigger on the page; an app's on a page of its own with the
// page's parameters, whose changes join the page. after: other triggers ran before it.
func (t trigger[F]) runOpenPage(pageID int, rec any, page *Open, after bool) error {
	fn := any(t.fn).(func(rec any, page *Open) error)
	return t.run(pageID, "OnOpenPage", func() error {
		if t.app == "" {
			return fn(rec, page)
		}
		own := NewOpen(page.params)
		own.origin = page.origin
		err := fn(rec, own)
		if err != nil {
			return err
		}
		return page.join(pageID, own, after)
	})
}

// join adds what an app's trigger set: filters on fields without one, new parameters (and the
// given ones changed when no other trigger has read them), the record to pick first
func (o *Open) join(pageID int, own *Open, after bool) error {
	for _, filter := range own.filters {
		for _, f := range o.filters {
			if f.Field == filter.Field {
				return fmt.Errorf("page %d: SetFilter: %s already has a filter from another trigger", pageID, filter.Field)
			}
		}
	}
	for name, value := range own.params {
		before := o.params[name]
		if after && before != "" && before != value {
			return fmt.Errorf("page %d: SetParam: %s already has a value another trigger uses", pageID, name)
		}
		o.params[name] = value
	}
	o.filters = append(o.filters, own.filters...)
	o.selection = own.selection
	return nil
}

// hasCalculatedField reports whether the page has a calculated field (calculated: true) of this
// name; it runs per row of a list
func (p *PageMetadata) hasCalculatedField(name string) bool {
	has := func(fields []Field) bool {
		for i := range fields {
			if fields[i].Calculated && strings.EqualFold(fields[i].Source, name) {
				return true
			}
		}
		return false
	}
	if has(p.Footer) || (p.Layout.Repeater != nil && has(p.Layout.Repeater.Fields)) {
		return true
	}
	for i := range p.Layout.Sections {
		section := &p.Layout.Sections[i]
		if has(section.Fields) || (section.PeriodGrid != nil && has(section.PeriodGrid.Columns)) {
			return true
		}
	}
	return false
}
