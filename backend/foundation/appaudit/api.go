package appaudit

import (
	"go/types"
	"slices"
	"strings"
)

// The app API (S67): what an app's Go code may use of the base application — a list of allowed
// names, per package below the base module. Everything else is refused, also what the base adds
// later until it is listed here. Add to it in the base's repository (reviewed): a name belongs
// on the list when an app needs it and it gives the app nothing beyond the run it is called in —
// no other company, user or database, no secrets, no live registry or shared value the app
// could change (functions hand out copies).
//
// Keys: "Name" a function, type, variable or constant of the package; "Type.Name" a method or
// field of the package's type; "Type.*" every exported method and field of the type.

// apiPackage is what an app may use of one package
type apiPackage struct {
	// all: every exported name of the package, and every method and field of its types (pure
	// computation: types, formats); except lists what is left out
	all    bool
	names  []string
	except []string
}

// apiPackages: the app API by package (path below the base module). The generated tables have
// rules of their own (generatedAllows).
var apiPackages = map[string]apiPackage{
	// pure computation: the value types, the classic functions, formats, date formulas, errors
	"backend/foundation/types":       {all: true},
	"backend/foundation/system":      {all: true},
	"backend/foundation/format":      {all: true},
	"backend/foundation/dateformula": {all: true},
	"backend/foundation/errors":      {all: true},
	"backend/foundation/flowfilter":  {names: []string{"Validate", "Kind"}},
	// translated texts — not the loading of translation files (LoadDir reads any folder)
	"backend/foundation/i18n": {names: []string{"GetInstance", "Key", "FieldKey",
		"TranslationService.Translate", "TranslationService.Message", "TranslationService.MessageWithParams",
		"TranslationService.TableCaption", "TranslationService.FieldCaption", "TranslationService.OptionCaption",
		"TranslationService.PageCaption", "TranslationService.CanonicalLanguage",
		"TranslationService.GetSupportedLanguages", "TranslationService.GetDefaultLanguage"}},
	// the run: its user, language and dates, the dialog's questions, the result — never the
	// session, the context or the dialog themselves, and nothing of another company
	"backend/foundation/codeunits": {names: []string{
		"Result", "Result.*", "PageLink", "PageLink.*", "InputField", "InputField.*", "InputLookup", "InputLookup.*",
		"InputLookupColumn", "InputLookupColumn.*", "Regional", "Regional.*",
		"Message", "Error", "Confirm", "RequestInput", "Hyperlink", "Notify", "CurrFieldNo",
		"CurrentUserID", "CurrentCompany", "CurrentLanguage", "CurrentDateTime", "CurrentDate", "CurrentTime",
		"CurrentRegional", "CurrentWorkDate", "CurrentPageParam", "CurrentDimensionLabel",
		"CanExecute", "CanRead", "HasPermission"}},
	// page functions: registered by the app (never looked up: that would reach other functions)
	"backend/foundation/functions": {names: []string{"Register", "For", "ForArgs", "ForAssistEdit", "WithDialog",
		"WithAssistEdit", "OnTable", "Func", "Option"}},
	// events: subscribing (publishing a base event would tell the other subscribers of a posting
	// that never was)
	"backend/foundation/events": {names: []string{"Event", "Event.Subscribe", "Event.Name"}},
	// page triggers (types of foundation/pages through business-logic/pages)
	"backend/business-logic/pages": {names: []string{"OnAfterGetRecord", "OnNewRecord", "OnOpenPage", "Control", "Open", "FixedFilter"}},
	"backend/foundation/pages": {names: []string{"Control", "Control.SetValue", "Control.SetEditable", "Control.SetVisible",
		"Open", "Open.Param", "Open.SetParam", "Open.SetFilter", "Open.SetFilterExpression", "Open.SelectRecord",
		"FixedFilter", "FixedFilter.*"}},
	// routines
	"backend/business-logic/codeunits": {names: []string{"RegisterRoutine", "Routine", "Routine.*", "RoutineRun",
		"RoutineRun.Interactive", "RoutineRun.Record", "RoutineRun.Parameter", "RoutineRun.Text", "RoutineRun.Message",
		"RoutineRun.Refresh", "RoutineRun.OpenPage", "RoutineRun.Transaction"}},
	// reports: the app's own, registered and run by the base
	"backend/business-logic/reports": {names: []string{"Register", "Report", "Report.Definition", "Factory",
		"Definition", "Definition.*", "Option", "Option.*", "OptionRelation", "OptionRelation.*", "DataItem", "DataItem.*",
		"TriggerFunc", "GroupTriggerFunc", "Trigger", "GroupTrigger", "Skip", "Break", "Quit",
		"IntegerTable", "Integer", "Integer.Number", "Integer.SetRange",
		"Run", "Run.SetHead", "Run.SetFilterText", "Run.SetValue", "Run.Value", "Run.PageNo", "Run.SetPageNo",
		"Run.NewPage", "Run.GroupTotal", "Run.Preview", "Run.Output", "Run.SetFileName", "Run.WriteFile",
		"Run.OpenPage", "Run.Refresh", "Run.Context", "Run.Option", "Run.OptionInt", "Run.OptionDate",
		"Run.OptionBool", "Run.OptionFile", "Run.OptionDecimal", "Run.SetOption", "Run.SetRequestFilter",
		"Run.Message", "Run.Text", "Run.SetLanguage", "Run.Language"}},
	// the posting events
	"backend/business-logic/salesposting": {names: []string{"OnBeforePost", "OnAfterPost", "BeforePost", "AfterPost",
		"NewSalesPost", "SalesPost", "SalesPost.Run"}},
	"backend/business-logic/purchposting": {names: []string{"OnBeforePost", "OnAfterPost", "BeforePost", "AfterPost",
		"NewPurchPost", "PurchPost", "PurchPost.Run"}},
	"backend/business-logic/postingevents": {names: []string{"BeforeSalesPost", "BeforeSalesPost.*", "AfterSalesPost",
		"AfterSalesPost.*", "BeforePurchPost", "BeforePurchPost.*", "AfterPurchPost", "AfterPurchPost.*"}},
	// posting through the base's routines (the G/L and the item journal), in the run's company
	// and transaction
	"backend/business-logic/genjnl":  {names: []string{"NewGenJnlPostLine", "GenJnlPostLine", "GenJnlPostLine.Run"}}, // not RunWithoutCheck: an app's line is always checked (codeunit 11)
	"backend/business-logic/itemjnl": {names: []string{"NewItemJnlPostLine", "ItemJnlPostLine", "ItemJnlPostLine.Run"}},
}

// stdVariables: the standard library's package-level variables an app may use (read: an
// assignment to any is refused) — errors to compare with, the time zones, the encodings.
// Others are shared by the whole server (unicode's tables, the default random source …).
var stdVariables = map[string]bool{
	"io.EOF": true, "io.ErrUnexpectedEOF": true, "errors.ErrUnsupported": true,
	"context.Canceled": true, "context.DeadlineExceeded": true,
	"strconv.ErrRange": true, "strconv.ErrSyntax": true,
	"time.UTC": true, "time.Local": true,
	"encoding/base64.StdEncoding": true, "encoding/base64.URLEncoding": true,
	"encoding/base64.RawStdEncoding": true, "encoding/base64.RawURLEncoding": true,
}

// apiClosedTables: tables whose records an app's code may not use — the security and system
// tables (closedRecords) and the other tables that hold the whole installation's settings or
// other users' data (global tables), AI agent runs (their e-mails and conversations), code
// coverage
var apiClosedTables = append(slices.Clone(closedRecords),
	"AIAgentRun", "CodeCoverageLine", "CodeCoverageObject", "CodeCoverageRecording", "Menu",
	"PrinterSelection", "Theme", "ThemeAsset", "UserPersonalization", "UserPreferences", "UserTheme")

// apiReadOnlyTables: tables an app's code may read but not write — global tables whose codes the
// security and system tables keep (the users' and the Job Queue's language): a rename would
// change those records through the rename cascade, past their own checks
var apiReadOnlyTables = []string{"Language"}

// recordWriteMethods: the record methods that write (refused on apiReadOnlyTables)
var recordWriteMethods = []string{"Delete", "DeleteAll", "DeleteOrError", "Insert", "InsertAll", "InsertOrError",
	"Modify", "ModifyAll", "ModifyOrError", "Rename"}

// recordMethods: the methods of a generated record an app may call — the classic record
// functions. Left out: what reaches the database or company behind the record (GetDB, SetDB,
// InitWithDBType, ChangeCompany, CreateTable …), the field metadata the SQL is built from
// (TableFields), decrypted secrets (Plain…), the API's own helpers (ToMap, FromMap, SetPage,
// SetSearch, SetSelection …) and the balance check's mark (Consistent).
var recordMethods = []string{
	"CalcFields", "CalcSums", "ClearMarks", "CompanyName", "Copy", "CopyFilter", "CopyFilters",
	"Count", "CountApprox", "Delete", "DeleteAll", "DeleteOrError", "FieldCaption", "FieldError",
	"FieldName", "FieldNo", "FieldValue", "FilterGroup", "Find", "FindFirst", "FindLast", "FindSet",
	"Get", "GetFilter", "GetFilters", "GetOrError", "GetRangeMax", "GetRangeMin", "GetTableID",
	"Init", "InitRecord", "Insert", "InsertAll", "InsertOrError", "IsEmpty", "IsTemporary",
	"KeyText", "LockTable", "Mark", "MarkedOnly", "MaxStrLen", "Modify", "ModifyAll",
	"ModifyOrError", "Next", "RecordId", "Rename", "Reset", "SetAscending", "SetCurrentKey",
	"SetFieldValue", "SetFilter", "SetFlowFilter", "SetRange", "SetRecFilter",
	"SetSelectionFilter", "TableCaption", "TestField", "TransferFields", "TriggerError",
	"Validate", "ValidateField", "XRec",
}

// appAPI answers whether a name is part of the app API
type appAPI struct {
	pkgs          map[string]apiPackage
	closed        map[string]bool // record type names
	closedPkgs    map[string]bool // their generated packages
	recordMethods map[string]bool
	readOnlyPkgs  map[string]bool // packages of apiReadOnlyTables
}

func newAppAPI() *appAPI {
	a := &appAPI{pkgs: apiPackages, closed: map[string]bool{}, closedPkgs: map[string]bool{}, recordMethods: map[string]bool{},
		readOnlyPkgs: map[string]bool{}}
	for _, t := range apiReadOnlyTables {
		a.readOnlyPkgs[strings.ToLower(t)] = true
	}
	for _, t := range apiClosedTables {
		a.closed[t] = true
		a.closedPkgs[strings.ToLower(t)] = true
	}
	for _, m := range recordMethods {
		a.recordMethods[m] = true
	}
	return a
}

const (
	generatedPkg      = "backend/generated/tables"
	generatedInternal = "backend/generated/tables/internal/"
)

// allows: the object (of package pkgPath, owned by the type owner, "" package-level) is part
// of the app API
func (a *appAPI) allows(pkgPath, owner, name string, obj types.Object) bool {
	if !exported(name) {
		return false
	}
	switch {
	case pkgPath == generatedPkg:
		return a.generatedAllows(name, obj)
	case strings.HasPrefix(pkgPath, generatedInternal):
		return a.recordPackageAllows(strings.TrimPrefix(pkgPath, generatedInternal), owner, name, obj)
	}
	p, ok := a.pkgs[pkgPath]
	if !ok {
		return false
	}
	key := name
	if owner != "" {
		key = owner + "." + name
	}
	if slices.Contains(p.except, key) || (owner != "" && slices.Contains(p.except, owner+".*")) {
		return false
	}
	if p.all {
		return owner == "" || exported(owner)
	}
	if slices.Contains(p.names, key) {
		return true
	}
	return owner != "" && slices.Contains(p.names, owner+".*")
}

// exported: an exported name
func exported(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

// generatedAllows: the names of the generated tables package an app may use — per table (its
// record type, New…, Get… of a setup table, Register…Logic, its constants, option values and
// field numbers, its trigger interfaces), never those of a closed table, and none of the
// package's functions over all tables (the table registry, NewRecords, secrets …)
func (a *appAPI) generatedAllows(name string, obj types.Object) bool {
	if _, isConst := obj.(*types.Const); isConst {
		return true // a table's number and name, option values: constants cannot be changed
	}
	table := a.tableOf(name, obj)
	return table != "" && !a.closed[table]
}

// tableOf: the table an object of the generated package belongs to ("" none): the record type
// it is, or the record type its name starts with
func (a *appAPI) tableOf(name string, obj types.Object) string {
	scope := obj.Pkg().Scope()
	isRecord := func(n string) bool {
		tn, ok := scope.Lookup(n).(*types.TypeName)
		if !ok {
			return false
		}
		named, ok := types.Unalias(tn.Type()).(*types.Named)
		if !ok || named.Obj().Pkg() == nil {
			return false
		}
		// a record type: Customer = internal/customer.Customer
		return strings.HasSuffix(named.Obj().Pkg().Path(), "/internal/"+strings.ToLower(n)) && named.Obj().Name() == n
	}
	switch fn := obj.(type) {
	case *types.Func:
		for _, pattern := range [][2]string{{"New", ""}, {"Get", ""}, {"Register", "Logic"}} {
			rest, ok := strings.CutPrefix(name, pattern[0])
			if !ok {
				continue
			}
			rest, ok = strings.CutSuffix(rest, pattern[1])
			if ok && isRecord(rest) {
				// New<T>/Get<T> take a record source and return the record; Register<T>Logic takes the logic
				if pattern[0] != "Register" && !returnsRecord(fn, rest) {
					return ""
				}
				return rest
			}
		}
		return ""
	case *types.TypeName:
		if isRecord(name) {
			return name
		}
		// the table's trigger interfaces and option types: <Table>On…, <Table><Field>
		return a.longestRecordPrefix(name, isRecord)
	case *types.Var:
		// <Table>_FieldNo, <Table>_<Field> (the option values)
		table, _, ok := strings.Cut(name, "_")
		if ok && isRecord(table) {
			return table
		}
	}
	return ""
}

// returnsRecord: fn returns *<table> (New<Table>, Get<Setup>; not Get<Table>TableSchema)
func returnsRecord(fn *types.Func, table string) bool {
	sig := fn.Type().(*types.Signature)
	if sig.Results().Len() != 1 {
		return false
	}
	return typeName(sig.Results().At(0).Type()) == table
}

func (a *appAPI) longestRecordPrefix(name string, isRecord func(string) bool) string {
	for i := len(name) - 1; i > 0; i-- {
		if isRecord(name[:i]) {
			return name[:i]
		}
	}
	return ""
}

// recordPackageAllows: the names of a table's generated package (reached through the
// generated tables package's aliases): the record's classic functions and fields, the other
// types (options, trigger interfaces) with their methods — none of a closed table, nothing of
// the shared helpers
func (a *appAPI) recordPackageAllows(pkg, owner, name string, obj types.Object) bool {
	if pkg == "shared" || strings.Contains(pkg, "/") || a.closedPkgs[pkg] {
		return false
	}
	if owner == "" {
		return true // the record type itself, its option types and trigger interfaces
	}
	if strings.ToLower(owner) != pkg {
		return exported(owner)
	}
	// the record: its classic functions, and its fields (the table's fields)
	if _, isMethod := obj.(*types.Func); isMethod {
		if a.readOnlyPkgs[pkg] && slices.Contains(recordWriteMethods, name) {
			return false
		}
		return a.recordMethods[name]
	}
	return true
}
