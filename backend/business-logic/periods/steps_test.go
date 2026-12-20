package periods

import "testing"

// A step sent by a browser is limited, whatever its size
func TestNextDateIsLimited(t *testing.T) {
	period, _ := FindDate(nil, "=", d(2026, 10, 28), Day)
	for _, step := range []int{1 << 62, -1 << 62} {
		next, steps := NextDate(nil, step, period, Day)
		if steps != 1000 && steps != -1000 {
			t.Errorf("step %d: moved %d periods", step, steps)
		}
		if !next.Start.Equal(period.Start.AddDays(steps)) {
			t.Errorf("step %d: %s after %d days", step, next.Start, steps)
		}
	}
}
