// Package codecoverage records which business logic lines run (Code Coverage): on a server built
// with `go build -cover -covermode=atomic` (the development build, never production), Start
// clears Go's coverage counters and Stop reads them (runtime/coverage, decoded by coverdata) into
// the objects that ran and their lines with hits and source text.
//
// Only one recording at a time, of one user: while it runs, other users' requests are refused
// and the Job Queue pauses (the counters count every goroutine of the program).
package codecoverage

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime/coverage"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/coverdata"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
)

// BaseModule is the base application's Go module; of it only the business logic counts.
const BaseModule = "github.com/hansjlachmann/goeasyerp"

// countedBase is the part of the base module whose lines are recorded
const countedBase = BaseModule + "/backend/business-logic/"

// SourceDir is the directory next to the program that holds the counted source files, by their
// name in the coverage data (the app builder copies them there for a coverage build).
const SourceDir = "coverage-source"

var (
	// ErrNotAvailable: the program is not a coverage build
	ErrNotAvailable = errors.New("codecoverage: the server is not a coverage build")
	// ErrNotRecording: Stop without a recording
	ErrNotRecording = errors.New("codecoverage: no recording")
)

// BusyError: another user is recording.
type BusyError struct{ User string }

func (e *BusyError) Error() string { return "codecoverage: " + e.User + " is recording" }

// State is the recording in progress.
type State struct {
	Recording bool
	User      string
	StartedAt time.Time
	Refused   int // other users' requests refused while it runs
}

var (
	mu    sync.Mutex
	state State
	// recording is state.Recording without the lock: every request reads it (Blocks)
	recording atomic.Bool

	availableOnce sync.Once
	available     bool

	// for tests
	clearCounters = coverage.ClearCounters
	writeMeta     = coverage.WriteMeta
	writeCounters = coverage.WriteCounters
)

// Available reports whether the program is a coverage build that can record (atomic mode).
func Available() bool {
	availableOnce.Do(func() {
		available = writeMeta(io.Discard) == nil
	})
	return available
}

// Current returns the recording in progress (Recording false when none).
func Current() State {
	mu.Lock()
	defer mu.Unlock()
	return state
}

// Blocks reports whether a request of user must be refused: a recording of another user runs.
// It counts the refusal. Free when nothing is recorded (one atomic read).
func Blocks(user string) (recorder string, blocked bool) {
	if !recording.Load() {
		return "", false
	}
	mu.Lock()
	defer mu.Unlock()
	if !state.Recording || strings.EqualFold(state.User, user) {
		return "", false
	}
	state.Refused++
	return state.User, true
}

// Recording reports whether a recording runs (the Job Queue pauses).
func Recording() bool {
	return recording.Load()
}

// Start begins a recording of user: the counters are cleared. Refused when another user records;
// the same user starting again starts afresh.
func Start(user string) error {
	if !Available() {
		return ErrNotAvailable
	}
	mu.Lock()
	defer mu.Unlock()
	if state.Recording && !strings.EqualFold(state.User, user) {
		return &BusyError{User: state.User}
	}
	err := clearCounters()
	if err != nil {
		return err
	}
	// a copy: the caller's string may live in a request buffer that is reused
	state = State{Recording: true, User: strings.Clone(user), StartedAt: time.Now()}
	recording.Store(true)
	return nil
}

// Cancel ends a recording without reading it (the recorder's session is gone, or a SUPER ends a
// recording left running).
func Cancel() {
	mu.Lock()
	defer mu.Unlock()
	state = State{}
	recording.Store(false)
}

// Line is a recorded source line.
type Line struct {
	Module string // the Go module the file belongs to
	Path   string // the file's path in its repository (backend/business-logic/tables/customer.go)
	Line   uint32 // 1-based, as an editor counts
	Hits   uint32
	Code   string // the source line's text ("" when the source is not available)
}

// Object is an object that ran, with its lines (all code lines of its files' functions, also
// those that did not run).
type Object struct {
	Type  string // objects.TypeTable … or "" (other business logic)
	ID    int
	Table string // a table given by name (ID resolved by the caller)
	Hits  uint32 // the highest hit count of its lines
	Lines []Line
}

// Result is a finished recording.
type Result struct {
	State
	StoppedAt time.Time
	Objects   []Object
}

// Stop ends the recording and reads the counters. Only objects with at least one line hit are
// returned.
func Stop() (*Result, error) {
	mu.Lock()
	if !state.Recording {
		mu.Unlock()
		return nil, ErrNotRecording
	}
	funcs, err := readFuncs()
	st := state
	state = State{}
	recording.Store(false)
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	objs := Build(funcs, objects.Sources(), objects.Declared(), modulePaths(), newSourceReader())
	return &Result{State: st, StoppedAt: time.Now(), Objects: objs}, nil
}

// readFuncs reads the running program's coverage data (replaced by ForTests)
var readFuncs = func() ([]coverdata.Func, error) {
	var meta, counters bytes.Buffer
	err := writeMeta(&meta)
	if err == nil {
		err = writeCounters(&counters)
	}
	if err != nil {
		return nil, err
	}
	return coverdata.Decode(meta.Bytes(), counters.Bytes())
}

// ForTests makes the package act as a coverage build whose counters give funcs, for the tests
// of other packages (the API, the middleware); the returned function undoes it and ends a
// recording. Never call it outside tests.
func ForTests(funcs []coverdata.Func) (restore func()) {
	availableOnce.Do(func() {})
	mu.Lock()
	oldAvailable, oldClear, oldRead := available, clearCounters, readFuncs
	available = true
	clearCounters = func() error { return nil }
	readFuncs = func() ([]coverdata.Func, error) { return funcs, nil }
	mu.Unlock()
	return func() {
		Cancel()
		mu.Lock()
		available, clearCounters, readFuncs = oldAvailable, oldClear, oldRead
		mu.Unlock()
	}
}

// Counted reports whether a file of the coverage data is business logic: the base module's
// backend/business-logic, or an extension app's module (any other module instrumented).
func Counted(file string) bool {
	file = filepath.ToSlash(file)
	if strings.HasPrefix(file, BaseModule+"/") {
		return strings.HasPrefix(file, countedBase)
	}
	if filepath.IsAbs(file) || strings.HasPrefix(file, "/") {
		// a build without -trimpath: absolute paths; the business logic directory decides
		return strings.Contains(file, "/backend/business-logic/") || !strings.Contains(file, "/backend/")
	}
	return true
}

// modulePaths: the modules of the program (base and apps), longest first
func modulePaths() []string {
	paths := []string{BaseModule}
	info, ok := debug.ReadBuildInfo()
	if ok {
		if info.Main.Path != "" {
			paths = append(paths, info.Main.Path)
		}
		for _, d := range info.Deps {
			paths = append(paths, d.Path)
		}
	}
	sort.Slice(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) })
	return paths
}

// splitModule: a coverage file name → its module and its path in the module's repository
func splitModule(file string, modules []string) (module, rel string) {
	file = filepath.ToSlash(file)
	for _, m := range modules {
		if strings.HasPrefix(file, m+"/") {
			return m, strings.TrimPrefix(file, m+"/")
		}
	}
	if i := strings.Index(file, "/backend/"); i >= 0 && strings.HasPrefix(file, "/") {
		return BaseModule, file[i+1:]
	}
	return "", file
}

// SourceReader gives a file's lines (1-based: lines[0] is line 1); nil when not available.
type SourceReader func(file string) []string

// newSourceReader reads the counted files from the coverage build's copy next to the program,
// else (a local build) an absolute path as it is, or a base file from the project root
func newSourceReader() SourceReader {
	var dirs []string
	exe, err := os.Executable()
	if err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), SourceDir))
	}
	root := projectRoot()
	cache := map[string][]string{}
	return func(file string) []string {
		if lines, ok := cache[file]; ok {
			return lines
		}
		var candidates []string
		for _, d := range dirs {
			candidates = append(candidates, filepath.Join(d, filepath.FromSlash(file)))
		}
		if filepath.IsAbs(file) {
			candidates = append(candidates, file)
		} else if root != "" && strings.HasPrefix(file, BaseModule+"/") {
			candidates = append(candidates, filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(file, BaseModule+"/"))))
		}
		var lines []string
		for _, c := range candidates {
			data, err := os.ReadFile(c)
			if err == nil {
				lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
				break
			}
		}
		cache[file] = lines
		return lines
	}
}

// projectRoot: the directory holding the base module's go.mod, from the working directory up
func projectRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && bytes.Contains(data, []byte("module "+BaseModule+"\n")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

type objectKey struct {
	typ   string
	id    int
	table string
}

// Build turns decoded functions into the objects that ran: each counted file belongs to the
// object of the first strong source noted in it (table logic, routine, report, page trigger),
// else of the first page function noted in it, else its package's object when the package
// declares exactly one, else to "other business logic". Lines: every line of the file's
// blocks, the highest count where blocks share a line.
func Build(funcs []coverdata.Func, sources []objects.Source, declared []objects.Declaration, modules []string, read SourceReader) []Object {
	strong := map[string]objects.Source{}
	weak := map[string]objects.Source{}
	for _, s := range sources {
		file := filepath.ToSlash(s.File)
		target := strong
		if s.Weak {
			target = weak
		}
		if _, ok := target[file]; !ok {
			target[file] = s
		}
	}
	byPackage := map[string][]objects.Declaration{}
	for _, d := range declared {
		byPackage[d.Package] = append(byPackage[d.Package], d)
	}

	type fileInfo struct {
		pkg   string
		funcs []coverdata.Func
	}
	files := map[string]*fileInfo{}
	for _, f := range funcs {
		if !Counted(f.File) {
			continue
		}
		fi := files[f.File]
		if fi == nil {
			fi = &fileInfo{pkg: f.Package}
			files[f.File] = fi
		}
		fi.funcs = append(fi.funcs, f)
	}

	objectOf := func(file, pkg string) objectKey {
		slash := filepath.ToSlash(file)
		if s, ok := strong[slash]; ok {
			return objectKey{s.Type, s.ID, s.Table}
		}
		if s, ok := weak[slash]; ok {
			return objectKey{s.Type, s.ID, s.Table}
		}
		if ds := byPackage[pkg]; len(ds) == 1 {
			return objectKey{ds[0].Type, ds[0].ID, ""}
		}
		return objectKey{}
	}

	result := map[objectKey]*Object{}
	var order []objectKey
	names := make([]string, 0, len(files))
	for file := range files {
		names = append(names, file)
	}
	sort.Strings(names)
	for _, file := range names {
		fi := files[file]
		lines := coverdata.Lines(fi.funcs)[file]
		var hit bool
		for _, c := range lines {
			if c > 0 {
				hit = true
				break
			}
		}
		if !hit {
			continue // a file that did not run: its object is listed only by its other files
		}
		key := objectOf(file, fi.pkg)
		obj := result[key]
		if obj == nil {
			obj = &Object{Type: key.typ, ID: key.id, Table: key.table}
			result[key] = obj
			order = append(order, key)
		}
		module, rel := splitModule(file, modules)
		source := read(file)
		nums := make([]uint32, 0, len(lines))
		for n := range lines {
			nums = append(nums, n)
		}
		sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
		for _, n := range nums {
			l := Line{Module: module, Path: rel, Line: n, Hits: lines[n]}
			if int(n) >= 1 && int(n) <= len(source) {
				l.Code = strings.TrimRight(source[n-1], " \t")
			}
			if l.Hits > obj.Hits {
				obj.Hits = l.Hits
			}
			obj.Lines = append(obj.Lines, l)
		}
	}
	out := make([]Object, 0, len(order))
	for _, k := range order {
		out = append(out, *result[k])
	}
	return out
}

// RepoPath is the path of a coverage file in its repository (for messages and tests).
func RepoPath(file string) string {
	_, rel := splitModule(file, modulePaths())
	return path.Clean(rel)
}
