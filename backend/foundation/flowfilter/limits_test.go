package flowfilter

import (
	"strings"
	"testing"
)

func alternatives(n int) string { return strings.TrimSuffix(strings.Repeat("1|", n), "|") }

// A filter has a limited number of values, its length is limited, and so are the arguments when
// the column is an expression with arguments of its own
func TestFilterIsLimited(t *testing.T) {
	if err := Validate(KindCode, alternatives(1000)); err != nil {
		t.Errorf("1000 values: %v", err)
	}
	if Validate(KindCode, alternatives(1001)) == nil {
		t.Error("1001 values are accepted")
	}
	if Validate(KindCode, strings.Repeat("A", 50001)) == nil {
		t.Error("50001 characters are accepted")
	}
	columnArgs := make([]interface{}, 600)
	if _, _, err := ClauseFor("x", columnArgs, KindInt, alternatives(600)); err == nil {
		t.Error("600 x 600 arguments are accepted")
	}
	if _, args, err := ClauseFor("x", columnArgs, KindInt, "1|2"); err != nil || len(args) != 1202 {
		t.Errorf("two values: %d arguments, %v", len(args), err)
	}
}
