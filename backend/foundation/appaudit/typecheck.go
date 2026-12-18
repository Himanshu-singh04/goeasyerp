package appaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The type check (S67, S68): the source scan of Audit reads names as written, so it cannot see
// what a name stands for — a method promoted from an embedded field, a type behind an alias, a
// method called through an interface of the app's own. The type check reads the app as the
// compiler does, in the base it is merged into (after extmerge and go generate), and allows of
// the base only what the app API lists (api.go): every name the app uses that stands for a
// function, type, method, field, variable or constant of the base must be on the list — also
// what the base adds later, until it is listed. It runs where Go is installed: the
// installation's builder and the CI pipelines (app-audit -typecheck); Upload App, which has no
// Go toolchain, keeps the source scan as the first check.

// Rules of the type check
const (
	RuleAPI          = "api"           // a name of the base that is not part of the app API
	RuleGoStatement  = "go-statement"  // a go statement: code that runs without the run's user and checks
	RuleRecordSource = "record-source" // a type of the app's own that is a record source (S68)
	RuleTypeCheck    = "type-check"    // the app does not type-check in the base it is built with
)

// sourceMethods: the methods that make a value a source of records (ftables.Source): a type of
// the app's own with them — declared, promoted from an embedded field or named by an interface —
// would open records in a company or database the app chooses
var sourceMethods = []string{"GetCompany", "GetDB", "GetDBType"}

// listedPackage is what go list tells of a package
type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	CgoFiles   []string
	Export     string
	Standard   bool
	DepOnly    bool
	Module     *struct{ Path string }
	Error      *struct{ Err string }
}

// TypeCheck checks the app in appDir with Go's type information, in the base in baseDir that the
// app has been merged into (extmerge --go-root, go generate: the workspace joins the app's
// module to the base). env is added to the go command's environment. A nil report: the app has
// no Go code.
func TypeCheck(ctx context.Context, name, baseDir, appDir string, env []string, opts Options) (*Report, error) {
	data, err := os.ReadFile(filepath.Join(appDir, "go.mod"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	module := readGoMod(string(data)).module
	if module == "" {
		return nil, fmt.Errorf("%s: go.mod names no module", appDir)
	}
	pkgs, err := goList(ctx, baseDir, module, env)
	if err != nil {
		return nil, err
	}
	r := &Report{App: name}
	c, err := newChecker(pkgs, module, appDir)
	if err != nil {
		return nil, err
	}
	for _, p := range pkgs {
		if p.DepOnly || p.Module == nil || p.Module.Path != module {
			continue
		}
		if p.Error != nil {
			r.add(Finding{Rule: RuleTypeCheck, File: c.rel(p.Dir), Key: p.ImportPath, Detail: "the package does not build: " + p.Error.Err})
			continue
		}
		c.checkPackage(r, p)
	}
	r.applyExceptions(opts.Exceptions)
	return r, nil
}

// goList lists the app's packages and everything they depend on, with the export data the
// compiler wrote for each (the type information of the packages the app imports)
func goList(ctx context.Context, baseDir, module string, env []string) ([]listedPackage, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-e", "-export", "-deps",
		"-json=ImportPath,Dir,GoFiles,CgoFiles,Export,Standard,DepOnly,Module,Error", module+"/...")
	cmd.Dir = baseDir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(&stdout)
	for {
		var p listedPackage
		err = dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// checker holds the type information of the base packages the app depends on
type checker struct {
	module  string
	appDir  string
	fset    *token.FileSet
	imp     types.Importer
	exports map[string]string
	// base: the base packages the app depends on (directly or not)
	base []*types.Package
	// owners: a struct field of a base type → the name of the type it belongs to
	owners map[*types.Var]string
	api    *appAPI
}

func newChecker(pkgs []listedPackage, module, appDir string) (*checker, error) {
	abs, err := filepath.Abs(appDir)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	c := &checker{module: module, appDir: abs, fset: token.NewFileSet(), exports: map[string]string{},
		owners: map[*types.Var]string{}, api: newAppAPI()}
	for _, p := range pkgs {
		if p.Export != "" {
			c.exports[p.ImportPath] = p.Export
		}
	}
	c.imp = importer.ForCompiler(c.fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := c.exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	for _, p := range pkgs {
		if !isBasePath(p.ImportPath) || p.Export == "" {
			continue
		}
		pkg, err := c.imp.Import(p.ImportPath)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", p.ImportPath, err)
		}
		c.base = append(c.base, pkg)
		c.noteOwners(pkg)
	}
	return c, nil
}

// isBasePath: the import path is of the base application's module
func isBasePath(p string) bool {
	return p == BaseModule || strings.HasPrefix(p, BaseModule+"/")
}

// noteOwners records which type each struct field of the package's types belongs to
func (c *checker) noteOwners(pkg *types.Package) {
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		switch obj := scope.Lookup(name).(type) {
		case *types.TypeName:
			if !obj.IsAlias() {
				c.noteStruct(obj.Type().Underlying(), obj.Name(), 0)
			}
		case *types.Var:
			// a variable of a struct type of its own (a table's option values:
			// Customer_Blocked.Ship): its fields belong to the variable
			if _, named := obj.Type().(*types.Named); !named {
				c.noteStruct(obj.Type().Underlying(), obj.Name(), 0)
			}
		}
	}
}

func (c *checker) noteStruct(t types.Type, owner string, depth int) {
	st, ok := t.(*types.Struct)
	if !ok || depth > 4 {
		return
	}
	for i := range st.NumFields() {
		f := st.Field(i)
		if _, known := c.owners[f]; !known {
			c.owners[f] = owner
		}
		// fields of a struct literal type inside the type: they belong to the same type
		if _, named := f.Type().(*types.Named); !named {
			c.noteStruct(f.Type().Underlying(), owner, depth+1)
		}
	}
}

// rel: the file's path in the app's folder (for the report)
func (c *checker) rel(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	rel, err := filepath.Rel(c.appDir, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}

// checkPackage type-checks one of the app's packages and applies the rules
func (c *checker) checkPackage(r *Report, p listedPackage) {
	var files []*ast.File
	for _, f := range append(append([]string{}, p.GoFiles...), p.CgoFiles...) {
		file, err := parser.ParseFile(c.fset, filepath.Join(p.Dir, f), nil, parser.SkipObjectResolution)
		if err != nil {
			r.add(Finding{Rule: RuleTypeCheck, File: c.rel(filepath.Join(p.Dir, f)), Key: p.ImportPath, Detail: "the file does not parse: " + err.Error()})
			return
		}
		files = append(files, file)
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	var firstErr error
	conf := types.Config{Importer: c.imp, Error: func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}}
	pkg, _ := conf.Check(p.ImportPath, c.fset, files, info)
	if firstErr != nil {
		r.add(Finding{Rule: RuleTypeCheck, File: c.rel(p.Dir), Key: p.ImportPath, Detail: "the package does not type-check: " + firstErr.Error()})
		return
	}
	pc := &pkgCheck{checker: c, r: r, info: info, pkg: pkg, seen: map[string]bool{}}
	pc.uses()
	for _, file := range files {
		pc.file(file)
	}
	pc.recordSources()
}

// pkgCheck is the check of one package of the app
type pkgCheck struct {
	*checker
	r    *Report
	info *types.Info
	pkg  *types.Package
	seen map[string]bool // file + key reported already
}

func (pc *pkgCheck) add(pos token.Pos, rule, key, detail string) {
	position := pc.fset.Position(pos)
	file := pc.rel(position.Filename)
	if pc.seen[rule+"\x00"+file+"\x00"+key] {
		return
	}
	pc.seen[rule+"\x00"+file+"\x00"+key] = true
	pc.r.add(Finding{Rule: rule, File: file, Line: position.Line, Key: key, Detail: detail})
}

// uses: every name of the base the package uses must be part of the app API
func (pc *pkgCheck) uses() {
	idents := make([]*ast.Ident, 0, len(pc.info.Uses))
	for id := range pc.info.Uses {
		idents = append(idents, id)
	}
	sort.Slice(idents, func(i, j int) bool { return idents[i].Pos() < idents[j].Pos() })
	for _, id := range idents {
		obj := pc.info.Uses[id]
		if obj == nil || obj.Pkg() == nil {
			continue
		}
		if v, isVar := obj.(*types.Var); isVar && !v.IsField() && v.Parent() == v.Pkg().Scope() && isStandardLibrary(v.Pkg().Path()) {
			key := v.Pkg().Path() + "." + v.Name()
			if !stdVariables[key] {
				pc.add(id.Pos(), RuleAPI, key, "an app may not use this variable of the standard library (shared by the whole server)")
			}
			continue
		}
		if !isBasePath(obj.Pkg().Path()) {
			continue
		}
		key, ok := pc.allowed(obj)
		if !ok {
			pc.add(id.Pos(), RuleAPI, key, "not part of the app API: an app may use only what the base lists for apps (EXTENSIONS.md, \"What an app's code may use\")")
		}
	}
}

// allowed: the object's key and whether the app API lists it
func (c *checker) allowed(obj types.Object) (string, bool) {
	pkgPath := strings.TrimPrefix(strings.TrimPrefix(obj.Pkg().Path(), BaseModule), "/")
	owner, name := c.ownerOf(obj)
	key := pkgPath + "." + name
	if owner != "" {
		key = pkgPath + "." + owner + "." + name
	}
	if _, isPkg := obj.(*types.PkgName); isPkg {
		return key, true // the import itself: the source scan checks the import paths
	}
	return key, c.api.allows(pkgPath, owner, name, obj)
}

// ownerOf: the type an object belongs to ("" a package-level object) and its name
func (c *checker) ownerOf(obj types.Object) (string, string) {
	switch o := obj.(type) {
	case *types.Func:
		o = o.Origin()
		sig, _ := o.Type().(*types.Signature)
		if sig != nil && sig.Recv() != nil {
			return typeName(sig.Recv().Type()), o.Name()
		}
		return "", o.Name()
	case *types.Var:
		o = o.Origin()
		if o.IsField() {
			owner, ok := c.owners[o]
			if !ok {
				owner = "?"
			}
			return owner, o.Name()
		}
		return "", o.Name()
	}
	return "", obj.Name()
}

// typeName: the name of a (pointer to a) named type, "?" for another type
func typeName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	switch n := types.Unalias(t).(type) {
	case *types.Named:
		return n.Origin().Obj().Name()
	}
	return "?"
}

// file applies the rules that look at the code's statements
func (pc *pkgCheck) file(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.GoStmt:
			pc.add(s.Pos(), RuleGoStatement, "go", goStatementDetail)
		case *ast.AssignStmt:
			if s.Tok != token.DEFINE {
				for _, lhs := range s.Lhs {
					pc.write(lhs)
				}
			}
		case *ast.IncDecStmt:
			pc.write(s.X)
		case *ast.RangeStmt:
			if s.Tok == token.ASSIGN {
				if s.Key != nil {
					pc.write(s.Key)
				}
				if s.Value != nil {
					pc.write(s.Value)
				}
			}
		case *ast.UnaryExpr:
			if s.Op == token.AND {
				pc.write(s.X)
			}
		case *ast.CallExpr:
			pc.call(s)
		case *ast.InterfaceType:
			pc.appInterface(s)
		}
		return true
	})
}

const goStatementDetail = "go statements are not allowed in an app: the code would run without the run's user, its permissions and its transaction"

// write: the expression is written (assigned, its address taken): refused when it is, or is a
// part of, a variable of another package — the base's or the standard library's
func (pc *pkgCheck) write(e ast.Expr) {
	root, through := pc.root(e)
	if v := pc.packageVar(root); v != nil {
		pc.add(e.Pos(), RuleAssign, v.Pkg().Path()+"."+v.Name(),
			"an app may not change another package's variables, or take their address (it would change the base's or Go's behaviour for the whole server)")
		return
	}
	// *p = v: the whole value behind a pointer to a type of another package (an event, a
	// location of the time package …) — shared with the base, which owns it
	if through != nil {
		if t := through.Elem(); declaredOutside(t, pc.module) {
			pc.add(e.Pos(), RuleAssign, "*"+types.TypeString(t, nil),
				"an app may not overwrite a value of another package's type through a pointer (it may be the base's own)")
		}
	}
}

// root: the variable an expression writes into (through fields, elements and parentheses) and,
// for *p, the pointer type written through
func (pc *pkgCheck) root(e ast.Expr) (ast.Expr, *types.Pointer) {
	var through *types.Pointer
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.StarExpr:
			if through == nil {
				if p, ok := pc.info.TypeOf(x.X).Underlying().(*types.Pointer); ok {
					through = p
				}
			}
			e = x.X
		case *ast.SelectorExpr:
			if sel, ok := pc.info.Selections[x]; ok && sel.Kind() == types.FieldVal {
				e = x.X
				continue
			}
			return e, through
		default:
			return e, through
		}
	}
}

// packageVar: the package-level variable of another package the expression names (nil none)
func (pc *pkgCheck) packageVar(e ast.Expr) *types.Var {
	var id *ast.Ident
	switch x := e.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		if _, isSel := pc.info.Selections[x]; isSel {
			return nil
		}
		id = x.Sel
	default:
		return nil
	}
	v, ok := pc.info.Uses[id].(*types.Var)
	if !ok || v.Pkg() == nil || v.IsField() || v.Parent() != v.Pkg().Scope() {
		return nil
	}
	if within(v.Pkg().Path(), pc.module) {
		return nil
	}
	return v
}

// declaredOutside: a named type declared outside the app's module
func declaredOutside(t types.Type, module string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	return !within(n.Obj().Pkg().Path(), module)
}

// call: built-in functions that change their first argument, and methods with a pointer
// receiver called on a variable (Go takes its address)
func (pc *pkgCheck) call(call *ast.CallExpr) {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && len(call.Args) > 0 {
		if b, ok := pc.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "copy", "clear", "delete", "append":
				pc.write(call.Args[0])
			}
		}
		return
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	selection, ok := pc.info.Selections[sel]
	if !ok || selection.Kind() != types.MethodVal {
		return
	}
	fn, ok := selection.Obj().(*types.Func)
	if !ok {
		return
	}
	recv := fn.Type().(*types.Signature).Recv()
	if recv == nil {
		return
	}
	if _, ptrRecv := recv.Type().(*types.Pointer); !ptrRecv {
		return
	}
	if _, ptrOperand := pc.info.TypeOf(sel.X).Underlying().(*types.Pointer); ptrOperand {
		return
	}
	root, _ := pc.root(sel.X)
	if v := pc.packageVar(root); v != nil {
		pc.add(sel.Pos(), RuleAssign, v.Pkg().Path()+"."+v.Name(),
			"an app may not change another package's variables (a method with a pointer receiver on it)")
	}
}

// appInterface: an interface type of the app's own that a type of the base satisfies would call
// the base type's methods by the interface's names — each must be part of the app API for
// that type (otherwise an interface would reach what the list leaves out)
func (pc *pkgCheck) appInterface(node *ast.InterfaceType) {
	tv, ok := pc.info.Types[node]
	if !ok {
		return
	}
	iface, ok := tv.Type.Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return
	}
	for _, m := range sourceMethods {
		if obj, _, _ := types.LookupFieldOrMethod(iface, false, pc.pkg, m); obj != nil {
			pc.add(node.Pos(), RuleRecordSource, "interface."+m, recordSourceDetail)
			return
		}
	}
	for _, basePkg := range pc.base {
		scope := basePkg.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok || named.TypeParams().Len() > 0 {
				continue
			}
			if _, isIface := named.Underlying().(*types.Interface); isIface {
				continue
			}
			for _, t := range []types.Type{named, types.NewPointer(named)} {
				if !types.Implements(t, iface) {
					continue
				}
				for i := range iface.NumMethods() {
					m := iface.Method(i)
					obj, _, _ := types.LookupFieldOrMethod(t, false, m.Pkg(), m.Name())
					if obj == nil || obj.Pkg() == nil || !isBasePath(obj.Pkg().Path()) {
						continue
					}
					key, allowed := pc.allowed(obj)
					if !allowed {
						pc.add(node.Pos(), RuleAPI, key, fmt.Sprintf("an interface of the app that %s satisfies would call its method %s, which is not part of the app API",
							tn.Name(), m.Name()))
					}
				}
			}
		}
	}
}

const recordSourceDetail = "a type of the app's own may not be a record source (GetCompany, GetDB, GetDBType — declared, promoted from an embedded field or named by an interface): records are opened from the base's sources only"

// recordSources: no type the app declares is a record source (S68) — the types it names and the
// struct types it writes
func (pc *pkgCheck) recordSources() {
	check := func(pos token.Pos, name string, t types.Type) {
		if t == nil {
			return
		}
		if _, isParam := t.(*types.TypeParam); isParam {
			return // its constraint is an interface: checked where it is written
		}
		for _, candidate := range []types.Type{t, types.NewPointer(t)} {
			if _, isPtr := t.Underlying().(*types.Pointer); isPtr && candidate != t {
				continue
			}
			if _, isIface := t.Underlying().(*types.Interface); isIface && candidate != t {
				continue
			}
			for _, m := range sourceMethods {
				if obj, _, _ := types.LookupFieldOrMethod(candidate, false, pc.pkg, m); obj != nil {
					if _, isFunc := obj.(*types.Func); isFunc {
						pc.add(pos, RuleRecordSource, name+"."+m, recordSourceDetail)
						return
					}
				}
			}
		}
	}
	defs := make([]*ast.Ident, 0, len(pc.info.Defs))
	for id := range pc.info.Defs {
		defs = append(defs, id)
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Pos() < defs[j].Pos() })
	for _, id := range defs {
		if tn, ok := pc.info.Defs[id].(*types.TypeName); ok && !tn.IsAlias() {
			check(id.Pos(), tn.Name(), tn.Type())
		}
	}
	exprs := make([]ast.Expr, 0)
	for e := range pc.info.Types {
		if _, ok := e.(*ast.StructType); ok {
			exprs = append(exprs, e)
		}
	}
	sort.Slice(exprs, func(i, j int) bool { return exprs[i].Pos() < exprs[j].Pos() })
	for _, e := range exprs {
		check(e.Pos(), "struct", pc.info.Types[e].Type)
	}
}
