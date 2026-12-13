// Package coverdata reads the coverage data of a program built with `go build -cover`: the
// meta-data (which functions and code blocks the program has, with their source positions) and
// the counters (how often each block ran), as runtime/coverage writes them (WriteMeta,
// WriteCounters). Code Coverage uses it to show which business logic lines ran while it
// recorded, without the Go toolchain on the server.
//
// The file format is Go's own (described in the Go source, internal/coverage/defs.go); this is
// our own reader of it. The format is internal to Go and versioned: an unknown version is
// refused, and TestDecodeACoverageBuild builds and reads a real program with the toolchain in
// use, so a change of the format with a new Go version shows at once.
package coverdata

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Block is one code block of a function (a basic block: straight-line code), with its source
// position — lines and columns as an editor counts them, from 1 — and how often it ran.
type Block struct {
	StartLine, StartCol uint32
	EndLine, EndCol     uint32
	Statements          uint32
	Count               uint32
}

// Func is one function of an instrumented package with its blocks.
type Func struct {
	Package string // import path
	Name    string // e.g. "(*SalesPost).Run" or "Run.func1"
	File    string // as the compiler saw it: with -trimpath the module path + the path in the module
	Literal bool   // a function literal
	Blocks  []Block
}

var (
	metaMagic    = [4]byte{0x00, 0x63, 0x76, 0x6d}
	counterMagic = [4]byte{0x00, 0x63, 0x77, 0x6d}
)

const (
	metaVersion    = 1
	counterVersion = 1

	metaFileHeaderSize    = 4 + 4 + 8 + 8 + 16 + 4 + 4 + 1 + 1 + 6
	metaPackageHeaderSize = 4 + 4 + 4 + 4 + 16 + 1 + 3 + 4 + 4
	counterHeaderSize     = 4 + 4 + 16 + 1 + 1 + 6
	segmentHeaderSize     = 8 + 4 + 4
	counterFooterSize     = 4 + 4 + 4 + 4

	flavorRaw     = 1
	flavorULEB128 = 2
)

// ErrFormat is returned for data that is not coverage data this reader knows.
var ErrFormat = errors.New("coverdata: not coverage data of a known format")

func formatError(what string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrFormat, fmt.Sprintf(what, args...))
}

// reader reads little-endian values and ULEB128 numbers from a byte slice; reading past the end
// sets err and returns zeros, so a damaged file gives an error, never a panic.
type reader struct {
	b   []byte
	off int
	err error
}

func (r *reader) fail(what string) {
	if r.err == nil {
		r.err = formatError("%s at offset %d", what, r.off)
	}
}

func (r *reader) seek(off int) {
	if off < 0 || off > len(r.b) {
		r.fail("offset out of range")
		return
	}
	r.off = off
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil || n < 0 || r.off+n > len(r.b) {
		r.fail("unexpected end")
		return nil
	}
	v := r.b[r.off : r.off+n]
	r.off += n
	return v
}

func (r *reader) u8() uint8 {
	v := r.bytes(1)
	if v == nil {
		return 0
	}
	return v[0]
}

func (r *reader) u32() uint32 {
	v := r.bytes(4)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v)
}

func (r *reader) u64() uint64 {
	v := r.bytes(8)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint64(v)
}

func (r *reader) uleb() uint64 {
	var value uint64
	var shift uint
	for {
		if r.err != nil {
			return 0
		}
		if r.off >= len(r.b) || shift > 63 {
			r.fail("bad number")
			return 0
		}
		c := r.b[r.off]
		r.off++
		value |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			return value
		}
		shift += 7
	}
}

func (r *reader) uleb32() uint32 {
	v := r.uleb()
	if v > math.MaxUint32 {
		r.fail("number too large")
		return 0
	}
	return uint32(v)
}

// strings reads a string table: a count, then each string as its length and bytes
func (r *reader) strings() []string {
	n := r.uleb()
	if n > uint64(len(r.b)) {
		r.fail("string table too large")
		return nil
	}
	out := make([]string, 0, n)
	for i := uint64(0); i < n && r.err == nil; i++ {
		l := r.uleb()
		if l > uint64(len(r.b)) {
			r.fail("string too long")
			return nil
		}
		out = append(out, string(r.bytes(int(l))))
	}
	return out
}

func lookup(table []string, i uint32) (string, error) {
	if int(i) >= len(table) {
		return "", formatError("string %d not in the table", i)
	}
	return table[i], nil
}

// pkgFuncs is the meta-data of one package: its import path and functions
type pkgFuncs struct {
	path  string
	funcs []Func
}

// decodeMeta reads a meta-data file (runtime/coverage.WriteMeta)
func decodeMeta(meta []byte) ([]pkgFuncs, error) {
	r := &reader{b: meta}
	magic := r.bytes(4)
	if r.err != nil || [4]byte(magic) != metaMagic {
		return nil, formatError("meta-data magic")
	}
	version := r.u32()
	if version != metaVersion {
		return nil, formatError("meta-data version %d", version)
	}
	total := r.u64()
	entries := r.u64()
	r.bytes(16) // hash of the payload
	r.u32()     // string table offset
	r.u32()     // string table length
	r.u8()      // counter mode
	r.u8()      // counter granularity
	r.bytes(6)  // padding
	if r.err != nil || total > uint64(len(meta)) || entries > uint64(len(meta)) {
		return nil, formatError("meta-data header")
	}
	offsets := make([]uint64, entries)
	for i := range offsets {
		offsets[i] = r.u64()
	}
	lengths := make([]uint64, entries)
	for i := range lengths {
		lengths[i] = r.u64()
	}
	if r.err != nil {
		return nil, r.err
	}
	pkgs := make([]pkgFuncs, 0, entries)
	for i := range offsets {
		if offsets[i] > uint64(len(meta)) || lengths[i] > uint64(len(meta))-offsets[i] {
			return nil, formatError("package %d out of range", i)
		}
		p, err := decodePackage(meta[offsets[i] : offsets[i]+lengths[i]])
		if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// decodePackage reads one package's meta-data blob: a header, the offsets of its functions, its
// own string table (files and function names), then the functions with their blocks
func decodePackage(b []byte) (pkgFuncs, error) {
	r := &reader{b: b}
	length := r.u32()
	r.u32() // package name
	pkgPath := r.u32()
	r.u32()     // module path
	r.bytes(16) // hash
	r.bytes(4)  // unused, padding
	r.u32()     // number of files
	numFuncs := r.u32()
	if r.err != nil || int(length) > len(b) || uint64(numFuncs)*4 > uint64(len(b)) {
		return pkgFuncs{}, formatError("package header")
	}
	funcOffsets := make([]uint32, numFuncs)
	for i := range funcOffsets {
		funcOffsets[i] = r.u32()
	}
	r.seek(metaPackageHeaderSize + 4*int(numFuncs))
	table := r.strings()
	if r.err != nil {
		return pkgFuncs{}, r.err
	}
	path, err := lookup(table, pkgPath)
	if err != nil {
		return pkgFuncs{}, err
	}
	p := pkgFuncs{path: path, funcs: make([]Func, 0, numFuncs)}
	for _, off := range funcOffsets {
		r.seek(int(off))
		numBlocks := r.uleb()
		nameIdx := r.uleb32()
		fileIdx := r.uleb32()
		if r.err != nil || numBlocks > uint64(len(b)) {
			return pkgFuncs{}, formatError("function in %s", path)
		}
		f := Func{Package: path, Blocks: make([]Block, 0, numBlocks)}
		f.Name, err = lookup(table, nameIdx)
		if err != nil {
			return pkgFuncs{}, err
		}
		f.File, err = lookup(table, fileIdx)
		if err != nil {
			return pkgFuncs{}, err
		}
		for k := uint64(0); k < numBlocks; k++ {
			f.Blocks = append(f.Blocks, Block{
				StartLine: r.uleb32(), StartCol: r.uleb32(),
				EndLine: r.uleb32(), EndCol: r.uleb32(),
				Statements: r.uleb32(),
			})
		}
		f.Literal = r.uleb() != 0
		if r.err != nil {
			return pkgFuncs{}, r.err
		}
		p.funcs = append(p.funcs, f)
	}
	return p, nil
}

// decodeCounters reads a counter file (runtime/coverage.WriteCounters) into the functions of
// the meta-data: each function's counters are its blocks' counts, in block order. Several
// segments add up.
func decodeCounters(counters []byte, pkgs []pkgFuncs) error {
	r := &reader{b: counters}
	magic := r.bytes(4)
	if r.err != nil || [4]byte(magic) != counterMagic {
		return formatError("counter magic")
	}
	version := r.u32()
	if version != counterVersion {
		return formatError("counter version %d", version)
	}
	r.bytes(16) // hash of the meta-data
	flavor := r.u8()
	bigEndian := r.u8() != 0
	r.bytes(6)
	if r.err != nil || (flavor != flavorRaw && flavor != flavorULEB128) {
		return formatError("counter flavor %d", flavor)
	}
	// the footer: magic, padding, number of segments, padding
	if len(counters) < counterHeaderSize+counterFooterSize {
		return formatError("counter file too short")
	}
	footer := &reader{b: counters[len(counters)-counterFooterSize:]}
	if [4]byte(footer.bytes(4)) != counterMagic {
		return formatError("counter footer")
	}
	footer.u32()
	segments := footer.u32()
	value := func() uint32 {
		if flavor == flavorULEB128 {
			return r.uleb32()
		}
		v := r.bytes(4)
		if v == nil {
			return 0
		}
		if bigEndian {
			return binary.BigEndian.Uint32(v)
		}
		return binary.LittleEndian.Uint32(v)
	}
	for s := uint32(0); s < segments; s++ {
		if s > 0 {
			r.bytes(counterFooterSize) // each segment ends with a footer
		}
		entries := r.u64()
		strLen := r.u32()
		argsLen := r.u32()
		r.bytes(int(strLen)) // the string table and the program's arguments
		r.bytes(int(argsLen))
		if pad := r.off % 4; pad != 0 {
			r.bytes(4 - pad)
		}
		if r.err != nil || entries > uint64(len(counters)) {
			return formatError("counter segment %d", s)
		}
		for e := uint64(0); e < entries; e++ {
			n := value()
			pkgIdx := value()
			funcIdx := value()
			if r.err != nil {
				return r.err
			}
			if int(pkgIdx) >= len(pkgs) || int(funcIdx) >= len(pkgs[pkgIdx].funcs) {
				return formatError("counter of an unknown function %d/%d", pkgIdx, funcIdx)
			}
			blocks := pkgs[pkgIdx].funcs[funcIdx].Blocks
			if int(n) > len(blocks) {
				return formatError("more counters than blocks in %s", pkgs[pkgIdx].funcs[funcIdx].Name)
			}
			for i := uint32(0); i < n; i++ {
				c := value()
				if blocks[i].Count > math.MaxUint32-c {
					blocks[i].Count = math.MaxUint32
				} else {
					blocks[i].Count += c
				}
			}
			if r.err != nil {
				return r.err
			}
		}
	}
	return nil
}

// Decode reads coverage meta-data and counters (as runtime/coverage.WriteMeta and WriteCounters
// write them) into the program's instrumented functions with each block's count; functions that
// never ran have counts 0. counters may be nil (everything 0).
func Decode(meta, counters []byte) ([]Func, error) {
	pkgs, err := decodeMeta(meta)
	if err != nil {
		return nil, err
	}
	if counters != nil {
		err = decodeCounters(counters, pkgs)
		if err != nil {
			return nil, err
		}
	}
	var funcs []Func
	for _, p := range pkgs {
		funcs = append(funcs, p.funcs...)
	}
	return funcs, nil
}

// Line is one source line of instrumented code with how often it ran.
type Line struct {
	File  string
	Line  uint32
	Count uint32
}

// Lines turns blocks into lines: every line of a block takes the block's count, and a line
// shared by several blocks (a block ends where the next begins) the highest of them. Only the
// lines of blocks are returned — blank lines and comments between blocks are not code.
func Lines(funcs []Func) map[string]map[uint32]uint32 {
	out := map[string]map[uint32]uint32{}
	for _, f := range funcs {
		lines := out[f.File]
		if lines == nil {
			lines = map[uint32]uint32{}
			out[f.File] = lines
		}
		for _, b := range f.Blocks {
			for l := b.StartLine; l <= b.EndLine && l >= b.StartLine; l++ {
				c, seen := lines[l]
				if !seen || b.Count > c {
					lines[l] = b.Count
				}
				if l == math.MaxUint32 {
					break
				}
			}
		}
	}
	return out
}
