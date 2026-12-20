package types

import (
	"strings"
	"testing"
)

// A closing date has one C, and a long text is refused at once
func TestDateTextIsLimited(t *testing.T) {
	for _, in := range []string{"CC2026-12-31", "C", "CC", strings.Repeat("C", 100000) + "2026-12-31", "2026-12-31" + strings.Repeat(" ", 100)} {
		if d, err := NewDateFromString(in); err == nil {
			t.Errorf("%.20q is read as %s", in, d)
		}
	}
	if d, err := NewDateFromString("c2026-12-31"); err != nil || !d.IsClosing() {
		t.Errorf("c2026-12-31: %s %v", d, err)
	}
}

// A decimal whose digits would fill the memory when it is written is refused
func TestDecimalTextIsLimited(t *testing.T) {
	for _, in := range []string{"1e-2000000000", "1e2000000000", "1e-1001", strings.Repeat("9", 1001)} {
		if _, err := NewDecimalFromString(in); err == nil {
			t.Errorf("%.20q is read", in)
		}
		var d Decimal
		if d.UnmarshalText([]byte(in)) == nil {
			t.Errorf("%.20q is read by UnmarshalText", in)
		}
	}
	for in, want := range map[string]string{"1e3": "1000", "-12.50": "-12.5", "0.00000000000000000001": "0.00000000000000000001", strings.Repeat("9", 300): strings.Repeat("9", 300)} {
		if d, err := NewDecimalFromString(in); err != nil || d.String() != want {
			t.Errorf("%.20q: %.20s %v", in, d, err)
		}
	}
}
