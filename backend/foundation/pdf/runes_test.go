package pdf

import (
	"strings"
	"testing"
)

// Characters above U+FFFF (emoji) are printed as a replacement character: the fonts' width
// tables have 65,536 entries, and such a character must never stop a printout
func TestCharactersAboveTheBasicPlane(t *testing.T) {
	d, err := New("A4", false, Margins{Top: 10, Bottom: 10, Left: 12, Right: 12})
	if err != nil {
		t.Fatal(err)
	}
	d.AddPage()
	d.SetTitle("Order 😀")
	text := "Thanks for the order 😀 — see you 𝄞 soon " + strings.Repeat("😀", 40)
	style := Style{}
	if w := d.StringWidth("😀", style); w <= 0 {
		t.Errorf("width %v", w)
	}
	lines := d.SplitText(text, 60, style)
	if len(lines) < 2 {
		t.Fatalf("lines %q", lines)
	}
	for _, line := range lines {
		if strings.ContainsRune(line, '😀') {
			t.Errorf("line kept the emoji: %q", line)
		}
	}
	d.Text(12, 20, 40, text, style)
	if _, err := d.Bytes(); err != nil {
		t.Fatal(err)
	}
}
