package i18n

import (
	"strings"
	"testing"
)

// Placeholders are replaced in one pass: a value that holds "%2" stays as it is, so the result
// is never larger than the template and the values
func TestSubstituteParams(t *testing.T) {
	for _, c := range []struct {
		template string
		params   []string
		want     string
	}{
		{"Sent to %1; refused: %2", []string{"a@example.com", "b@example.com"}, "Sent to a@example.com; refused: b@example.com"},
		{"Sent to %1; refused: %2", []string{"%2 %2 %1", "x"}, "Sent to %2 %2 %1; refused: x"},
		{"%2 before %1", []string{"one", "two"}, "two before one"},
		{"%1% discount, %3 left", []string{"5"}, "5% discount, %3 left"},
		{"no placeholders", []string{"x"}, "no placeholders"},
		{"100%", nil, "100%"},
	} {
		if got := SubstituteParams(c.template, c.params...); got != c.want {
			t.Errorf("SubstituteParams(%q, %q) = %q, want %q", c.template, c.params, got, c.want)
		}
	}
	value := strings.Repeat("%2", 25000)
	got := SubstituteParams("%1 / %2", value, strings.Repeat("x", 50000))
	if len(got) != len(value)+3+50000 {
		t.Errorf("result of %d bytes", len(got))
	}
}
