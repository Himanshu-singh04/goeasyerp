// Package fortests lets GoEasyERP's own tests write records without a user: a package's tests
// import it blank. A test of the checks themselves switches it off with Strict. Never import it
// outside _test.go files (it stops a program that is not a test).
package fortests

import (
	"testing"

	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

func init() {
	if !testing.Testing() {
		panic("internal/trusted/fortests is for tests only")
	}
	trusted.SetTests(true)
}

// Strict: until the test ends, code without a user is refused as in production
func Strict(t testing.TB) {
	t.Helper()
	before := trusted.SetTests(false)
	t.Cleanup(func() { trusted.SetTests(before) })
}
