package apptest

import (
	"fmt"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
)

// Printout is a printed report's paper: the PDF, its pages and the texts printed (Texts, each
// with its page and whether it is bold)
type Printout struct {
	reports.Result
}

// PrintReport prints a report as the PDF output of its request page does, with the options and
// filters of opts (its Context: the record of the page it runs from). The report's layout is
// checked against its data items and fields first.
func (c *Company) PrintReport(id int, opts reports.RunOptions) (*Printout, error) {
	layouts, err := reports.Layouts()
	if err != nil {
		return nil, err
	}
	layout, ok := layouts[id]
	if !ok {
		return nil, fmt.Errorf("report %d has no layout: an app's is custom/reports/%d-<name>.yaml", id, id)
	}
	err = reports.CheckLayout(layout)
	if err != nil {
		return nil, err
	}
	if !reports.Enabled(id) {
		return nil, apperrors.AppDisabled()
	}
	if opts.Output == "" {
		opts.Output = reports.OutputPDF
	}
	result, err := reports.Execute(id, c.GetDB(), c.GetCompany(), c.GetDBType(), opts)
	if err != nil {
		return nil, err
	}
	return &Printout{result}, nil
}

// Printed reports whether a text is on the paper, as one element prints it
func (p *Printout) Printed(text string) bool {
	for _, t := range p.Texts {
		if t.Text == text || t.Full == text {
			return true
		}
	}
	return false
}

// Cut lists the texts that did not fit: cut off at the element's width, or a wrapped text's word
// broken in two. A long name may be cut; an amount, a number or a heading should not be.
func (p *Printout) Cut() []string {
	var cut []string
	seen := map[string]bool{}
	for _, t := range append(append(p.Texts[:0:0], p.Texts...), p.Broken...) {
		if t.Full == "" || seen[t.Tag+t.Full] {
			continue
		}
		seen[t.Tag+t.Full] = true
		cut = append(cut, fmt.Sprintf("%s: %q printed as %q (%.1f mm wide)", t.Tag, strings.TrimSpace(t.Full), t.Text, t.Width))
	}
	return cut
}
