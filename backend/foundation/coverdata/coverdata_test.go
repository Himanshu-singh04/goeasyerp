package coverdata

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A small program built with -cover: it writes its own meta-data and counters
// (runtime/coverage), then the test reads them. Its source is known, so the lines and counts
// are checked against it — the line numbers an editor shows for the file.
const sampleProgram = `package main

import (
	"bytes"
	"os"
	"runtime/coverage"
)

func classify(n int) string {
	if n%2 == 0 {
		return "even"
	}
	// odd numbers
	return "odd"
}

func never() int {
	return 42
}

func main() {
	for i := 0; i < 5; i++ {
		_ = classify(i)
	}
	var meta, counters bytes.Buffer
	if err := coverage.WriteMeta(&meta); err != nil {
		panic(err)
	}
	if err := coverage.WriteCounters(&counters); err != nil {
		panic(err)
	}
	_ = os.WriteFile(os.Args[1]+"/meta", meta.Bytes(), 0o600)
	_ = os.WriteFile(os.Args[1]+"/counters", counters.Bytes(), 0o600)
}
`

func buildAndRun(t *testing.T, flags ...string) (meta, counters []byte, source string) {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("needs the go toolchain")
	}
	dir := t.TempDir()
	source = filepath.Join(dir, "main.go")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/sample\n\ngo 1.26\n"), 0o600))
	must(os.WriteFile(source, []byte(sampleProgram), 0o600))
	args := append([]string{"build", "-o", filepath.Join(dir, "sample")}, flags...)
	args = append(args, ".")
	cmd := exec.Command(goTool, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := exec.Command(filepath.Join(dir, "sample"), dir)
	run.Env = append(os.Environ(), "GOCOVERDIR=")
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	meta, err = os.ReadFile(filepath.Join(dir, "meta"))
	must(err)
	counters, err = os.ReadFile(filepath.Join(dir, "counters"))
	must(err)
	return meta, counters, source
}

// the 1-based line number of the first line containing text, as `grep -n` gives it
func lineOf(t *testing.T, file, text string) uint32 {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for n := uint32(1); s.Scan(); n++ {
		if strings.Contains(s.Text(), text) {
			return n
		}
	}
	t.Fatalf("%q not in %s", text, file)
	return 0
}

func TestDecodeACoverageBuild(t *testing.T) {
	// atomic only: a running program can clear and write its counters in atomic mode alone
	meta, counters, source := buildAndRun(t, "-cover", "-covermode=atomic", "-trimpath")
	funcs, err := Decode(meta, counters)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Func{}
	for _, f := range funcs {
		byName[f.Name] = f
	}
	classify, ok := byName["classify"]
	if !ok {
		t.Fatalf("classify not found in %d functions", len(funcs))
	}
	if classify.Package != "example.com/sample" || classify.File != "example.com/sample/main.go" {
		t.Errorf("package %q, file %q", classify.Package, classify.File)
	}
	lines := Lines(funcs)[classify.File]
	want := func(text string, count uint32) {
		t.Helper()
		n := lineOf(t, source, text)
		got, isCode := lines[n]
		if !isCode {
			t.Errorf("line %d (%s) not recorded", n, text)
			return
		}
		if got != count {
			t.Errorf("line %d (%s): %d hits, want %d", n, text, got, count)
		}
	}
	want("if n%2 == 0 {", 5) // 0..4: every call
	want(`return "even"`, 3) // 0, 2, 4
	want(`return "odd"`, 2)  // 1, 3
	want("return 42", 0)     // never called
	want("_ = classify(i)", 5)
	if _, isCode := lines[lineOf(t, source, "import (")]; isCode {
		t.Error("the import block is not code")
	}
}

func TestDecodeWithoutCountersGivesZeros(t *testing.T) {
	meta, _, _ := buildAndRun(t, "-cover", "-covermode=atomic")
	funcs, err := Decode(meta, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range funcs {
		for _, b := range f.Blocks {
			if b.Count != 0 {
				t.Fatalf("%s: count %d without counters", f.Name, b.Count)
			}
		}
	}
}

// Damaged data gives an error, never a panic: every cut of a real file and some flipped bytes
func TestDamagedDataIsRefused(t *testing.T) {
	meta, counters, _ := buildAndRun(t, "-cover", "-covermode=atomic")
	for n := 0; n < len(meta); n += 7 {
		_, err := Decode(meta[:n], nil)
		if err == nil {
			t.Fatalf("meta cut at %d accepted", n)
		}
		if !errors.Is(err, ErrFormat) {
			t.Fatalf("meta cut at %d: %v", n, err)
		}
	}
	for n := 0; n < len(counters); n += 3 {
		_, _ = Decode(meta, counters[:n]) // must not panic; a cut may still read as fewer counters
	}
	for i := 0; i < len(meta); i += 5 {
		damaged := append([]byte(nil), meta...)
		damaged[i] ^= 0xff
		_, _ = Decode(damaged, counters)
	}
	if _, err := Decode([]byte("not coverage data at all"), nil); !errors.Is(err, ErrFormat) {
		t.Fatalf("garbage: %v", err)
	}
}

func TestLinesTakeTheHighestBlockCount(t *testing.T) {
	funcs := []Func{{File: "a.go", Blocks: []Block{
		{StartLine: 3, EndLine: 5, Count: 2},
		{StartLine: 5, EndLine: 6, Count: 7},
		{StartLine: 8, EndLine: 8, Count: 0},
	}}}
	lines := Lines(funcs)["a.go"]
	want := map[uint32]uint32{3: 2, 4: 2, 5: 7, 6: 7, 8: 0}
	if len(lines) != len(want) {
		t.Fatalf("lines %v", lines)
	}
	for l, c := range want {
		if lines[l] != c {
			t.Errorf("line %d: %d, want %d", l, lines[l], c)
		}
	}
}
