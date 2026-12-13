package apps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/codeunits"
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/reports"
	_ "github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
	fobjects "github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
)

// Code Coverage puts each business logic file under the object registered in it: every
// registration (table logic, routine, report, page trigger and function) must note the file of
// the business logic that called it — never the framework's own file
func TestRegistrationsNoteTheirBusinessLogicFile(t *testing.T) {
	sources := fobjects.Sources()
	if len(sources) == 0 {
		t.Fatal("no sources noted")
	}
	kinds := map[string]bool{}
	var customer, apiTokens bool
	for _, s := range sources {
		file := filepath.ToSlash(s.File)
		if !strings.Contains(file, "/backend/business-logic/") || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			t.Errorf("%s %d %s noted %s, not a business logic file", s.Type, s.ID, s.Table, file)
			continue
		}
		if !s.Weak {
			kinds[s.Type] = true
		}
		if s.Type == fobjects.TypeTable && s.Table == "Customer" && strings.HasSuffix(file, "/business-logic/tables/customer.go") && !s.Weak {
			customer = true
		}
		if s.Type == fobjects.TypeCodeunit && s.ID == codeunits.APITokensID && strings.HasSuffix(file, "/business-logic/codeunits/api_tokens.go") {
			apiTokens = true
		}
	}
	for _, kind := range []string{fobjects.TypeTable, fobjects.TypeCodeunit, fobjects.TypeReport, fobjects.TypePage} {
		if !kinds[kind] {
			t.Errorf("no %s noted", kind)
		}
	}
	if !customer {
		t.Error("the Customer logic (tables/customer.go) is not noted as Table Customer")
	}
	if !apiTokens {
		t.Error("routine 910 API Tokens is not noted in codeunits/api_tokens.go")
	}
}

// Code Coverage shows the lines as an editor counts them: a //line directive in business logic
// would move the coverage data's line numbers away from the file's
func TestBusinessLogicHasNoLineDirectives(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//line ") || strings.HasPrefix(trimmed, "/*line ") {
				t.Errorf("%s:%d: a //line directive", path, i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
