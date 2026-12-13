package codecoverage

import (
	"errors"
	"testing"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/coverdata"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
)

const bl = BaseModule + "/backend/business-logic/"

func block(line, count uint32) coverdata.Block {
	return coverdata.Block{StartLine: line, StartCol: 1, EndLine: line, EndCol: 10, Statements: 1, Count: count}
}

// Each counted file goes to the object of its first strong source, else its page function,
// else its package's only declared object, else "other business logic"; files outside business
// logic and files that did not run are left out
func TestBuildAssignsFilesToObjects(t *testing.T) {
	funcs := []coverdata.Func{
		{Package: bl + "tables", File: bl + "tables/customer.go", Blocks: []coverdata.Block{block(10, 3), block(11, 0)}},
		{Package: bl + "tables", File: bl + "tables/customerhelpers.go", Blocks: []coverdata.Block{block(5, 1)}},
		{Package: bl + "salesposting", File: bl + "salesposting/post.go", Blocks: []coverdata.Block{block(20, 2), block(20, 7)}},
		{Package: bl + "misc", File: bl + "misc/util.go", Blocks: []coverdata.Block{block(3, 1)}},
		{Package: bl + "reports", File: bl + "reports/unused.go", Blocks: []coverdata.Block{block(1, 0)}},
		{Package: BaseModule + "/cmd/api-server", File: BaseModule + "/cmd/api-server/main.go", Blocks: []coverdata.Block{block(1, 9)}},
		{Package: "example.com/loyalty/logic", File: "example.com/loyalty/logic/points.go", Blocks: []coverdata.Block{block(2, 4)}},
	}
	sources := []objects.Source{
		{File: bl + "tables/customer.go", Type: objects.TypeTable, Table: "Customer"},
		{File: bl + "tables/customer.go", Type: objects.TypePage, ID: 21, Weak: true},
		{File: bl + "tables/customerhelpers.go", Type: objects.TypeTable, Table: "Customer", Weak: true},
		{File: bl + "reports/unused.go", Type: objects.TypeReport, ID: 111},
	}
	declared := []objects.Declaration{
		{Type: objects.TypeCodeunit, ID: 80, Name: "Sales-Post", Package: bl + "salesposting"},
		{Type: objects.TypeCodeunit, ID: 1, Package: bl + "misc"},
		{Type: objects.TypeCodeunit, ID: 2, Package: bl + "misc"},
	}
	read := func(file string) []string {
		if file == bl+"tables/customer.go" {
			return make([]string, 9) // lines 1–9: line 10 is past the end, no text
		}
		if file == bl+"salesposting/post.go" {
			lines := make([]string, 20)
			lines[19] = "\terr := post()   "
			return lines
		}
		return nil
	}
	objs := Build(funcs, sources, declared, []string{"example.com/loyalty", BaseModule}, read)

	type key struct {
		typ   string
		id    int
		table string
	}
	got := map[key]Object{}
	for _, o := range objs {
		got[key{o.Type, o.ID, o.Table}] = o
	}
	if len(got) != 3 {
		t.Fatalf("objects %+v", objs)
	}
	customer := got[key{objects.TypeTable, 0, "Customer"}]
	if len(customer.Lines) != 3 || customer.Hits != 3 {
		t.Errorf("Customer: both files, lines 5, 10 and 11: %+v", customer)
	}
	if customer.Lines[0].Path != "backend/business-logic/tables/customer.go" || customer.Lines[0].Module != BaseModule {
		t.Errorf("path in the repository: %+v", customer.Lines[0])
	}
	post := got[key{objects.TypeCodeunit, 80, ""}]
	if len(post.Lines) != 1 || post.Lines[0].Hits != 7 || post.Lines[0].Code != "\terr := post()" {
		t.Errorf("Sales-Post: the package's only object, the highest count, the trimmed text: %+v", post)
	}
	if other, ok := got[key{}]; !ok || len(other.Lines) != 2 {
		t.Errorf("a package with two objects and the app's file are other business logic: %+v", other)
	}
	if _, ok := got[key{objects.TypeReport, 111, ""}]; ok {
		t.Error("a report whose file did not run is listed")
	}
}

func TestCounted(t *testing.T) {
	for file, want := range map[string]bool{
		bl + "tables/customer.go":                      true,
		BaseModule + "/backend/foundation/tables/x.go": false,
		BaseModule + "/cmd/api-server/main.go":         false,
		"example.com/loyalty/logic/points.go":          true,
		"/src/backend/business-logic/tables/a.go":      true,
		"/src/backend/api/handlers/a.go":               false,
	} {
		if Counted(file) != want {
			t.Errorf("Counted(%q) = %v", file, !want)
		}
	}
}

// fakeCoverageBuild makes the package believe the program is a coverage build
func fakeCoverageBuild(t *testing.T) {
	t.Helper()
	availableOnce.Do(func() {})
	oldAvailable, oldClear, oldRead := available, clearCounters, readFuncs
	available = true
	clearCounters = func() error { return nil }
	t.Cleanup(func() {
		available, clearCounters, readFuncs = oldAvailable, oldClear, oldRead
		Cancel()
	})
}

// One recording at a time; while it runs the others are refused (and counted), the recorder not
func TestRecordingHoldsOtherUsers(t *testing.T) {
	fakeCoverageBuild(t)
	if _, blocked := Blocks("ANNA"); blocked {
		t.Fatal("blocked without a recording")
	}
	if err := Start("ADMIN"); err != nil {
		t.Fatal(err)
	}
	if !Recording() {
		t.Fatal("not recording")
	}
	if _, blocked := Blocks("admin"); blocked {
		t.Error("the recorder is held")
	}
	recorder, blocked := Blocks("ANNA")
	if !blocked || recorder != "ADMIN" || Current().Refused != 1 {
		t.Errorf("another user: %q %v %+v", recorder, blocked, Current())
	}
	var busy *BusyError
	if err := Start("ANNA"); !errors.As(err, &busy) || busy.User != "ADMIN" {
		t.Errorf("a second recording: %v", err)
	}
	if err := Start("ADMIN"); err != nil {
		t.Errorf("the recorder starts afresh: %v", err)
	}

	// Stop ends the recording also when the counters cannot be read
	readFuncs = func() ([]coverdata.Func, error) { return nil, errors.New("no meta") }
	if _, err := Stop(); err == nil {
		t.Error("Stop without meta data")
	}
	if Recording() {
		t.Error("still recording after Stop")
	}
	if _, err := Stop(); !errors.Is(err, ErrNotRecording) {
		t.Errorf("Stop without a recording: %v", err)
	}
}

func TestStartNeedsACoverageBuild(t *testing.T) {
	if Available() {
		t.Skip("the test binary is a coverage build")
	}
	if err := Start("ADMIN"); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("Start on a normal build: %v", err)
	}
}
