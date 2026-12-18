package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"unicode"

	"gopkg.in/yaml.v3"
)

// TableDef represents a table definition from YAML
type TableDef struct {
	Table struct {
		ID         int    `yaml:"id"`
		Name       string `yaml:"name"`
		APIName    string `yaml:"api_name"`    // Name in the API and the pages' source_table (default: name)
		App        string `yaml:"app"`         // Set by extmerge on a table of an extension: the extension's app id
		Global     bool   `yaml:"global"`      // If true, table is global (no company prefix)
		SetupTable bool   `yaml:"setup_table"` // If true, singleton setup table (single blank-PK record)
		Posted     bool   `yaml:"posted"`      // Written by posting only (ledger entries, registers)
		// History: a posted document — a record of what happened, kept as it was
		History bool `yaml:"history"`
		// Protected: a security or system table (users, roles, permissions, tokens, apps …) —
		// every write, with or without triggers, is checked by the base application's
		// CheckWrite; an app registers no logic on it
		Protected bool `yaml:"protected"`
		// RefuseDeleteWhenUsed: a delete with triggers is refused while a record refers to this
		// one: "all" (any record, for codes such as Payment Terms) or "current" (not posted
		// entries and documents: for master data whose OnDelete deals with its entries)
		RefuseDeleteWhenUsed string  `yaml:"refuse_delete_when_used"`
		Fields               []Field `yaml:"fields"`
		Keys                 []Key   `yaml:"keys"`
		// DataCaptionFields (classic DataCaptionFields): fields whose values the pages show in
		// the title of a card ("Finance Charge Terms – STD Standard finance charge")
		DataCaptionFields []string `yaml:"data_caption_fields"`
	} `yaml:"table"`

	// FlowFilterFields (derived): fields with flow_filter: true, taken out of Fields after
	// parsing — they are not stored columns, the record only keeps their filter expression
	FlowFilterFields []Field `yaml:"-"`

	// References (derived): per primary key field (db name), the fields of other tables
	// whose table_relation points to it — updated when the record is renamed (Rename)
	References map[string][]Reference `yaml:"-"`
}

// Reference is a field of a table that refers to another table's key field
type Reference struct {
	Table  string // referencing table name (e.g. "Customer Ledger Entry")
	Global bool   // referencing table has no company prefix
	Column string // referencing column (e.g. "customer_no")
	// CondColumn / CondValue: a conditional relation refers only from records whose
	// CondColumn has CondValue (balancing accounts of type Customer)
	CondColumn string
	CondValue  int
	// History: the referring table holds posted entries or documents
	History bool
}

// Key represents an index/key on a table
type Key struct {
	Name      string   `yaml:"name"`      // Key name (e.g., "customer_open")
	Fields    []string `yaml:"fields"`    // Fields in the key (e.g., ["customer_no", "open"])
	Unique    bool     `yaml:"unique"`    // Whether this is a UNIQUE index
	Clustered bool     `yaml:"clustered"` // Primary key-like behavior (concept)
	// SumIndexFields (SIFT): the database keeps a totals table for this key with
	// these fields summed, and FlowFields over the key's fields read the totals
	SumIndexFields []string `yaml:"sum_index_fields"`
}

// Field represents a single field in a table
type Field struct {
	No int `yaml:"no"` // Field number (field ID): unique in the table, never changed or reused
	// CaptionClass (classic CaptionClass): the caption expression the field's caption is
	// resolved with, "<area>,<arguments>" — "1,<kind>,<n>" a dimension field (the company's
	// name for dimension n), "3,<text>" a free text (i18n/captionclass.go)
	CaptionClass  string      `yaml:"caption_class"`
	App           string      `yaml:"app"` // Set by extmerge on fields an extension adds: the extension's app id
	Name          string      `yaml:"name"`
	Type          string      `yaml:"type"`
	DBName        string      `yaml:"db_name"`
	PrimaryKey    bool        `yaml:"primary_key"`
	Length        int         `yaml:"length"`
	Required      bool        `yaml:"required"`
	Default       interface{} `yaml:"default"`
	AutoTimestamp bool        `yaml:"auto_timestamp"`
	Validation    *Validation `yaml:"validation"`
	// HasFieldFilter / FieldFilterColumn (derived, FlowFields): a "field_filter" flow filter
	// applies the filter held in the record's FieldFilterColumn (Totaling) — such FlowFields are
	// calculated per record for those records and cannot be filtered or sorted on in lists
	HasFieldFilter    bool           `yaml:"-"`
	FieldFilterColumn string         `yaml:"-"`
	TableRelation     *TableRelation `yaml:"table_relation"`
	Options           []string       `yaml:"options"`      // For Option type fields (enum values)
	Precision         int            `yaml:"precision"`    // For Decimal type (total digits)
	Scale             int            `yaml:"scale"`        // For Decimal type (decimal places)
	FlowField         bool           `yaml:"flow_field"`   // For FlowFields (calculated fields)
	CalcFormula       string         `yaml:"calc_formula"` // Sum, Count, Lookup, Exist, Average, Min, Max
	SourceTable       string         `yaml:"source_table"` // Table to calculate from
	// RecordID (derived from type: RecordID): the field holds a reference to one record of any
	// table (foundation/recordid) — stored as a text of recordid.MaxLength with an index of its
	// own, and a rename of the record updates it
	RecordID bool `yaml:"-"`
	// SourceGlobal (derived): the source table is global — its name has no company prefix
	// (Object, Object Translation)
	SourceGlobal bool         `yaml:"-"`
	SourceField  string       `yaml:"source_field"` // Field to aggregate
	FlowFilters  []FlowFilter `yaml:"flow_filters"` // Filter conditions
	// ReverseSign (Sum FlowFields): the total with the opposite sign (classic CalcFormula=-Sum,
	// e.g. Customer Payments)
	ReverseSign bool `yaml:"reverse_sign"`
	// FlowFilter (FieldClass FlowFilter): not stored; holds a filter expression the
	// user sets (e.g. Date Filter), applied by FlowFields with a flow filter of type "filter"
	FlowFilter bool `yaml:"flow_filter"`
	// Sensitive: never sent by the table API (e.g. User.password_hash), and not usable in
	// filters, sorting, search or lookup columns; the API cannot set it either
	Sensitive bool `yaml:"sensitive"`
	// Masked (ExtendedDatatype Masked): a secret that can be set through the API but is
	// never read back — responses carry tables.MaskedValue when it has a value (e.g.
	// SMTP_Setup.password); not usable in filters, sorting, search or lookup columns
	Masked bool `yaml:"masked"`
	// Encrypted: a masked secret the server has to read back in clear (e.g. the SMTP
	// password it logs in with) is stored encrypted (backend/foundation/secrets, AES-256-GCM)
	// — Insert/Modify/InsertAll encrypt it, Plain<Field>() decrypts it. Requires masked and
	// types.Text. Not for values that are only compared (user passwords: hash them, sensitive).
	Encrypted bool `yaml:"encrypted"`
	// DateFormula: a types.Code field that holds a date formula ("30D", "1M+CM"); the field
	// checks and ValidateField reject a value that is not one (foundation/dateformula), and
	// business logic calculates with it: system.CalcDate(string(rec.Due_date_calculation), d)
	DateFormula bool `yaml:"date_formula"`
	// Content (BLOB fields): what the field may hold — "picture" (the default: PNG/JPEG/WebP,
	// decoded, re-encoded and scaled) or "any" (any file, stored byte for byte, served as a
	// download — foundation/blobfile)
	Content string `yaml:"content"`
	// MaxSize (content: any): the largest file in bytes (0: the request body limit)
	MaxSize int `yaml:"max_size"`
	// OnOwnerDelete (RecordID fields): "delete" — a record this field refers to takes the rows
	// that refer to it along when it is deleted with its triggers (recordid.DeleteOwned)
	OnOwnerDelete string `yaml:"on_owner_delete"`
	// Editable: false (classic Editable=No) — the pages show the field read-only and the API
	// keeps its stored value; business logic (Go) can still set it
	Editable *bool `yaml:"editable"`
	// DecimalPlaces (classic DecimalPlaces "min:max"): the pages show a decimal with at least
	// min and at most max digits after the point ("2:5" → 0.01, 0.00001); storage keeps scale
	DecimalPlaces string `yaml:"decimal_places"`

	// Derived (not in YAML): for a FlowField with exactly one "field" flow filter, the
	// source column to group by and the record map key holding its value. Set by
	// prepareTemplateData; empty means CalcFieldsForRecords calculates per record.
	BatchKeyField string `yaml:"-"`
	BatchKeyValue string `yaml:"-"`
	// SIFTKey (derived): the source table's SIFT key this FlowField reads its totals from
	// ("" = sums the entries)
	SIFTKey string `yaml:"-"`
	// SIFTKeyFiltered (derived): the SIFT key to read when a FlowFilter of this FlowField is
	// set (its key must contain the filtered fields too); "" = sums the entries then
	SIFTKeyFiltered string `yaml:"-"`
	// FilterRefs (derived): the flow filters of type "filter" (FlowFilter fields applied)
	FilterRefs []FlowFilter `yaml:"-"`
}

// FlowFilter represents a filter condition for FlowField calculation
type FlowFilter struct {
	Field string `yaml:"field"` // Field name in source table
	Type  string `yaml:"type"`  // "const", "field", "filter" (apply a FlowFilter field of this table), "field_filter" (a stored field of this table holding a filter, e.g. Totaling) or "language" (the current user's language, i18n.SessionLanguage — Object Caption)
	Value string `yaml:"value"` // Constant value, or field / FlowFilter field name of the current table
	// UpperLimit (type "filter"): only the upper end of the FlowFilter applies — up to the
	// filter's last date, from the start ("Balance at Date": Posting Date = UpperLimit(Date Filter))
	UpperLimit bool `yaml:"upper_limit"`

	// Language (derived): the value is the current user's language (type "language")
	Language bool `yaml:"-"`
	// TextConst (derived, type "const"): the source field holds a text or code — the value is a
	// text, else a number, true or false
	TextConst bool `yaml:"-"`

	// Derived for type "filter": the FlowFilter field's struct field and flowfilter kind
	FilterField string `yaml:"-"`
	Kind        string `yaml:"-"`
	// Derived for type "field": the database column of the current table's field
	ValueColumn string `yaml:"-"`
	// Derived for type "field" when a "field_filter" flow filter on the same source field
	// exists: the struct field holding the filter (e.g. Totaling) and the source field's
	// flowfilter kind — a filter in it replaces the equality (classic FIELD(FILTER(Totaling)))
	OverrideField string `yaml:"-"`
	OverrideKind  string `yaml:"-"`
}

// LookupColumn defines a column to display in the lookup dropdown
type LookupColumn struct {
	Source string `yaml:"source"` // Field name to display
	Width  int    `yaml:"width"`  // Column width in pixels (optional)
	// Search (optional): the stored field the dropdown's search looks in for this column — a
	// FlowField is shown, not searched (Object's Caption searches its Name)
	Search string `yaml:"search"`
}

// TableRelation represents a foreign key relationship to another table
type TableRelation struct {
	Table         string         `yaml:"table"`
	Field         string         `yaml:"field"`
	DisplayField  string         `yaml:"display_field"`  // Field to show in dropdown (e.g., "description") - simple mode
	LookupColumns []LookupColumn `yaml:"lookup_columns"` // Columns to show in dropdown - advanced mode
	SearchTimeout int            `yaml:"search_timeout"` // Auto-clear search after N milliseconds (default: 1500)
	Validate      *bool          `yaml:"validate"`       // Whether to validate the relation (default: true)
	// Conditions (classic IF (Type=CONST(x)) Table ELSE IF …): the relation depends on another
	// field of the record — each condition is a relation of its own (Table, Field, lookup
	// columns) that applies when the record's field equals the value; Table/Field stay blank
	Conditions []RelationCondition `yaml:"conditions"`
	// Filters (classic TableRelation … WHERE (Field=FIELD(x)) / CONST(y)): the related records
	// are those whose column matches this record's field (field) or a constant (const) — for a
	// key part of a composite key (Reminder Level No. of the record's Reminder Terms)
	Filters map[string]RelationFilter `yaml:"filters"`
}

// RelationFilter is one WHERE condition of a table relation: a field of this record or a constant
type RelationFilter struct {
	Field string      `yaml:"field"`
	Const interface{} `yaml:"const"`
}

// SortedFilters returns the relation's filters in column order (stable generated code)
func (tr *TableRelation) SortedFilters() []struct {
	Column string
	RelationFilter
} {
	var out []struct {
		Column string
		RelationFilter
	}
	cols := make([]string, 0, len(tr.Filters))
	for col := range tr.Filters {
		cols = append(cols, col)
	}
	sort.Strings(cols)
	for _, col := range cols {
		out = append(out, struct {
			Column string
			RelationFilter
		}{col, tr.Filters[col]})
	}
	return out
}

// RelationCondition is one branch of a conditional table relation
type RelationCondition struct {
	When struct {
		Field string `yaml:"field"` // an option field of the same table (e.g. bal_account_type)
		Equal int    `yaml:"equal"` // the option's number
	} `yaml:"when"`
	TableRelation `yaml:",inline"`
}

// Branches returns the relations of a field: its conditions, or itself
func (tr *TableRelation) Branches() []RelationCondition {
	if len(tr.Conditions) > 0 {
		return tr.Conditions
	}
	return []RelationCondition{{TableRelation: *tr}}
}

// ShouldValidate returns whether this table relation should be validated
func (tr *TableRelation) ShouldValidate() bool {
	if tr.Validate == nil {
		return true // default is true
	}
	return *tr.Validate
}

// Validation represents field validation rules
// Validation is a field's range (classic MinValue / MaxValue): min, max or both; on whole
// numbers and decimals
type Validation struct {
	Min interface{} `yaml:"min"`
	Max interface{} `yaml:"max"`
}

// TemplateData is the data passed to templates
type TemplateData struct {
	TableDef
	StructName       string
	PackageName      string
	GeneratedPkg     string // Import alias for generated package (e.g., "gtables")
	HasSumFields     bool   // a stored decimal or integer field (CalcSums)
	HasTimeField     bool
	HasCodeField     bool
	HasTextField     bool
	HasOptionField   bool
	HasDecimalField  bool
	HasDateField     bool
	HasDateTimeField bool
	HasFlowField     bool
	HasBlobField     bool
	HasIntField      bool
	FirstPrimaryKey  *Field        // First primary key field (for GetPrimaryKeyField/Value)
	SIFTKeys         []SIFTKeyData // this table's keys with sum_index_fields
	UsesSIFT         bool          // imports the sift package (own SIFT keys or FlowFields reading totals)
	UsesFlowFilter   bool          // imports the flowfilter package (table has FlowFilter fields)
	EncryptedFields  []Field       // fields stored encrypted (encrypted: true)
	// HasFilterableFlowField: Sum/Count FlowFields lists can filter on (FlowFieldFilterKind)
	HasFilterableFlowField bool
}

// SIFTKeyData is a key with sum index fields, as the templates need it
type SIFTKeyData struct {
	Name   string
	Fields []SIFTColumn
	Sums   []SIFTColumn
}

// SIFTColumn is a key or sum column of a SIFT key (column name and sift.Kind)
type SIFTColumn struct {
	Name string
	Kind string
}

func main() {
	// Run by go:generate in backend/generated/tables (generate.go): the definitions, the
	// generated code and the business logic are found relative to it
	defsDir := flag.String("defs", "../../definitions/tables", "directory of the table definitions (*.yaml)")
	outDir := flag.String("out", ".", "directory of the generated code (package tables)")
	logicDir := flag.String("logic", "../../business-logic/tables", "directory of the business logic: a new table gets a starting file here")
	appFile := flag.String("app", "../../definitions/application.yaml", "the base application's application.yaml (number series)")
	flag.Parse()

	app, err := loadApplication(*appFile)
	if err != nil {
		fmt.Printf("Error reading the application: %v\n", err)
		os.Exit(1)
	}

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		fmt.Printf("Error creating output directory: %v\n", err)
		os.Exit(1)
	}

	// Find all YAML definition files
	yamlFiles, err := filepath.Glob(filepath.Join(*defsDir, "*.yaml"))
	if err != nil {
		fmt.Printf("Error finding YAML files: %v\n", err)
		os.Exit(1)
	}

	if len(yamlFiles) == 0 {
		fmt.Println("No YAML definition files found in", *defsDir)
		os.Exit(1)
	}
	sort.Strings(yamlFiles)

	fmt.Printf("Found %d table definition(s)\n", len(yamlFiles))

	// Pass 1: read every definition. A FlowField reads the totals of a SIFT key on its
	// source table, so FlowFields can only be resolved when all tables are known.
	defs, byStruct, failed := readDefinitions(yamlFiles, app)
	if failed {
		os.Exit(1)
	}
	for _, p := range defs {
		resolveFlowFieldSIFT(p.def, byStruct)
	}
	resolveReferences(defs, func(d parsed) *TableDef { return d.def })
	for _, d := range defs {
		if err := checkRefuseDelete(d.def); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(d.file), err)
			os.Exit(1)
		}
	}

	// Pass 2: generate — the data in table order (its warnings print in that order), the files
	// in parallel: each table's file is independent, and formatting the code is most of the
	// time (an app build on a small server runs this every time). Each table is a package of
	// its own (facade.go); a file is written only when it changed.
	tableNameByStruct = map[string]string{}
	for s, d := range byStruct {
		tableNameByStruct[s] = d.Table.Name
	}
	var all []TemplateData
	jobs := make([]genJob, 0, len(defs))
	packages := map[string]string{}
	written := map[string]bool{}
	for _, p := range defs {
		data := prepareTemplateData(p.def)
		if other, ok := packages[data.PackageName]; ok {
			fmt.Printf("✗ %s: tables %s and %s would share the package %s\n", filepath.Base(p.file), other, data.Table.Name, data.PackageName)
			os.Exit(1)
		}
		packages[data.PackageName] = data.Table.Name
		all = append(all, data)
		file := filepath.Join(tablePackageDir(*outDir, data.PackageName), data.PackageName+"_gen.go")
		written[file] = true
		jobs = append(jobs, genJob{
			file:   file,
			source: filepath.Base(p.file),
			data:   data,
		})
	}
	if err := generateAll(jobs, runtime.NumCPU()); err != nil {
		fmt.Printf("✗ %v\n", err)
		os.Exit(1)
	}
	sharedFile := filepath.Join(tablePackageDir(*outDir, sharedPackage), sharedPackage+"_gen.go")
	written[sharedFile] = true
	if err := generateFile(sharedFile, "shared", sharedTemplate, nil); err != nil {
		fmt.Printf("✗ shared_gen.go: %v\n", err)
		os.Exit(1)
	}
	for _, data := range all {
		// A new table gets a starting business logic file (never overwritten)
		logicFile := filepath.Join(*logicDir, strings.ToLower(data.StructName)+".go")
		if !fileExists(logicFile) {
			if err := generateFile(logicFile, "logic", businessTemplate, data); err != nil {
				fmt.Printf("✗ %s: %v\n", filepath.Base(logicFile), err)
				os.Exit(1)
			}
			fmt.Printf("  ✓ Created business logic: %s\n", logicFile)
		}
	}
	tablesSrc, err := renderFile("tables", tablesTemplate, all)
	if err == nil {
		tablesSrc, err = facadeSource(tablesSrc, jobs)
	}
	if err == nil {
		err = writeIfChanged(filepath.Join(*outDir, "tables_gen.go"), tablesSrc)
	}
	if err != nil {
		fmt.Printf("✗ tables_gen.go: %v\n", err)
		os.Exit(1)
	}
	// What an earlier run left and this one did not write: a removed table, an uninstalled
	// app, the former single-package files
	if err := removeStale(*outDir, written); err != nil {
		fmt.Printf("✗ %v\n", err)
		os.Exit(1)
	}

	if siftNotesHidden > 0 {
		fmt.Printf("%d FlowField note(s) on SIFT keys not shown (%s=false)\n", siftNotesHidden, envSIFTWarnings)
	}
	fmt.Printf("✓ Generated %d table(s) in %s\n", len(all), *outDir)
}

// parsed is a table definition and the file it comes from
type parsed struct {
	file string
	def  *TableDef
}

// readDefinitions reads and checks the definitions — each on its own, then what they say about
// each other; the mistakes are printed, failed when there are any
func readDefinitions(yamlFiles []string, app *application) (defs []parsed, byStruct map[string]*TableDef, failed bool) {
	byStruct = map[string]*TableDef{}
	for _, yamlFile := range yamlFiles {
		tableDef, err := parseYAML(yamlFile)
		if err != nil {
			fmt.Printf("✗ Error parsing %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateValues(tableDef); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateNumberSeries(tableDef, app); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateFieldNumbers(tableDef); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateRelationConditions(tableDef); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateFieldProperties(tableDef); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		if err := validateDateFormulaFields(tableDef); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(yamlFile), err)
			failed = true
			continue
		}
		splitFlowFilterFields(tableDef)
		languageFlowFilters(tableDef)
		defs = append(defs, parsed{yamlFile, tableDef})
		byStruct[toPascalCase(tableDef.Table.Name)] = tableDef
	}
	names := map[string]string{}
	for _, p := range defs {
		if err := validateTableNames(p.def, names); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
		}
		if err := validateFieldReferences(p.def, byStruct); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
			continue
		}
		markGlobalSources(p.def, byStruct)
		if err := validateCaptionClasses(p.def); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
		}
		if err := validateSIFTKeys(p.def); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
		}
		if err := validateFlowFilters(p.def, byStruct); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
		}
		if err := validateSensitiveFields(p.def, byStruct); err != nil {
			fmt.Printf("✗ %s: %v\n", filepath.Base(p.file), err)
			failed = true
		}
	}
	return defs, byStruct, failed
}

// parseYAML reads and parses a YAML definition file
func parseYAML(filename string) (*TableDef, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	var def TableDef
	if err := yaml.Unmarshal(data, &def); err != nil {
		return nil, err
	}

	// Auto-fill db_name if not specified
	for i := range def.Table.Fields {
		if def.Table.Fields[i].DBName == "" {
			def.Table.Fields[i].DBName = toSnakeCase(def.Table.Fields[i].Name)
		}
	}
	if err := prepareRecordIDFields(&def); err != nil {
		return nil, err
	}

	return &def, nil
}

// recordIDLength is the length of a RecordID field (recordid.MaxLength)
const recordIDLength = 500

// prepareRecordIDFields turns the fields of type RecordID into what they are stored as: a
// text of recordIDLength with an index of its own (a rename finds the references by it). Such
// a field is not a key, FlowField or FlowFilter; in a global table it is not updated by the
// rename of a company table's record (a RecordID does not say which company) — a warning.
func prepareRecordIDFields(def *TableDef) error {
	for i := range def.Table.Fields {
		f := &def.Table.Fields[i]
		if f.Type != "RecordID" {
			if f.OnOwnerDelete != "" {
				return fmt.Errorf("field %s: on_owner_delete is for RecordID fields", f.Name)
			}
			continue
		}
		if f.OnOwnerDelete != "" && f.OnOwnerDelete != "delete" {
			return fmt.Errorf("field %s: on_owner_delete must be delete, not %q", f.Name, f.OnOwnerDelete)
		}
		if f.PrimaryKey || f.FlowField || f.FlowFilter {
			return fmt.Errorf("field %s: a RecordID field cannot be a key field, FlowField or FlowFilter", f.Name)
		}
		if f.Length != 0 && f.Length != recordIDLength {
			return fmt.Errorf("field %s: a RecordID field has the length %d", f.Name, recordIDLength)
		}
		if f.DBName == "" {
			f.DBName = toSnakeCase(f.Name)
		}
		f.Type, f.Length, f.RecordID = "types.Text", recordIDLength, true
		if def.Table.Global {
			fmt.Printf("  ⚠ %s.%s: a RecordID field in a global table is not updated when a company table's record is renamed\n", def.Table.Name, f.Name)
		}
		indexed := false
		for _, k := range def.Table.Keys {
			if len(k.Fields) > 0 && k.Fields[0] == f.Name {
				indexed = true
			}
		}
		if !indexed {
			def.Table.Keys = append(def.Table.Keys, Key{Name: "recordid_" + f.Name, Fields: []string{f.Name}})
		}
	}
	return nil
}

// prepareTemplateData creates template data from table definition
func prepareTemplateData(def *TableDef) TemplateData {
	structName := toPascalCase(def.Table.Name)
	data := TemplateData{
		TableDef:     *def,
		StructName:   structName,
		PackageName:  tablePackageName(structName),
		GeneratedPkg: "gtables",
	}

	// Check which imports are needed and find first primary key
	for i := range def.Table.Fields {
		field := &def.Table.Fields[i]
		if field.Type == "time.Time" {
			data.HasTimeField = true
		}
		if field.Type == "types.Code" {
			data.HasCodeField = true
		}
		if field.Type == "types.Text" {
			data.HasTextField = true
		}
		if field.Type == "Option" {
			data.HasOptionField = true
		}
		if field.Type == "types.Decimal" {
			data.HasDecimalField = true
		}
		if field.Type == "types.Date" {
			data.HasDateField = true
		}
		if field.Type == "types.DateTime" {
			data.HasDateTimeField = true
		}
		if field.FlowField {
			data.HasFlowField = true
		}
		if field.Type == "[]byte" || field.Type == "BLOB" {
			data.HasBlobField = true
		}
		// an int field, or an option in the primary key (its key value is parsed): strconv
		if (field.Type == "int" || field.Type == "Option" && field.PrimaryKey) && !field.FlowField {
			data.HasIntField = true
		}
		if !field.FlowField && (field.Type == "int" || field.Type == "types.Decimal") {
			data.HasSumFields = true
		}
		if field.Encrypted {
			data.EncryptedFields = append(data.EncryptedFields, *field)
		}
		// Track first primary key field (for tables with composite keys)
		if field.PrimaryKey && data.FirstPrimaryKey == nil {
			data.FirstPrimaryKey = field
		}
	}

	// FlowFields with a single "field" flow filter can be calculated for many records
	// with one grouped query (CalcFieldsForRecords)
	dbNames := make(map[string]string, len(def.Table.Fields))
	for _, f := range def.Table.Fields {
		dbNames[f.Name] = f.DBName
	}
	for i := range def.Table.Fields {
		field := &def.Table.Fields[i]
		if !field.FlowField {
			continue
		}
		var keyFilters []FlowFilter
		for _, ff := range field.FlowFilters {
			if ff.Type == "field" {
				keyFilters = append(keyFilters, ff)
			}
		}
		if len(keyFilters) == 1 {
			field.BatchKeyField = keyFilters[0].Field
			field.BatchKeyValue = dbNames[keyFilters[0].Value]
			if field.BatchKeyValue == "" {
				field.BatchKeyValue = keyFilters[0].Value
			}
		}
	}
	data.TableDef = *def

	// SIFT keys of this table, and whether the sift package is needed
	fieldsByName := map[string]Field{}
	for _, f := range def.Table.Fields {
		fieldsByName[f.Name] = f
	}
	for _, k := range def.Table.Keys {
		if len(k.SumIndexFields) == 0 {
			continue
		}
		kd := SIFTKeyData{Name: k.Name}
		for _, name := range k.Fields {
			f := fieldsByName[name]
			kd.Fields = append(kd.Fields, SIFTColumn{Name: f.DBName, Kind: siftKind(f)})
		}
		for _, name := range k.SumIndexFields {
			f := fieldsByName[name]
			kd.Sums = append(kd.Sums, SIFTColumn{Name: f.DBName, Kind: siftKind(f)})
		}
		data.SIFTKeys = append(data.SIFTKeys, kd)
	}
	data.UsesSIFT = true // SyncKeys always calls sift.Sync (drops totals of removed keys)
	hasFieldFilter := false
	for _, f := range def.Table.Fields {
		if f.FlowField && (f.CalcFormula == "Sum" || f.CalcFormula == "Count") && !f.HasFieldFilter {
			data.HasFilterableFlowField = true
		}
		hasFieldFilter = hasFieldFilter || f.HasFieldFilter
	}
	data.UsesFlowFilter = len(def.FlowFilterFields) > 0 || data.HasFilterableFlowField || hasFieldFilter

	return data
}

// siftKind maps a field type to the sift package's column kind
func siftKind(f Field) string {
	switch f.Type {
	case "int", "int64", "Option":
		return "KindInt"
	case "bool":
		return "KindBool"
	case "types.Date":
		return "KindDate"
	case "types.DateTime", "time.Time":
		return "KindDateTime"
	case "types.Decimal", "float64":
		return "KindDecimal"
	default:
		return "KindText"
	}
}

// normalizedTableName compares table names written as registry names ("Payment_terms") and
// as display names ("Payment Terms")
func normalizedTableName(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), " ", "_"))
}

// resolveReferences records, for each table's primary key fields, the fields of other tables
// whose table_relation points to them (renaming a record updates those, Rename).
func resolveReferences[T any](items []T, defOf func(T) *TableDef) {
	byName := map[string]*TableDef{}
	for _, it := range items {
		d := defOf(it)
		byName[normalizedTableName(d.Table.Name)] = d
		d.References = nil
	}
	for _, it := range items {
		d := defOf(it)
		for _, f := range d.Table.Fields {
			if f.TableRelation == nil || f.FlowField {
				continue
			}
			if hasFieldFilter(f.TableRelation.Filters) {
				continue // a relation to part of a composite key: no rename cascade (yet)
			}
			for _, branch := range f.TableRelation.Branches() {
				if hasFieldFilter(branch.Filters) {
					continue
				}
				target, ok := byName[normalizedTableName(branch.Table)]
				if !ok {
					continue
				}
				condColumn := ""
				if branch.When.Field != "" {
					condColumn = dbNameOf(d, branch.When.Field)
				}
				for _, tf := range target.Table.Fields {
					if tf.PrimaryKey && (tf.Name == branch.Field || tf.DBName == branch.Field) {
						if target.References == nil {
							target.References = map[string][]Reference{}
						}
						target.References[tf.DBName] = append(target.References[tf.DBName], Reference{
							Table: d.Table.Name, Global: d.Table.Global, Column: f.DBName,
							CondColumn: condColumn, CondValue: branch.When.Equal,
							History: d.Table.Posted || d.Table.History,
						})
					}
				}
			}
		}
	}
}

// checkRefuseDelete: refuse_delete_when_used needs one key field (the references point to it)
func checkRefuseDelete(d *TableDef) error {
	switch d.Table.RefuseDeleteWhenUsed {
	case "":
		return nil
	case "all", "current":
	default:
		return fmt.Errorf("%s: refuse_delete_when_used must be all or current, not %q", d.Table.Name, d.Table.RefuseDeleteWhenUsed)
	}
	keyFields := 0
	for _, f := range d.Table.Fields {
		if f.PrimaryKey {
			keyFields++
		}
	}
	if keyFields != 1 {
		return fmt.Errorf("%s: refuse_delete_when_used needs a table with one primary key field", d.Table.Name)
	}
	return nil
}

// hasFieldFilter: a relation filter on another field of the record (WHERE x=FIELD(y)) — the
// relation points to part of a composite key. Constant filters (WHERE Account Type=CONST(Posting))
// still point to the whole key, so a rename cascades.
func hasFieldFilter(filters map[string]RelationFilter) bool {
	for _, f := range filters {
		if f.Field != "" {
			return true
		}
	}
	return false
}

// Highest field number: the base application uses its field series (application.yaml, 1–999),
// extension fields (merged in by extmerge, marked with app) the series of their app
const maxExtensionFieldNo = 99999

// numberRange and application are the parts of application.yaml tablegen checks against
// (the server reads the whole file: backend/foundation/apps)
type numberRange struct {
	From int `yaml:"from"`
	To   int `yaml:"to"`
}

type application struct {
	Application struct {
		Name         string `yaml:"name"`
		NumberSeries struct {
			Objects []numberRange `yaml:"objects"`
			Fields  []numberRange `yaml:"fields"`
		} `yaml:"number_series"`
		SystemTables []numberRange `yaml:"system_tables"`
	} `yaml:"application"`
}

func inRanges(ranges []numberRange, n int) bool {
	for _, r := range ranges {
		if n >= r.From && n <= r.To {
			return true
		}
	}
	return false
}

func loadApplication(path string) (*application, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var app application
	if err := yaml.Unmarshal(data, &app); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(app.Application.NumberSeries.Objects) == 0 || len(app.Application.NumberSeries.Fields) == 0 {
		return nil, fmt.Errorf("%s: number_series needs objects and fields", path)
	}
	return &app, nil
}

// validateNumberSeries checks a table of the base application against its application.yaml:
// the table number in its object series or system tables, every field (except those an
// extension added, marked with app) in its field series
func validateNumberSeries(def *TableDef, app *application) error {
	a := app.Application
	if def.Table.App != "" {
		return nil // a table of an extension app: extmerge checked it against the app's series
	}
	if !inRanges(a.NumberSeries.Objects, def.Table.ID) && !inRanges(a.SystemTables, def.Table.ID) {
		return fmt.Errorf("table number %d is outside the object series and system tables of %s", def.Table.ID, a.Name)
	}
	var outside []string
	for _, f := range def.Table.Fields {
		if f.App == "" && f.No > 0 && !inRanges(a.NumberSeries.Fields, f.No) {
			outside = append(outside, fmt.Sprintf("%s (%d)", f.Name, f.No))
		}
	}
	if len(outside) > 0 {
		return fmt.Errorf("fields outside the field series of %s: %s", a.Name, strings.Join(outside, ", "))
	}
	return nil
}

// validateFieldNumbers checks that every field (also FlowFields and FlowFilters) has a field
// number (field ID) in the allowed ranges, unique in the table.
func validateFieldNumbers(def *TableDef) error {
	var problems []string
	byNo := map[int]string{}
	for _, f := range def.Table.Fields {
		switch {
		case f.No == 0:
			problems = append(problems, fmt.Sprintf("field %s has no field number (no:)", f.Name))
		case f.No < 0 || f.No > maxExtensionFieldNo:
			problems = append(problems, fmt.Sprintf("field %s: number %d outside 1–%d", f.Name, f.No, maxExtensionFieldNo))
		case byNo[f.No] != "":
			problems = append(problems, fmt.Sprintf("fields %s and %s have the same number %d", byNo[f.No], f.Name, f.No))
		default:
			byNo[f.No] = f.Name
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("field numbers: %s", strings.Join(problems, "; "))
	}
	return nil
}

// validateDateFormulaFields checks that date formula fields (date_formula: true) are stored
// types.Code fields
func validateDateFormulaFields(def *TableDef) error {
	for _, f := range def.Table.Fields {
		if f.DateFormula && (f.Type != "types.Code" || f.FlowField || f.FlowFilter) {
			return fmt.Errorf("field %s: date_formula needs a stored types.Code field", f.Name)
		}
	}
	return nil
}

// splitFlowFilterFields moves FlowFilter fields out of Fields (they are not stored).
func splitFlowFilterFields(def *TableDef) {
	stored := def.Table.Fields[:0]
	for _, f := range def.Table.Fields {
		if f.FlowFilter {
			def.FlowFilterFields = append(def.FlowFilterFields, f)
		} else {
			stored = append(stored, f)
		}
	}
	def.Table.Fields = stored
}

// flowFilterKind maps a FlowFilter field's type to the flowfilter package kind
func flowFilterKind(f Field) (string, bool) {
	switch f.Type {
	case "types.Date":
		return "KindDate", true
	case "bool":
		return "KindBool", true
	case "int", "int64":
		return "KindInt", true
	case "types.Text":
		return "KindText", true
	case "types.Code":
		return "KindCode", true
	}
	return "", false
}

// validateCaptionClasses checks the shape of the fields' caption expressions (the areas are
// checked by i18n.CheckCaptionClass in the tests): "<area>,<arguments>", no quotes
func validateCaptionClasses(def *TableDef) error {
	for _, f := range append(append([]Field{}, def.Table.Fields...), def.FlowFilterFields...) {
		if f.CaptionClass == "" {
			continue
		}
		area, _, ok := strings.Cut(f.CaptionClass, ",")
		if !ok || area == "" || strings.ContainsAny(f.CaptionClass, "\"\\\n") {
			return fmt.Errorf("field %s: caption_class %q is not \"<area>,<arguments>\"", f.Name, f.CaptionClass)
		}
		if area == "1" && !strings.Contains(f.Name, "dimension") {
			return fmt.Errorf("field %s: a dimension caption class (1,…) on a field that is not a dimension field", f.Name)
		}
	}
	return nil
}

// markGlobalSources marks the FlowFields whose source table is global: they read it without
// the company prefix (a Lookup of Object read "<company>$Object", which does not exist)
func markGlobalSources(def *TableDef, byStruct map[string]*TableDef) {
	for i := range def.Table.Fields {
		f := &def.Table.Fields[i]
		if !f.FlowField {
			continue
		}
		source, ok := byStruct[toPascalCase(f.SourceTable)]
		if ok && source.Table.Global {
			f.SourceGlobal = true
		}
	}
}

// languageFlowFilters turns the flow filters of type "language" into constant filters whose
// value is the current user's language when the FlowField is calculated (i18n.SessionLanguageID:
// "EN-US", "NB-NO" … as a Code field holds it) — classic Object Caption, read in the language the
// client runs in
func languageFlowFilters(def *TableDef) {
	for i := range def.Table.Fields {
		for j := range def.Table.Fields[i].FlowFilters {
			ff := &def.Table.Fields[i].FlowFilters[j]
			if ff.Type == "language" {
				ff.Type = "const"
				ff.Value = ""
				ff.Language = true
			}
		}
	}
}

// validateFlowFilters checks FlowFilter field types and the "filter" flow filters of
// FlowFields (FlowFilter field of this table, stored field of the source table), and fills
// their derived struct field / kind.
func validateFlowFilters(def *TableDef, byStruct map[string]*TableDef) error {
	for _, f := range def.Table.Fields {
		if f.FlowField && f.CalcFormula == "Lookup" && f.Type != "types.Text" && f.Type != "types.Code" {
			return fmt.Errorf("Lookup FlowField %s must be types.Text or types.Code, not %s", f.Name, f.Type)
		}
		if f.ReverseSign && !(f.FlowField && f.CalcFormula == "Sum") {
			return fmt.Errorf("field %s: reverse_sign is only for Sum FlowFields", f.Name)
		}
		if f.FlowField && f.CalcFormula == "Exist" && f.Type != "bool" {
			return fmt.Errorf("field %s: an Exist FlowField is a bool, not %s", f.Name, f.Type)
		}
	}
	filters := map[string]Field{}
	for _, f := range def.FlowFilterFields {
		if _, ok := flowFilterKind(f); !ok {
			return fmt.Errorf("FlowFilter field %q has type %s; supported: types.Date, bool, int, types.Text, types.Code", f.Name, f.Type)
		}
		filters[f.Name] = f
	}
	for i := range def.Table.Fields {
		f := &def.Table.Fields[i]
		if !f.FlowField {
			continue
		}
		for j := range f.FlowFilters {
			ff := &f.FlowFilters[j]
			if ff.Type == "field" {
				for _, own := range def.Table.Fields {
					if own.Name == ff.Value && !own.FlowField && !own.FlowFilter {
						ff.ValueColumn = own.DBName
					}
				}
				if ff.ValueColumn == "" {
					return fmt.Errorf("FlowField %s: flow filter on %s uses %q, which is not a stored field of %s", f.Name, ff.Field, ff.Value, def.Table.Name)
				}
			}
			if ff.Type == "field_filter" {
				var own *Field
				for k := range def.Table.Fields {
					if def.Table.Fields[k].Name == ff.Value && !def.Table.Fields[k].FlowField {
						own = &def.Table.Fields[k]
					}
				}
				if own == nil || (own.Type != "types.Text" && own.Type != "types.Code") {
					return fmt.Errorf("FlowField %s: field_filter on %s uses %q, which is not a stored Text/Code field of %s", f.Name, ff.Field, ff.Value, def.Table.Name)
				}
				kind := "KindCode"
				if source, ok := byStruct[toPascalCase(f.SourceTable)]; ok {
					for _, sf := range source.Table.Fields {
						if sf.Name == ff.Field {
							if k, ok := flowFilterKind(sf); ok {
								kind = k
							}
						}
					}
				}
				found := false
				for k := range f.FlowFilters {
					if f.FlowFilters[k].Type == "field" && f.FlowFilters[k].Field == ff.Field {
						f.FlowFilters[k].OverrideField = upperFirst(own.Name)
						f.FlowFilters[k].OverrideKind = kind
						found = true
					}
				}
				if !found {
					return fmt.Errorf("FlowField %s: field_filter on %s needs a flow filter of type field on the same field", f.Name, ff.Field)
				}
				f.HasFieldFilter = true
				f.FieldFilterColumn = own.DBName
				continue
			}
			if ff.UpperLimit && ff.Type != "filter" {
				return fmt.Errorf("FlowField %s: upper_limit on %s needs a flow filter of type filter", f.Name, ff.Field)
			}
			if ff.Type != "filter" {
				continue
			}
			filter, ok := filters[ff.Value]
			if !ok {
				return fmt.Errorf("FlowField %s: flow filter on %s uses %q, which is not a FlowFilter field of %s", f.Name, ff.Field, ff.Value, def.Table.Name)
			}
			if source, ok := byStruct[toPascalCase(f.SourceTable)]; ok {
				found := false
				for _, sf := range source.Table.Fields {
					if sf.Name == ff.Field && !sf.FlowField {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("FlowField %s: %q is not a stored field of %s", f.Name, ff.Field, source.Table.Name)
				}
			}
			ff.FilterField = upperFirst(filter.Name)
			ff.Kind, _ = flowFilterKind(filter)
		}
	}
	return nil
}

// encryptedLength is the stored length of a secret of n bytes: "enc:v1:" + base64 without
// padding of nonce (12) + secret + GCM tag (16). Must match secrets.EncryptedLength.
func encryptedLength(n int) int {
	return len("enc:v1:") + (4*(12+n+16)+2)/3
}

// maxEncryptedPlain is the longest secret (bytes) whose encrypted form fits a column of
// the given length
func maxEncryptedPlain(length int) int {
	n := 0
	for encryptedLength(n+1) <= length {
		n++
	}
	return n
}

// validateSensitiveFields checks that sensitive and masked fields are plain stored fields
// (not a key, FlowField or FlowFilter; masked ones Text/Code) and that no table relation
// or FlowField shows one of another table — the dropdown rows and the FlowField's value would
// send it to the client.
func validateSensitiveFields(def *TableDef, byStruct map[string]*TableDef) error {
	for _, f := range def.Table.Fields {
		if f.Sensitive && (f.PrimaryKey || f.FlowField || f.FlowFilter) {
			return fmt.Errorf("sensitive field %q cannot be a primary key, FlowField or FlowFilter", f.Name)
		}
		if f.Masked && (f.PrimaryKey || f.FlowField || f.FlowFilter || f.Sensitive) {
			return fmt.Errorf("masked field %q cannot be a primary key, FlowField, FlowFilter or sensitive", f.Name)
		}
		if f.Masked && f.Type != "types.Text" && f.Type != "types.Code" {
			return fmt.Errorf("masked field %q must be types.Text or types.Code, not %s", f.Name, f.Type)
		}
		if f.Encrypted && (!f.Masked || f.Type != "types.Text") {
			return fmt.Errorf("encrypted field %q must be masked and types.Text (an encrypted value is never sent by the API)", f.Name)
		}
		if f.Encrypted && maxEncryptedPlain(f.Length) < 16 {
			return fmt.Errorf("encrypted field %q: length %d is too short for an encrypted value (at least %d)", f.Name, f.Length, encryptedLength(16))
		}
	}
	for _, f := range def.Table.Fields {
		source, ok := byStruct[toPascalCase(f.SourceTable)]
		if !f.FlowField || !ok {
			continue
		}
		read := []string{f.SourceField}
		for _, ff := range f.FlowFilters {
			read = append(read, ff.Field)
		}
		for _, sf := range source.Table.Fields {
			if (sf.Sensitive || sf.Masked) && (slices.Contains(read, sf.Name) || slices.Contains(read, sf.DBName)) {
				return fmt.Errorf("FlowField %s reads the secret (sensitive/masked) field %s.%s", f.Name, source.Table.Name, sf.Name)
			}
		}
	}
	for _, f := range def.Table.Fields {
		if f.TableRelation == nil {
			continue
		}
		for _, branch := range f.TableRelation.Branches() {
			rel := branch.TableRelation
			related, ok := byStruct[toPascalCase(rel.Table)]
			if !ok {
				continue
			}
			shown := []string{rel.Field, rel.DisplayField}
			for _, col := range rel.LookupColumns {
				shown = append(shown, col.Source, col.Search)
			}
			for column := range rel.Filters {
				shown = append(shown, column) // a filter on a secret reveals it piece by piece
			}
			for _, rf := range related.Table.Fields {
				if !rf.Sensitive && !rf.Masked {
					continue
				}
				for _, name := range shown {
					if name == rf.Name {
						return fmt.Errorf("table relation of %s shows secret (sensitive/masked) field %s.%s", f.Name, related.Table.Name, rf.Name)
					}
				}
			}
		}
	}
	return nil
}

// validateSIFTKeys checks keys with sum_index_fields: key and sum fields must be stored
// fields of the table, sum fields numeric.
func validateSIFTKeys(def *TableDef) error {
	fields := map[string]Field{}
	for _, f := range def.Table.Fields {
		fields[f.Name] = f
	}
	for _, k := range def.Table.Keys {
		if len(k.SumIndexFields) == 0 {
			continue
		}
		for _, name := range k.Fields {
			f, ok := fields[name]
			if !ok || f.FlowField {
				return fmt.Errorf("key %s: field %q is not a stored field of %s", k.Name, name, def.Table.Name)
			}
		}
		for _, name := range k.SumIndexFields {
			f, ok := fields[name]
			if !ok || f.FlowField {
				return fmt.Errorf("key %s: sum index field %q is not a stored field of %s", k.Name, name, def.Table.Name)
			}
			switch f.Type {
			case "types.Decimal", "int", "int64", "float64":
			default:
				return fmt.Errorf("key %s: sum index field %q has type %s; only numbers can be summed", k.Name, name, f.Type)
			}
		}
	}
	return nil
}

// envSIFTWarnings: "false" counts the SIFT notes of resolveFlowFieldSIFT instead of printing
// them (set by docker-compose.dev.yml for the app builder)
const envSIFTWarnings = "TABLEGEN_SIFT_WARNINGS"

// siftNotesHidden: the SIFT notes not printed
var siftNotesHidden int

// siftNote prints a SIFT note, or counts it when the notes are switched off
func siftNote(format string, args ...any) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(envSIFTWarnings)), "false") {
		siftNotesHidden++
		return
	}
	fmt.Printf(format, args...)
}

// resolveFlowFieldSIFT picks, for each Sum/Count FlowField, a SIFT key on its source table
// whose fields contain every flow filter field and (Sum) whose sum index fields contain
// the summed field — the key with the fewest fields. Without one the FlowField sums the
// entries; when the source table has SIFT keys that is reported, as it is likely a
// removed sum index field — one line per FlowField, or only counted (siftNotes) when
// TABLEGEN_SIFT_WARNINGS is "false" (the development container's builder: the lines are
// about the base and fill an app developer's build log).
func resolveFlowFieldSIFT(def *TableDef, byStruct map[string]*TableDef) {
	for i := range def.Table.Fields {
		f := &def.Table.Fields[i]
		f.SIFTKey, f.SIFTKeyFiltered, f.FilterRefs = "", "", nil
		for _, ff := range f.FlowFilters {
			if ff.Type == "filter" {
				f.FilterRefs = append(f.FilterRefs, ff)
			}
		}
		if !f.FlowField || (f.CalcFormula != "Sum" && f.CalcFormula != "Count" && f.CalcFormula != "Exist") {
			continue
		}
		source, ok := byStruct[toPascalCase(f.SourceTable)]
		if !ok {
			continue
		}
		// Without FlowFilters set: the fixed (const/field) filters; with: all filter fields
		var fixed, all []string
		for _, ff := range f.FlowFilters {
			all = append(all, ff.Field)
			if ff.Type != "filter" {
				fixed = append(fixed, ff.Field)
			}
		}
		var hasSIFT bool
		f.SIFTKey, hasSIFT = pickSIFTKey(source, f, fixed)
		if f.SIFTKey == "" && hasSIFT {
			siftNote("⚠ %s.%s: no SIFT key of %s covers it, sums the entries\n", def.Table.Name, f.Name, source.Table.Name)
		}
		if len(f.FilterRefs) > 0 {
			f.SIFTKeyFiltered, _ = pickSIFTKey(source, f, all)
			if f.SIFTKeyFiltered == "" && hasSIFT {
				siftNote("⚠ %s.%s: no SIFT key of %s covers it with its FlowFilters, sums the entries when one is set\n", def.Table.Name, f.Name, source.Table.Name)
			}
		}
	}
}

// pickSIFTKey returns the SIFT key of source with the fewest fields that contains all
// filterFields and (Sum) sums f's source field; hasSIFT reports whether source has any.
func pickSIFTKey(source *TableDef, f *Field, filterFields []string) (best string, hasSIFT bool) {
	bestLen := 0
	for _, k := range source.Table.Keys {
		if len(k.SumIndexFields) == 0 {
			continue
		}
		hasSIFT = true
		if f.CalcFormula == "Sum" && !slices.Contains(k.SumIndexFields, f.SourceField) {
			continue
		}
		covers := true
		for _, field := range filterFields {
			if !slices.Contains(k.Fields, field) {
				covers = false
				break
			}
		}
		if covers && (best == "" || len(k.Fields) < bestLen) {
			best, bestLen = k.Name, len(k.Fields)
		}
	}
	return best, hasSIFT
}

// rangeCheck is the Go call checking a field's range (validation: min/max): decimals compare
// as decimals; one bound may be missing
func rangeCheck(structName string, f Field) (string, error) {
	bound := func(v interface{}) (string, error) {
		if v == nil {
			return "", nil
		}
		return boundText(f, v)
	}
	min, err := bound(f.Validation.Min)
	if err != nil {
		return "", err
	}
	max, err := bound(f.Validation.Max)
	if err != nil {
		return "", err
	}
	target := fmt.Sprintf("%sTableName, %q, t.%s", structName, f.Name, upperFirst(f.Name))
	switch {
	case f.Type == "types.Decimal":
		return fmt.Sprintf("tables.CheckDecimalRange(%s, %q, %q)", target, min, max), nil
	case min != "" && max != "":
		return fmt.Sprintf("tables.CheckRange(%s, %s, %s)", target, min, max), nil
	case min != "":
		return fmt.Sprintf("tables.CheckMin(%s, %s)", target, min), nil
	default:
		return fmt.Sprintf("tables.CheckMax(%s, %s)", target, max), nil
	}
}

// boundText is a bound of a field's range as text: a whole number for a whole-number field,
// else a number
func boundText(f Field, v interface{}) (string, error) {
	text := defaultText(v)
	_, err := literal(f.Type, v)
	if err != nil || !numberPattern.MatchString(text) {
		return "", fmt.Errorf("field %s: validation bound %q is not a number the field can hold", f.Name, text)
	}
	return text, nil
}

// sqlRangeCheck is the SQL CHECK of a whole-number field with both bounds (decimals are
// checked in Go only: SQLite stores them as text, where "5" <= "100" is false)
func sqlRangeCheck(f Field) (string, error) {
	if f.Validation == nil || f.Validation.Min == nil || f.Validation.Max == nil || f.Type == "types.Decimal" {
		return "", nil
	}
	min, err := boundText(f, f.Validation.Min)
	if err != nil {
		return "", err
	}
	max, err := boundText(f, f.Validation.Max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(" CHECK (%s >= %s AND %s <= %s)", f.DBName, min, f.DBName, max), nil
}

// The patterns the names of a definition follow. They are pasted into Go code and SQL, and the
// definitions of an extension app are not read by the app audit: a name is a name, never code
// (S64).
var (
	tableNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*([ _][A-Za-z0-9]+)*$`)
	fieldNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	keyNamePattern   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	appIDPattern     = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

// maxNameLength: PostgreSQL's limit of a column name
const maxNameLength = 63

// fieldTypes are the types a field can have (a RecordID is a types.Text by now)
var fieldTypes = []string{"bool", "int", "int64", "float64", "string", "time.Time", "Option", "[]byte", "BLOB",
	"types.Code", "types.Text", "types.Date", "types.DateTime", "types.Decimal"}

// flowFormulas and flowFilterTypes are what a FlowField can calculate and filter with
var (
	flowFormulas    = []string{"Sum", "Count", "Lookup", "Exist"}
	flowFilterTypes = []string{"const", "field", "filter", "field_filter", "language"}
)

// validateValues checks every value of a definition on its own: names follow their pattern,
// types and formulas are the ones there are, defaults are values of the field's type, and no
// text has a character that ends a Go or SQL text
func validateValues(def *TableDef) error {
	if err := checkTexts(reflect.ValueOf(def.Table), "table"); err != nil {
		return err
	}
	if !tableNamePattern.MatchString(def.Table.Name) || len(def.Table.Name) > maxNameLength {
		return fmt.Errorf("table name %q: letters, digits, spaces and _ only, starting with a letter", def.Table.Name)
	}
	if def.Table.APIName != "" && (!tableNamePattern.MatchString(def.Table.APIName) || len(def.Table.APIName) > maxNameLength) {
		return fmt.Errorf("api_name %q: letters, digits, spaces and _ only, starting with a letter", def.Table.APIName)
	}
	if def.Table.App != "" && !appIDPattern.MatchString(def.Table.App) {
		return fmt.Errorf("app %q is not an app id", def.Table.App)
	}
	columns := map[string]string{}
	for _, f := range def.Table.Fields {
		if err := validateFieldValues(f); err != nil {
			return err
		}
		for _, name := range slices.Compact([]string{f.Name, f.DBName}) {
			if other, used := columns[name]; used {
				return fmt.Errorf("fields %s and %s: the name %s is used twice", other, f.Name, name)
			}
			columns[name] = f.Name
		}
	}
	keys := map[string]bool{}
	for _, k := range def.Table.Keys {
		if !keyNamePattern.MatchString(k.Name) || len(k.Name) > maxNameLength {
			return fmt.Errorf("key name %q: letters, digits and _ only, starting with a letter", k.Name)
		}
		if keys[strings.ToLower(k.Name)] {
			return fmt.Errorf("two keys are named %s", k.Name)
		}
		keys[strings.ToLower(k.Name)] = true
		if len(k.Fields) == 0 {
			return fmt.Errorf("key %s has no fields", k.Name)
		}
		for _, name := range k.Fields {
			if !isStoredField(def, name) {
				return fmt.Errorf("key %s: %q is not a stored field of %s", k.Name, name, def.Table.Name)
			}
		}
	}
	return nil
}

// validateFieldValues checks the values of one field (validateValues)
func validateFieldValues(f Field) error {
	for what, name := range map[string]string{"name": f.Name, "db_name": f.DBName} {
		if !fieldNamePattern.MatchString(name) || len(name) > maxNameLength {
			return fmt.Errorf("field %s %q: lower case letters, digits and _ only, starting with a letter", what, name)
		}
	}
	if f.App != "" && !appIDPattern.MatchString(f.App) {
		return fmt.Errorf("field %s: app %q is not an app id", f.Name, f.App)
	}
	if !slices.Contains(fieldTypes, f.Type) {
		return fmt.Errorf("field %s: there is no field type %q", f.Name, f.Type)
	}
	if f.Length < 0 || f.Precision < 0 || f.Scale < 0 {
		return fmt.Errorf("field %s: length, precision and scale are not below 0", f.Name)
	}
	if f.Default != nil {
		if _, err := literal(f.Type, f.Default); err != nil {
			return fmt.Errorf("field %s: default: %w", f.Name, err)
		}
	}
	if f.FlowField {
		if !slices.Contains(flowFormulas, f.CalcFormula) {
			return fmt.Errorf("FlowField %s: calc_formula must be one of %s, not %q", f.Name, strings.Join(flowFormulas, ", "), f.CalcFormula)
		}
		for _, ff := range f.FlowFilters {
			if !slices.Contains(flowFilterTypes, ff.Type) {
				return fmt.Errorf("FlowField %s: a flow filter's type must be one of %s, not %q", f.Name, strings.Join(flowFilterTypes, ", "), ff.Type)
			}
		}
	}
	if f.TableRelation == nil {
		return nil
	}
	for _, branch := range f.TableRelation.Branches() {
		if err := validateRelationValues(f, branch.TableRelation); err != nil {
			return err
		}
	}
	return nil
}

// validateRelationValues checks the names a table relation gives
func validateRelationValues(f Field, rel TableRelation) error {
	if !tableNamePattern.MatchString(rel.Table) {
		return fmt.Errorf("field %s: table_relation to %q, which is not a table name", f.Name, rel.Table)
	}
	names := []string{rel.Field, rel.DisplayField}
	for _, col := range rel.LookupColumns {
		if col.Source == "" {
			return fmt.Errorf("field %s: a lookup column of its table_relation has no source", f.Name)
		}
		names = append(names, col.Source, col.Search)
	}
	for column, filter := range rel.Filters {
		names = append(names, column, filter.Field)
		switch filter.Const.(type) {
		case nil, string, int, bool, float64:
		default:
			return fmt.Errorf("field %s: the table_relation's filter on %s needs a single value", f.Name, column)
		}
	}
	for _, name := range names {
		if name != "" && !fieldNamePattern.MatchString(name) {
			return fmt.Errorf("field %s: %q in its table_relation is not a field name", f.Name, name)
		}
	}
	return nil
}

// checkTexts refuses a text anywhere in a definition that holds a control character (a line
// break), a double quote, a backslash or a backquote: none of them has a place in what the
// generated code is made from, and each could end a text there
func checkTexts(v reflect.Value, path string) error {
	switch v.Kind() {
	case reflect.String:
		for _, r := range v.String() {
			if r == '"' || r == '\\' || r == '`' || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
				return fmt.Errorf("%s: the character %q is not allowed in %q", path, r, v.String())
			}
		}
	case reflect.Interface, reflect.Pointer:
		if !v.IsNil() {
			return checkTexts(v.Elem(), path)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := checkTexts(v.Index(i), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if err := checkTexts(key, path); err != nil {
				return err
			}
			if err := checkTexts(v.MapIndex(key), fmt.Sprintf("%s.%v", path, key)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			if err := checkTexts(v.Field(i), strings.TrimSuffix(path+"."+name, ".")); err != nil {
				return err
			}
		}
	}
	return nil
}

// isStoredField: name is a stored field (a column) of the table
func isStoredField(def *TableDef, name string) bool {
	_, ok := storedField(def, name)
	return ok
}

func storedField(def *TableDef, name string) (Field, bool) {
	for _, f := range def.Table.Fields {
		if f.DBName == name && !f.FlowField && !f.FlowFilter {
			return f, true
		}
	}
	return Field{}, false
}

// validateTableNames: a table's name and api_name are no other table's (names collects them)
func validateTableNames(def *TableDef, names map[string]string) error {
	own := []string{normalizedTableName(def.Table.Name)}
	if def.Table.APIName != "" && normalizedTableName(def.Table.APIName) != own[0] {
		own = append(own, normalizedTableName(def.Table.APIName))
	}
	for _, name := range own {
		if other, used := names[name]; used {
			return fmt.Errorf("the table name %s is used by %s already", name, other)
		}
		names[name] = def.Table.Name
	}
	return nil
}

// validateFieldReferences checks what FlowFields read: the source table exists, the source field
// and the fields filtered on are stored fields of it, and a constant is a value of its field
func validateFieldReferences(def *TableDef, byStruct map[string]*TableDef) error {
	for i := range def.Table.Fields {
		f := &def.Table.Fields[i]
		if !f.FlowField {
			continue
		}
		source, ok := byStruct[toPascalCase(f.SourceTable)]
		if !ok {
			return fmt.Errorf("FlowField %s: there is no source table %q", f.Name, f.SourceTable)
		}
		needsField := f.CalcFormula == "Sum" || f.CalcFormula == "Lookup"
		if (needsField || f.SourceField != "") && !isStoredField(source, f.SourceField) {
			return fmt.Errorf("FlowField %s: the source field %q is not a stored field of %s", f.Name, f.SourceField, source.Table.Name)
		}
		for j := range f.FlowFilters {
			ff := &f.FlowFilters[j]
			sf, ok := storedField(source, ff.Field)
			if !ok {
				return fmt.Errorf("FlowField %s: the flow filter's field %q is not a stored field of %s", f.Name, ff.Field, source.Table.Name)
			}
			if ff.Type != "const" || ff.Language {
				continue
			}
			switch sf.Type {
			case "types.Code", "types.Text", "string":
				ff.TextConst = true
			default:
				if _, err := literal(sf.Type, ff.Value); err != nil {
					return fmt.Errorf("FlowField %s: flow filter on %s: %w", f.Name, ff.Field, err)
				}
			}
		}
	}
	return nil
}

// validateFieldProperties checks the field properties of the classic table: validation
// (ranges) on numbers only, decimal_places "min:max" on decimals, editable: false not on the
// primary key, data_caption_fields naming stored fields
func validateFieldProperties(def *TableDef) error {
	byName := map[string]Field{}
	for _, f := range def.Table.Fields {
		byName[f.Name] = f
		if v := f.Validation; v != nil {
			if v.Min == nil && v.Max == nil {
				return fmt.Errorf("field %s: validation needs min, max or both", f.Name)
			}
			switch f.Type {
			case "int", "int64", "float64", "types.Decimal":
			default:
				return fmt.Errorf("field %s: validation (min/max) is for numbers, not %s", f.Name, f.Type)
			}
			for _, bound := range []interface{}{v.Min, v.Max} {
				if bound == nil {
					continue
				}
				if _, err := boundText(f, bound); err != nil {
					return err
				}
			}
			if v.Min != nil && v.Max != nil {
				lo, err1 := strconv.ParseFloat(defaultText(v.Min), 64)
				hi, err2 := strconv.ParseFloat(defaultText(v.Max), 64)
				if err1 != nil || err2 != nil || lo > hi {
					return fmt.Errorf("field %s: validation min %v / max %v", f.Name, v.Min, v.Max)
				}
			}
		}
		switch {
		case f.Content != "" && f.Type != "[]byte":
			return fmt.Errorf("field %s: content is for BLOB fields ([]byte)", f.Name)
		case f.Content != "" && f.Content != "picture" && f.Content != "any":
			return fmt.Errorf("field %s: content must be picture or any, not %q", f.Name, f.Content)
		case f.MaxSize != 0 && (f.Content != "any" || f.MaxSize < 0):
			return fmt.Errorf("field %s: max_size (bytes, above 0) needs content: any", f.Name)
		}
		if f.DecimalPlaces != "" {
			lo, hi, ok := strings.Cut(f.DecimalPlaces, ":")
			a, err1 := strconv.Atoi(lo)
			b, err2 := strconv.Atoi(hi)
			if f.Type != "types.Decimal" || !ok || err1 != nil || err2 != nil || a < 0 || a > b {
				return fmt.Errorf("field %s: decimal_places %q needs a decimal field and \"min:max\" (e.g. \"2:5\")", f.Name, f.DecimalPlaces)
			}
		}
	}
	for _, name := range def.Table.DataCaptionFields {
		if f, ok := byName[name]; !ok || f.FlowField {
			return fmt.Errorf("data_caption_fields: %q is not a stored field", name)
		}
	}
	return nil
}

// dbNameOf is the column of a field of a table (its db_name, else its name)
func dbNameOf(def *TableDef, name string) string {
	for _, f := range def.Table.Fields {
		if f.Name == name {
			if f.DBName != "" {
				return f.DBName
			}
			return f.Name
		}
	}
	return name
}

// validateRelationConditions checks conditional table relations: each condition names an
// option or integer field of the table, a value, and a related table and field; no two
// conditions share a value
func validateRelationConditions(def *TableDef) error {
	byName := map[string]Field{}
	for _, f := range def.Table.Fields {
		byName[f.Name] = f
	}
	for _, f := range def.Table.Fields {
		if f.TableRelation == nil || len(f.TableRelation.Conditions) == 0 {
			continue
		}
		if f.TableRelation.Table != "" {
			return fmt.Errorf("field %s: table_relation has conditions and a table — the table goes into each condition", f.Name)
		}
		seen := map[int]bool{}
		for _, c := range f.TableRelation.Conditions {
			cf, ok := byName[c.When.Field]
			if !ok || cf.FlowField || cf.FlowFilter || (cf.Type != "Option" && cf.Type != "int") {
				return fmt.Errorf("field %s: relation condition on %q, which is not an option or integer field of the table", f.Name, c.When.Field)
			}
			if c.Table == "" || c.Field == "" {
				return fmt.Errorf("field %s: relation condition %s = %d needs a table and a field", f.Name, c.When.Field, c.When.Equal)
			}
			if seen[c.When.Equal] {
				return fmt.Errorf("field %s: two relation conditions for %s = %d", f.Name, c.When.Field, c.When.Equal)
			}
			seen[c.When.Equal] = true
		}
	}
	return nil
}

// defaultText is a YAML default as text: decimals without exponent (0.00001, not 1e-05)
func defaultText(v interface{}) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	}
	return fmt.Sprint(v)
}

// constText is a relation filter's constant as text ("" none)
func constText(v interface{}) string {
	if v == nil {
		return ""
	}
	return defaultText(v)
}

// numberPattern: a number as it is written into Go code and SQL
var numberPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// literal is a definition's value for a field of the type as Go code, read by the type: a value
// that is none is an error, so no text of a definition ever becomes code (S64). Dates, pictures
// … take no value in a definition.
func literal(fieldType string, v interface{}) (string, error) {
	text := defaultText(v)
	switch fieldType {
	case "types.Decimal":
		if numberPattern.MatchString(text) {
			return fmt.Sprintf("types.MustDecimal(%q)", text), nil
		}
	case "types.Text":
		return fmt.Sprintf("types.NewText(%q)", text), nil
	case "types.Code":
		return fmt.Sprintf("types.NewCode(%q)", text), nil
	case "string":
		return strconv.Quote(text), nil
	case "int", "int64", "Option":
		n, err := strconv.ParseInt(text, 10, 64)
		if err == nil {
			return strconv.FormatInt(n, 10), nil
		}
	case "float64":
		if numberPattern.MatchString(text) {
			return text, nil
		}
	case "bool":
		if text == "true" || text == "false" {
			return text, nil
		}
	}
	return "", fmt.Errorf("%q is not a value for a field of type %s", text, fieldType)
}

// goDefault is the Go expression of a field's YAML default (the classic InitValue):
// decimals, text and code values need their types' constructors
func goDefault(f Field) (string, error) {
	return literal(f.Type, f.Default)
}

// sqlDefault is the SQL DEFAULT value of a field's YAML default: text and codes quoted, the
// others checked against their type
func sqlDefault(f Field) (string, error) {
	switch f.Type {
	case "types.Text", "types.Code", "string":
		return "'" + strings.ReplaceAll(defaultText(f.Default), "'", "''") + "'", nil
	}
	if _, err := literal(f.Type, f.Default); err != nil {
		return "", err
	}
	return defaultText(f.Default), nil
}

// constLiteral is a constant flow filter's value as Go code: a text for a text or code field,
// else a whole number, true or false
func constLiteral(ff FlowFilter) (string, error) {
	if ff.TextConst {
		return strconv.Quote(ff.Value), nil
	}
	if ff.Value == "true" || ff.Value == "false" {
		return ff.Value, nil
	}
	if !numberPattern.MatchString(ff.Value) {
		return "", fmt.Errorf("flow filter on %s: %q is not a number, true or false", ff.Field, ff.Value)
	}
	return ff.Value, nil
}

// fileExists checks if a file exists
func fileExists(filename string) bool {
	_, err := os.Stat(filename)
	return !os.IsNotExist(err)
}

// genJob is one table's generated file
type genJob struct {
	file   string // the file written
	source string // the definition it comes from (errors name it)
	data   TemplateData
	src    []byte // the code written (tables_gen.go repeats its exported names)
}

// generateAll writes the tables' files with workers in parallel; the first error (in table
// order) is returned
func generateAll(jobs []genJob, workers int) error {
	if workers < 1 {
		workers = 1
	}
	errs := make([]error, len(jobs))
	next := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				src, err := renderFile("gen", boilerplateTemplate, jobs[i].data)
				if err == nil {
					jobs[i].src = src
					err = writeIfChanged(jobs[i].file, src)
				}
				errs[i] = err
			}
		}()
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			return fmt.Errorf("%s: %w", jobs[i].source, err)
		}
	}
	return nil
}

// parsedTemplates: each template parsed once (a parsed template executes concurrently)
var parsedTemplates sync.Map

func parsedTemplate(name, text string) (*template.Template, error) {
	key := name + "\x00" + text
	if t, ok := parsedTemplates.Load(key); ok {
		return t.(*template.Template), nil
	}
	t, err := template.New(name).Funcs(templateFuncs()).Parse(text)
	if err != nil {
		return nil, err
	}
	parsedTemplates.Store(key, t)
	return t, nil
}

// generateFile writes a template's output to filename, formatted as gofmt does (only when
// it changed)
func generateFile(filename, name, text string, data any) error {
	src, err := renderFile(name, text, data)
	if err != nil {
		return err
	}
	return writeIfChanged(filename, src)
}

// renderFile: a template's output, formatted as gofmt does
func renderFile(name, text string, data any) ([]byte, error) {
	tmpl, err := parsedTemplate(name, text)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	src, err := formatWithoutUnusedImports(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format: %w", err)
	}
	return src, nil
}

// formatWithoutUnusedImports removes the imports the generated code does not use (a package
// is used when a selector names it), so the templates need no condition per import, and
// formats the code: parsed and printed once (format.Node formats as format.Source does —
// parsing and printing each file twice was most of the generator's time)
func formatWithoutUnusedImports(src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if se, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := se.X.(*ast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT {
			continue
		}
		specs := gd.Specs[:0]
		for _, spec := range gd.Specs {
			imp := spec.(*ast.ImportSpec)
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, err
			}
			name := path[strings.LastIndex(path, "/")+1:]
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || name == "." || used[name] {
				specs = append(specs, spec)
			}
		}
		gd.Specs = specs
	}
	var out bytes.Buffer
	if err := format.Node(&out, fset, file); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// getTableNameExpr returns the Go code expression for getting the table name
// For global tables: just the table name constant
// For company tables: company prefix + table name
func getTableNameExpr(isGlobal bool, structName, companyVar string) string {
	if isGlobal {
		return fmt.Sprintf("%sTableName", structName)
	}
	return fmt.Sprintf(`fmt.Sprintf("%%s$%%s", %s, %sTableName)`, companyVar, structName)
}

// templateFuncs returns template helper functions
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"upperFirst": upperFirst,
		// keyArg: the SQL argument of a field's value — a primary key date goes through
		// types.KeyDate (a blank key date is stored as types.BlankKeyDate, never NULL)
		"keyArg": func(f Field, expr string) string {
			if f.PrimaryKey && f.Type == "types.Date" {
				return "types.KeyDate(" + expr + ")"
			}
			return expr
		},
		"fieldKind":     fieldKind,
		"keyArgsFrom":   keyArgsFrom,
		"fieldInfoType": fieldInfoType,
		"lowerFirst":    lowerFirst,
		// sourceTableName: a FlowField's source table name as a literal (each table is a
		// package of its own: no table package refers to another)
		"sourceTableName": sourceTableName,
		"sqlType":         getSQLType,
		"goDefault":       goDefault,
		"constLiteral":    constLiteral,
		"quote":           strconv.Quote,
		"constText":       constText,
		"rangeCheck":      rangeCheck,
		// appChecked: a field an extension app added that has field checks — they run only while
		// the app is enabled
		"appChecked": func(f Field) bool {
			text := f.Type == "types.Code" || f.Type == "types.Text" || f.Type == "string"
			return f.App != "" && !f.FlowField && !f.Encrypted &&
				((f.Required && text) || (f.Length > 0 && text) || f.DateFormula || f.Validation != nil)
		},
		"sqlRangeCheck":  sqlRangeCheck,
		"readOnly":       func(f Field) bool { return f.Editable != nil && !*f.Editable },
		"postedEditable": func(f Field) bool { return f.Editable != nil && *f.Editable && !f.FlowField },
		"dbFieldName": func(fields []Field, name string) string {
			for _, f := range fields {
				if f.Name == name {
					if f.DBName != "" {
						return f.DBName
					}
					return f.Name
				}
			}
			return name
		},
		"sqlDefault":         sqlDefault,
		"postgresSqlType":    getPostgresSQLType,
		"tableName":          getTableNameExpr,
		"isLast":             isLast,
		"isLastPK":           isLastPK,
		"isLastDBField":      isLastDBField,
		"hasSuffix":          strings.HasSuffix,
		"join":               strings.Join,
		"sub":                func(a, b int) int { return a - b },
		"sanitizeIdentifier": sanitizeIdentifier,
		// optionIdent: the constant name of option i; a name an earlier option already has
		// gets the option's number ("Qty. Disc. + …" and "Qty. Disc. * …")
		"optionIdent": func(options []string, i int) string {
			name := sanitizeIdentifier(options[i])
			for j := 0; j < i; j++ {
				if sanitizeIdentifier(options[j]) == name {
					return fmt.Sprintf("%s%d", name, i)
				}
			}
			return name
		},
		// fieldGoType: the Go type of a field (an option field has its own named type)
		"fieldGoType": func(structName string, f Field) string {
			if f.Type == "Option" {
				return structName + upperFirst(f.Name)
			}
			return f.Type
		},
		"pkCount":           countPrimaryKeys,
		"firstPK":           getFirstPK,
		"toPascalCase":      toPascalCase,
		"lower":             strings.ToLower,
		"tableNameVar":      getTableNameVarCode,
		"filterSetExpr":     filterSetExpr,
		"flowFilterKind":    func(f Field) string { k, _ := flowFilterKind(f); return k },
		"maxEncryptedPlain": maxEncryptedPlain,
	}
}

// filterSetExpr is the Go condition "one of these FlowFilters has a value"
func filterSetExpr(refs []FlowFilter) string {
	var conds []string
	for _, r := range refs {
		conds = append(conds, fmt.Sprintf("t.%s != \"\"", r.FilterField))
	}
	return strings.Join(conds, " || ")
}

// getTableNameVarCode returns the Go code to set the tableName variable
// For global tables: tableName := StructNameTableName
// For company tables: tableName := tables.CompanyTable(t.company, StructNameTableName)
func getTableNameVarCode(isGlobal bool, structName, companyVar string) string {
	if isGlobal {
		return fmt.Sprintf("tableName := %sTableName", structName)
	}
	return fmt.Sprintf(`tableName := fmt.Sprintf("%%s$%%s", %s, %sTableName)`, companyVar, structName)
}

// countPrimaryKeys counts the number of primary key fields
func countPrimaryKeys(fields []Field) int {
	count := 0
	for _, f := range fields {
		if f.PrimaryKey {
			count++
		}
	}
	return count
}

// getFirstPK returns the first primary key field (or nil if none)
func getFirstPK(fields []Field) *Field {
	for i := range fields {
		if fields[i].PrimaryKey {
			return &fields[i]
		}
	}
	return nil
}

// Helper functions

func toPascalCase(s string) string {
	// Remove special characters and split by spaces
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	words := strings.Fields(s)

	for i, word := range words {
		words[i] = upperFirst(word)
	}

	return strings.Join(words, "")
}

func sanitizeIdentifier(s string) string {
	// Convert option values like "Credit Memo", "G/L Account", "Post Code+City" into valid Go
	// identifiers: every character that is not a letter or digit separates words
	// ("G/L Account" -> "GLAccount", "Post Code+City" -> "PostCodeCity")
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, word := range words {
		words[i] = upperFirst(word)
	}

	result := strings.Join(words, "")

	// Handle blank option (empty string or single space)
	if result == "" || s == " " {
		return "Blank"
	}
	// An identifier cannot start with a digit ("30 Days" -> "N30Days")
	if unicode.IsDigit(rune(result[0])) {
		result = "N" + result
	}

	return result
}

func toSnakeCase(s string) string {
	var result strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			result.WriteRune('_')
		}
		result.WriteRune(r)
	}
	return strings.ToLower(result.String())
}

func upperFirst(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// lowerFirst is a variable or parameter name for a field or type: a Go keyword (a key field
// named Type) gets a trailing underscore
func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	name := strings.ToLower(s[:1]) + s[1:]
	if token.IsKeyword(name) {
		name += "_"
	}
	return name
}

func isLast(index int, slice []Field) bool {
	return index == len(slice)-1
}

func isLastPK(index int, slice []Field) bool {
	// Check if this field is a PK and if there are any more PK fields after it
	if !slice[index].PrimaryKey {
		return false
	}

	// Look for any PK fields after this index
	for i := index + 1; i < len(slice); i++ {
		if slice[i].PrimaryKey {
			return false // Found another PK after this one
		}
	}

	return true // This is the last PK field
}

func isLastDBField(index int, slice []Field) bool {
	// Check if this is the last non-FlowField
	// Look for any more non-FlowFields after this index
	for i := index + 1; i < len(slice); i++ {
		if !slice[i].FlowField {
			return false // Found another DB field after this one
		}
	}

	return true // This is the last DB field
}

func getSQLType(f Field) string {
	switch f.Type {
	case "types.Code", "types.Text", "string":
		if f.Length > 0 {
			return fmt.Sprintf("TEXT(%d)", f.Length)
		}
		return "TEXT"
	case "int", "int64":
		return "INTEGER"
	case "float64":
		return "REAL"
	case "bool":
		return "INTEGER"
	case "time.Time":
		return "TEXT"
	case "Option":
		return "INTEGER"
	case "types.Decimal":
		return "TEXT" // Store as TEXT for exact decimal representation
	case "types.Date":
		return "TEXT" // Store as TEXT: "YYYY-MM-DD", a closing date "YYYY-MM-DD 23:59:59"
	case "types.DateTime":
		return "TEXT" // Store as TEXT in ISO 8601 format
	case "BLOB", "[]byte":
		return "BLOB"
	default:
		return "TEXT"
	}
}

func getPostgresSQLType(f Field) string {
	switch f.Type {
	case "types.Code", "types.Text", "string":
		if f.Length > 0 {
			return fmt.Sprintf("VARCHAR(%d)", f.Length)
		}
		return "TEXT"
	case "int", "int64":
		return "INTEGER"
	case "float64":
		return "DOUBLE PRECISION"
	case "bool":
		return "BOOLEAN"
	case "time.Time":
		return "TIMESTAMP"
	case "Option":
		return "INTEGER"
	case "types.Decimal":
		return "NUMERIC" // PostgreSQL NUMERIC for exact decimal representation
	case "types.Date":
		return "TIMESTAMP" // a closing date is the date at 23:59:59 (types.Date)
	case "types.DateTime":
		return "TIMESTAMP"
	case "BLOB", "[]byte":
		return "BYTEA"
	default:
		return "TEXT"
	}
}

// Templates

const boilerplateTemplate = `// Code generated by tablegen. DO NOT EDIT.

// Table {{ .Table.ID }} {{ .Table.Name }}, generated from definitions/tables.
//
// The business logic is in business-logic/tables: a type registered with
// Register{{ .StructName }}Logic, with the triggers it needs as methods. Add a trigger when it
// is needed. Available triggers:
//
//	OnInsert(rec *gtables.{{ .StructName }}) error
//	OnModify(rec *gtables.{{ .StructName }}) error
//	OnDelete(rec *gtables.{{ .StructName }}) error
//	OnRename(rec *gtables.{{ .StructName }}) error  — a primary key field changed (rec.OldValue: xRec)
//	OnBeforeInsert/OnBeforeModify/OnBeforeDelete/OnBeforeRename(rec *gtables.{{ .StructName }}, handled *bool) error
//	  — before the triggers of that kind; handled = true skips them (every app's) for the record
{{- range .Table.Fields }}
{{- if not .FlowField }}
//	OnValidate_{{ upperFirst .Name }}(rec *gtables.{{ $.StructName }}) error
{{- end }}
{{- end }}
{{- if .Table.Protected }}
//
// A protected table: CheckWrite(rec *gtables.{{ .StructName }}, change tables.ChangeType) error of the
// base application's logic decides about every write, also without triggers (checkWrite).
{{- end }}
{{- define "logic" }}
// ========================================
// Business logic (triggers)
// ========================================

// Triggers of {{ .Table.Name }}: a business logic type implements the ones it needs
type (
	{{ .StructName }}OnInsert interface{ OnInsert(rec *{{ .StructName }}) error }
	{{ .StructName }}OnModify interface{ OnModify(rec *{{ .StructName }}) error }
	{{ .StructName }}OnDelete interface{ OnDelete(rec *{{ .StructName }}) error }
	{{ .StructName }}OnRename interface{ OnRename(rec *{{ .StructName }}) error }
	{{ .StructName }}OnBeforeInsert interface{ OnBeforeInsert(rec *{{ .StructName }}, handled *bool) error }
	{{ .StructName }}OnBeforeModify interface{ OnBeforeModify(rec *{{ .StructName }}, handled *bool) error }
	{{ .StructName }}OnBeforeDelete interface{ OnBeforeDelete(rec *{{ .StructName }}, handled *bool) error }
	{{ .StructName }}OnBeforeRename interface{ OnBeforeRename(rec *{{ .StructName }}, handled *bool) error }
{{- if .Table.Protected }}
	{{ .StructName }}CheckWrite interface{ CheckWrite(rec *{{ .StructName }}, change tables.ChangeType) error }
{{- end }}
)

// {{ lowerFirst .StructName }}Logic is the registered business logic of {{ .Table.Name }}, in
// registration order (the base application first, then extensions), and
// {{ lowerFirst .StructName }}LogicApp the app that registered each ("" the base application)
var (
	{{ lowerFirst .StructName }}Logic    []any
	{{ lowerFirst .StructName }}LogicApp []string
)

// Register{{ .StructName }}Logic adds business logic to {{ .Table.Name }}: a value whose methods are
// triggers (OnInsert, OnModify, OnDelete, OnRename, OnBefore…, OnValidate_<Field>). Every
// registered logic of an enabled app runs, in registration order; the first error stops the
// operation. Call it from an init function (an extension app: from its Register). It panics on a method named like a trigger that the table does not have (a
// misspelled trigger, or a field renamed or removed in the definition), so the program
// does not start with a trigger that would never run.
func Register{{ .StructName }}Logic(logic any) {
	app := extensions.Registering("logic of " + {{ .StructName }}TableName)
{{- if or .Table.Protected .Table.Posted }}
	if app != "" {
		fmt.Printf("Error: app %s: its logic of {{ .Table.Name }} is not used (a table only the base application has logic for)\n", app)
		return
	}
{{- end }}
	shared.CheckLogic({{ .StructName }}TableName, {{ quote .StructName }}, logic, {{ lowerFirst .StructName }}Trigger)
	{{ lowerFirst .StructName }}Logic = append({{ lowerFirst .StructName }}Logic, logic)
	{{ lowerFirst .StructName }}LogicApp = append({{ lowerFirst .StructName }}LogicApp, app)
}

// {{ lowerFirst .StructName }}Trigger reports whether name is a trigger of {{ .Table.Name }} and
// whether logic implements it with the right signature.
func {{ lowerFirst .StructName }}Trigger(name string, logic any) (known, ok bool) {
	switch name {
	case "OnInsert":
		_, ok = logic.({{ .StructName }}OnInsert)
	case "OnModify":
		_, ok = logic.({{ .StructName }}OnModify)
	case "OnDelete":
		_, ok = logic.({{ .StructName }}OnDelete)
	case "OnRename":
		_, ok = logic.({{ .StructName }}OnRename)
	case "OnBeforeInsert":
		_, ok = logic.({{ .StructName }}OnBeforeInsert)
	case "OnBeforeModify":
		_, ok = logic.({{ .StructName }}OnBeforeModify)
	case "OnBeforeDelete":
		_, ok = logic.({{ .StructName }}OnBeforeDelete)
	case "OnBeforeRename":
		_, ok = logic.({{ .StructName }}OnBeforeRename)
	default:
		// OnValidate_<Field>(rec) of a stored field
		return {{ lowerFirst .StructName }}Fields.IsOnValidateTrigger(name, logic, (*{{ .StructName }})(nil))
	}
	return true, ok
}

// SetLogic replaces the registered business logic for this record only (tests); no
// arguments runs no triggers at all.
func (t *{{ .StructName }}) SetLogic(logic ...any) {
	for _, l := range logic {
		shared.CheckLogic({{ .StructName }}TableName, {{ quote .StructName }}, l, {{ lowerFirst .StructName }}Trigger)
	}
	if logic == nil {
		logic = []any{}
	}
	t.logic = logic
}

// registeredLogic: the business logic that runs — the record's own (SetLogic), else the
// registered logic of the base application and of the apps that are enabled
func (t *{{ .StructName }}) registeredLogic() []any {
	if t.logic != nil {
		return t.logic
	}
	return extensions.EnabledLogic({{ lowerFirst .StructName }}Logic, {{ lowerFirst .StructName }}LogicApp)
}

{{- if .Table.Protected }}

// checkWrite: the table is protected (protected: true) — every write needs the consent of the
// base application's CheckWrite, whatever triggers run; it may set fields too. A table without
// one is written by internal work only (package trusted). Temporary records are not checked.
func (t *{{ .StructName }}) checkWrite(change tables.ChangeType) error {
	if t.temp != nil || trusted.Is() {
		return nil
	}
	for _, l := range {{ lowerFirst .StructName }}Logic {
		if check, ok := l.({{ .StructName }}CheckWrite); ok {
			return check.CheckWrite(t, change)
		}
	}
	if trusted.WithoutUser() {
		return nil
	}
	return apperrors.ProtectedTable({{ .StructName }}TableName)
}
{{- end }}

{{- if .Table.Posted }}

// {{ lowerFirst .StructName }}PostedEditable: the fields of the posted table users may change
// (editable: true) — the only ones an extension app's code may change itself
var {{ lowerFirst .StructName }}PostedEditable = map[string]bool{
{{- range .Table.Fields }}{{ if postedEditable . }}
	{{ quote .DBName }}: true,
{{- end }}{{ end }}
}

// checkPosted: the table is posted (posted: true, ledger entries and registers) — its records
// are written by the base application's posting; an extension app's own code may only change
// the fields users may change (tables.CalledByApp). Temporary records are not checked.
func (t *{{ .StructName }}) checkPosted(change tables.ChangeType) error {
	if t.temp != nil || !tables.CalledByApp() {
		return nil
	}
	if change == tables.ChangeModification &&
		!{{ lowerFirst .StructName }}Fields.ChangedExcept(t.fieldRef, t.oldValues, {{ lowerFirst .StructName }}PostedEditable) {
		return nil
	}
	return apperrors.PostedTableApp({{ .StructName }}TableName)
}
{{- end }}

// runOnInsert runs the OnInsert triggers, then the field checks of the definition
func (t *{{ .StructName }}) runOnInsert() error {
{{- range .Table.Fields }}
{{- if .AutoTimestamp }}
	t.{{ upperFirst .Name }} = time.Now()
{{- end }}
{{- end }}
	logic := t.registeredLogic()
	handled := false
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnBeforeInsert); ok {
			if err := trg.OnBeforeInsert(t, &handled); err != nil {
				return err
			}
		}
	}
	if !handled {
		for _, l := range logic {
			if trg, ok := l.({{ .StructName }}OnInsert); ok {
				if err := trg.OnInsert(t); err != nil {
					return err
				}
			}
		}
	}
	return t.CheckFields()
}

// runOnModify runs the OnModify triggers, then the field checks of the definition
func (t *{{ .StructName }}) runOnModify() error {
{{- range .Table.Fields }}
{{- if .AutoTimestamp }}
	t.{{ upperFirst .Name }} = time.Now()
{{- end }}
{{- end }}
	logic := t.registeredLogic()
	handled := false
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnBeforeModify); ok {
			if err := trg.OnBeforeModify(t, &handled); err != nil {
				return err
			}
		}
	}
	if !handled {
		for _, l := range logic {
			if trg, ok := l.({{ .StructName }}OnModify); ok {
				if err := trg.OnModify(t); err != nil {
					return err
				}
			}
		}
	}
	return t.CheckFields()
}

func (t *{{ .StructName }}) runOnDelete() error {
	logic := t.registeredLogic()
	handled := false
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnBeforeDelete); ok {
			if err := trg.OnBeforeDelete(t, &handled); err != nil {
				return err
			}
		}
	}
	if handled {
		return nil
	}
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnDelete); ok {
			if err := trg.OnDelete(t); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *{{ .StructName }}) runOnRename() error {
	logic := t.registeredLogic()
	handled := false
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnBeforeRename); ok {
			if err := trg.OnBeforeRename(t, &handled); err != nil {
				return err
			}
		}
	}
	if handled {
		return nil
	}
	for _, l := range logic {
		if trg, ok := l.({{ .StructName }}OnRename); ok {
			if err := trg.OnRename(t); err != nil {
				return err
			}
		}
	}
	return nil
}

// CheckFields checks the field rules of the definition (required, length, validation
// range). Insert and Modify run it after the OnInsert/OnModify triggers.
func (t *{{ .StructName }}) CheckFields() error {
{{- range .Table.Fields }}
{{- if not (or .FlowField .Encrypted) }}
{{- if appChecked . }}
	// {{ .Name }}: a field of an extension app — checked while the app is enabled
	if extensions.Enabled({{ quote .App }}) {
{{- end }}
{{- if .Required }}
	{{- if or (eq .Type "types.Code") (eq .Type "types.Text") }}
	if err := tables.CheckRequired({{ $.StructName }}TableName, {{ quote .Name }}, t.{{ upperFirst .Name }}.IsEmpty()); err != nil {
		return err
	}
	{{- else if eq .Type "string" }}
	if err := tables.CheckRequired({{ $.StructName }}TableName, {{ quote .Name }}, t.{{ upperFirst .Name }} == ""); err != nil {
		return err
	}
	{{- end }}
{{- end }}
{{- if and .Length (or (eq .Type "types.Code") (eq .Type "types.Text") (eq .Type "string")) }}
	if err := tables.CheckMaxLength({{ $.StructName }}TableName, {{ quote .Name }}, string(t.{{ upperFirst .Name }}), {{ .Length }}); err != nil {
		return err
	}
{{- end }}
{{- if .DateFormula }}
	if err := tables.CheckDateFormula({{ $.StructName }}TableName, {{ quote .Name }}, string(t.{{ upperFirst .Name }})); err != nil {
		return err
	}
{{- end }}
{{- if .Validation }}
	if err := {{ rangeCheck $.StructName . }}; err != nil {
		return err
	}
{{- end }}
{{- if appChecked . }}
	}
{{- end }}
{{- end }}
{{- end }}
	return nil
}
{{- end }}
package {{ .PackageName }}

import (
	"database/sql"
{{- if .HasBlobField }}
	"encoding/base64"
{{- end }}
{{- if .EncryptedFields }}
	"errors"
{{- end }}
	"fmt"
	"slices"
{{- if .HasIntField }}
	"strconv"
{{- end }}
	"strings"
{{- if or .HasTimeField .HasDateField .HasDateTimeField }}
	"time"
{{- end }}

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/recordid"
{{- if .UsesFlowFilter }}
	"github.com/hansjlachmann/goeasyerp/backend/foundation/flowfilter"
{{- end }}
{{- if .EncryptedFields }}
	"github.com/hansjlachmann/goeasyerp/backend/foundation/secrets"
{{- end }}
{{- if .UsesSIFT }}
	"github.com/hansjlachmann/goeasyerp/backend/foundation/sift"
{{- end }}
	"github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/generated/tables/internal/shared"
{{- if or .HasCodeField .HasTextField .HasDecimalField .HasDateField .HasDateTimeField }}
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
{{- end }}
{{- if .Table.Protected }}
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
{{- end }}
)

{{- if .HasOptionField }}

// ========================================
// Option Field Type Definitions
// ========================================
{{- range .Table.Fields }}
{{- if eq .Type "Option" }}

// {{ $.StructName }}{{ upperFirst .Name }} represents the {{ .Name }} option field
type {{ $.StructName }}{{ upperFirst .Name }} int

// String returns the text representation of {{ $.StructName }}{{ upperFirst .Name }}
func (o {{ $.StructName }}{{ upperFirst .Name }}) String() string {
	options := []string{ {{- range $i, $opt := .Options }}{{- if $i }}, {{ end }}{{ quote $opt }}{{- end }} }
	if o >= 0 && int(o) < len(options) {
		return options[o]
	}
	return ""
}

// IsValid checks if the {{ $.StructName }}{{ upperFirst .Name }} value is within valid range
func (o {{ $.StructName }}{{ upperFirst .Name }}) IsValid() bool {
	return o >= 0 && o < {{ len .Options }}
}
{{- end }}
{{- end }}
{{- end }}

// {{ .StructName }} represents Table {{ .Table.ID }}: {{ .Table.Name }}
// (generated from the table definition). Its business logic — the table and field
// triggers — is in business-logic/tables, registered with Register{{ .StructName }}Logic.
type {{ .StructName }} struct {
{{- range .Table.Fields }}
{{- if .FlowField }}
	// FlowField: {{ .CalcFormula }}({{ .SourceTable }}.{{ .SourceField }})
	{{ upperFirst .Name }} {{ .Type }}
{{- else if eq .Type "Option" }}
	{{ upperFirst .Name }} {{ $.StructName }}{{ upperFirst .Name }} ` + "`db:\"{{ .DBName }}{{if .PrimaryKey}},pk{{end}}\"`" + `
{{- else }}
	{{ upperFirst .Name }} {{ .Type }} ` + "`db:\"{{ .DBName }}{{if .PrimaryKey}},pk{{end}}\"`" + `
{{- end }}
{{- end }}

{{- range .FlowFilterFields }}
	// FlowFilter {{ .Name }} ({{ .Type }}): the filter expression FlowFields apply — not stored
	{{ upperFirst .Name }} string
{{- end }}

	// Internal context (set by Init)
	db      database.Executor
	company string
	dbType  database.DBType

	// Field tracking for optimal Modify() operations
	oldValues map[string]interface{} // Stores original values from Get()

	// The filters (per filter group), search, current key and direction, marks and Find
	// seek of the record (SetRange, SetFilter, FilterGroup, SetCurrentKey …)
	q tables.Query
	// The records selected on the list a codeunit was run from (SetSelectionFilter)
	selection map[string][]interface{}
	// Temporary: the record's own table is in a private in-memory database (InitTemporary)
	temp *tables.TemporaryStore

	// The result set of FindSet/FindSetBuffered/Next and the paging window (SetPage)
	cur tables.Cursor

	// LockTable: the following reads lock the rows they read (SELECT … FOR UPDATE, Postgres)
	lockForUpdate bool




	// Business logic of this record only (SetLogic, tests); nil = the registered logic
	// (Register{{ .StructName }}Logic)
	logic []any

	// Error returned by the OnInsert/OnModify/OnDelete trigger of the last
	// Insert/Modify/Delete call (nil if the trigger passed or did not run)
	triggerErr error
}

const {{ .StructName }}TableID = {{ .Table.ID }}
const {{ .StructName }}TableName = {{ quote .Table.Name }}

{{- if .HasOptionField }}

// ========================================
// Option Field Namespaces
// ========================================
{{- range .Table.Fields }}
{{- if eq .Type "Option" }}

// {{ $.StructName }}_{{ upperFirst .Name }} provides named constants for the {{ .Name }} option field (FieldName.OptionValue syntax)
var {{ $.StructName }}_{{ upperFirst .Name }} = struct {
{{- $fieldName := .Name }}
{{- $opts := .Options }}
{{- range $i, $opt := .Options }}
	{{ optionIdent $opts $i }}    {{ $.StructName }}{{ upperFirst $fieldName }}
{{- end }}
}{
{{- range $i, $opt := .Options }}
	{{ optionIdent $opts $i }}:    {{ $i }},
{{- end }}
}
{{- end }}
{{- end }}
{{- end }}

// ========================================
// Field numbers (field IDs)
// ========================================

// {{ .StructName }}_FieldNo holds the field numbers of {{ .Table.Name }} (FieldNo):
// {{ .StructName }}_FieldNo.{{ upperFirst (index .Table.Fields 0).Name }} is {{ (index .Table.Fields 0).No }}
var {{ .StructName }}_FieldNo = struct {
{{- range .Table.Fields }}
	{{ upperFirst .Name }} int
{{- end }}
{{- range .FlowFilterFields }}
	{{ upperFirst .Name }} int
{{- end }}
}{
{{- range .Table.Fields }}
	{{ upperFirst .Name }}: {{ .No }},
{{- end }}
{{- range .FlowFilterFields }}
	{{ upperFirst .Name }}: {{ .No }},
{{- end }}
}

// FieldNo returns the number of a field (FieldNo), 0 for an unknown field
func (t *{{ .StructName }}) FieldNo(fieldName string) int {
	return {{ lowerFirst .StructName }}Fields.FieldNo(fieldName)
}

// FieldName returns the name of the field with a number, "" for an unknown number
func (t *{{ .StructName }}) FieldName(fieldNo int) string {
	return {{ lowerFirst .StructName }}Fields.FieldName(fieldNo)
}

// GetTableID returns the table ID (for Object Registry)
func (t *{{ .StructName }}) GetTableID() int {
	return {{ .StructName }}TableID
}

// GetTableName returns the table name
func (t *{{ .StructName }}) GetTableName() string {
	return {{ .StructName }}TableName
}

// GetTableSchema returns the CREATE TABLE schema (SQLite)
func (t *{{ .StructName }}) GetTableSchema() string {
	return Get{{ .StructName }}TableSchema()
}

// GetPostgresTableSchema returns the CREATE TABLE schema (PostgreSQL)
func (t *{{ .StructName }}) GetPostgresTableSchema() string {
	return Get{{ .StructName }}PostgresTableSchema()
}


// TriggerError returns the error that made the last Insert/Modify/Delete fail and is meant
// for the user: the OnInsert/OnModify/OnDelete trigger's, or "<Table> <key> already exists"
// when Insert found the key taken (also a key OnInsert assigned, e.g. from a number series);
// nil if it failed for another reason (database) or succeeded.
func (t *{{ .StructName }}) TriggerError() error {
	return t.triggerErr
}

// GetOrError reads a record by its key (Get) and fails like a classic GET without IF when it
// does not exist: "<Table> <key> not found" in the user's language
func (t *{{ .StructName }}) GetOrError(primaryKey interface{}) error {
	if t.Get(primaryKey) {
		return nil
	}
	key := fmt.Sprint(primaryKey)
	if m, ok := primaryKey.(map[string]interface{}); ok {
		key = strings.Join([]string{ {{- range $i, $f := .Table.Fields }}{{ if $f.PrimaryKey }}fmt.Sprint(m[{{ quote $f.DBName }}]){{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{ end }}{{ end -}} }, ",")
	}
	return apperrors.TableRecordNotFound({{ .StructName }}TableName, key)
}

// InsertOrError inserts the record (Insert) and fails like a classic INSERT without IF: the
// trigger's error, "<Table> <key> already exists", or "Failed to insert <Table>"
func (t *{{ .StructName }}) InsertOrError(runTrigger bool) error {
	if t.Insert(runTrigger) {
		return nil
	}
	if err := t.TriggerError(); err != nil {
		return err
	}
	return apperrors.TableInsertFailed({{ .StructName }}TableName)
}

// ModifyOrError modifies the record (Modify) and fails like a classic MODIFY without IF: the
// trigger's error or "Failed to modify <Table> <key>"
func (t *{{ .StructName }}) ModifyOrError(runTrigger bool) error {
	if t.Modify(runTrigger) {
		return nil
	}
	if err := t.TriggerError(); err != nil {
		return err
	}
	_, key := t.recordKey()
	return apperrors.TableModifyFailed({{ .StructName }}TableName, key)
}

// DeleteOrError deletes the record (Delete) and fails like a classic DELETE without IF: the
// trigger's error or "Failed to delete <Table> <key>"
func (t *{{ .StructName }}) DeleteOrError(runTrigger bool) error {
	if t.Delete(runTrigger) {
		return nil
	}
	if err := t.TriggerError(); err != nil {
		return err
	}
	_, key := t.recordKey()
	return apperrors.TableDeleteFailed({{ .StructName }}TableName, key)
}

{{ template "logic" . }}

// GetDB returns the database executor (for wrapper access)
func (t *{{ .StructName }}) GetDB() database.Executor {
	return t.db
}

// GetCompany returns the company name (for wrapper access)
func (t *{{ .StructName }}) GetCompany() string {
	return t.company
}

// GetDBType returns the database type (for wrapper access)
func (t *{{ .StructName }}) GetDBType() database.DBType {
	return t.dbType
}

// IsSetupTable reports whether this is a singleton setup table
// (a single record identified by a blank primary key).
func (t *{{ .StructName }}) IsSetupTable() bool {
	return {{ .Table.SetupTable }}
}
{{- if .Table.SetupTable }}

// Get{{ .StructName }} reads the single {{ .Table.Name }} record (classic SETUP.GET) in the database
// and company of another record (from, e.g. the record a trigger works on) — a blank one, with
// the definition's defaults, when it does not exist yet
func Get{{ .StructName }}(from tables.Source) *{{ .StructName }} {
	tables.CheckSource(from, {{ .StructName }}TableName)
	setup := &{{ .StructName }}{}
	setup.InitWithDBType(from.GetDB(), from.GetCompany(), from.GetDBType())
	if !setup.Get("") {
		setup.InitRecord()
	}
	return setup
}
{{- end }}

// Get{{ .StructName }}TableSchema returns the SQLite schema
func Get{{ .StructName }}TableSchema() string {
	return ` + "`" + `
{{- range $i, $f := .Table.Fields }}
		{{ $f.DBName }} {{ sqlType $f }}{{ if and $f.PrimaryKey (eq (pkCount $.Table.Fields) 1) }} PRIMARY KEY{{ end }}{{ if $f.Required }}{{ if not $f.PrimaryKey }} NOT NULL{{ end }}{{ end }}{{ sqlRangeCheck $f }}{{ if eq $f.Type "Option" }} CHECK ({{ $f.DBName }} >= 0 AND {{ $f.DBName }} <= {{ sub (len $f.Options) 1 }}){{ end }}{{ if $f.Default }} DEFAULT {{ sqlDefault $f }}{{ end }}{{ if $f.AutoTimestamp }} DEFAULT CURRENT_TIMESTAMP{{ end }}{{ if or (not (isLast $i $.Table.Fields)) (gt (pkCount $.Table.Fields) 1) }},{{ end }}
{{- end }}
{{- if gt (pkCount .Table.Fields) 1 }}
		PRIMARY KEY ({{ range $i, $f := .Table.Fields }}{{ if $f.PrimaryKey }}{{ $f.DBName }}{{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{ end }}{{ end }})
{{- end }}
	` + "`" + `
}

// Get{{ .StructName }}PostgresTableSchema returns the PostgreSQL schema
func Get{{ .StructName }}PostgresTableSchema() string {
	return ` + "`" + `
{{- range $i, $f := .Table.Fields }}
		{{ $f.DBName }} {{ postgresSqlType $f }}{{ if and $f.PrimaryKey (eq (pkCount $.Table.Fields) 1) }} PRIMARY KEY{{ end }}{{ if $f.Required }}{{ if not $f.PrimaryKey }} NOT NULL{{ end }}{{ end }}{{ sqlRangeCheck $f }}{{ if eq $f.Type "Option" }} CHECK ({{ $f.DBName }} >= 0 AND {{ $f.DBName }} <= {{ sub (len $f.Options) 1 }}){{ end }}{{ if $f.Default }} DEFAULT {{ sqlDefault $f }}{{ end }}{{ if $f.AutoTimestamp }} DEFAULT CURRENT_TIMESTAMP{{ end }}{{ if or (not (isLast $i $.Table.Fields)) (gt (pkCount $.Table.Fields) 1) }},{{ end }}
{{- end }}
{{- if gt (pkCount .Table.Fields) 1 }}
		PRIMARY KEY ({{ range $i, $f := .Table.Fields }}{{ if $f.PrimaryKey }}{{ $f.DBName }}{{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{ end }}{{ end }})
{{- end }}
	` + "`" + `
}

// ========================================
// Translation Support (CaptionML)
// ========================================

// GetCaption returns the table caption in the specified language
func (t *{{ .StructName }}) GetCaption(language string) string {
	ts := i18n.GetInstance()
	return ts.TableCaption({{ quote .Table.Name }}, language)
}

// GetFieldCaption returns the field caption in the specified language
func (t *{{ .StructName }}) GetFieldCaption(fieldName, language string) string {
	ts := i18n.GetInstance()
	return ts.FieldCaption({{ quote .Table.Name }}, fieldName, language)
}
{{- $captionClass := false }}{{ range .Table.Fields }}{{ if .CaptionClass }}{{ $captionClass = true }}{{ end }}{{ end }}{{ range .FlowFilterFields }}{{ if .CaptionClass }}{{ $captionClass = true }}{{ end }}{{ end }}
{{- if $captionClass }}

// The fields' caption expressions (CaptionClass): their captions are resolved with them
func init() {
{{- range .Table.Fields }}
{{- if .CaptionClass }}
	i18n.SetCaptionClass(i18n.FieldKey({{ quote $.Table.Name }}, {{ quote .Name }}), {{ quote .CaptionClass }})
{{- end }}
{{- end }}
{{- range .FlowFilterFields }}
{{- if .CaptionClass }}
	i18n.SetCaptionClass(i18n.FieldKey({{ quote $.Table.Name }}, {{ quote .Name }}), {{ quote .CaptionClass }})
{{- end }}
{{- end }}
}
{{- end }}
{{- if .HasOptionField }}

// GetOptionCaption returns the option field value caption in the specified language
func (t *{{ .StructName }}) GetOptionCaption(fieldName, optionValue, language string) string {
	ts := i18n.GetInstance()
	return ts.OptionCaption({{ quote .Table.Name }}, fieldName, optionValue, language)
}
{{- end }}

// CreateTable creates the {{ .Table.Name }} table for the specified company (SQLite)
// The db parameter can be either *sql.DB or *sql.Tx
func (t *{{ .StructName }}) CreateTable(db database.Executor, company string) error {
	return t.CreateTableWithDBType(db, company, database.DBTypeSQLite)
}

// CreateTableWithDBType creates the {{ .Table.Name }} table for the specified company with the given database type
// The db parameter can be either *sql.DB or *sql.Tx
func (t *{{ .StructName }}) CreateTableWithDBType(db database.Executor, company string, dbType database.DBType) error {
{{- if .Table.Global }}
	tableName := {{ .StructName }}TableName
{{- else }}
	tableName := tables.CompanyTable(company, {{ .StructName }}TableName)
{{- end }}
	var schema string
	if dbType == database.DBTypePostgres {
		schema = Get{{ .StructName }}PostgresTableSchema()
	} else {
		schema = Get{{ .StructName }}TableSchema()
	}

	createSQL := fmt.Sprintf(` + "`CREATE TABLE IF NOT EXISTS \"%s\" (%s)`" + `, tableName, schema)
	_, err := db.Exec(createSQL)
	if err != nil {
		return fmt.Errorf("failed to create {{ .Table.Name }} table: %w", err)
	}

	// Indexes (Keys) and SIFT totals
	return t.SyncKeys(db, company, dbType)
}

// SyncKeys brings an existing table's keys up to date (table sync at startup): creates
// missing indexes and builds, rebuilds or drops the SIFT totals of keys with
// sum_index_fields (sift.Sync; unchanged keys cost one query).
func (t *{{ .StructName }}) SyncKeys(db database.Executor, company string, dbType database.DBType) error {
{{- if .Table.Global }}
	tableName := {{ .StructName }}TableName
	siftCompany := ""
{{- else }}
	tableName := tables.CompanyTable(company, {{ .StructName }}TableName)
	siftCompany := company
{{- end }}
{{- range .Table.Keys }}
	// Index "company$Table$key"; a global table's indexes are shared by all companies:
	// "Table$key" (a company prefix created a copy of every index per company)
	if _, err := db.Exec(fmt.Sprintf(` + "`CREATE INDEX IF NOT EXISTS \"%s\" ON \"%s\" ({{ join .Fields \", \" }})`" + `,
{{- if $.Table.Global }}
		"{{ $.Table.Name }}${{ .Name }}", tableName)); err != nil {
{{- else }}
		tables.CompanyTable(company, {{ quote $.Table.Name }}) + "${{ .Name }}", tableName)); err != nil {
{{- end }}
		return fmt.Errorf("failed to create index {{ .Name }}: %w", err)
	}
{{- end }}
{{- if not .Table.Keys }}
	_ = tableName // no keys: nothing to index
{{- end }}
	var keys []sift.Key
	for _, spec := range {{ lowerFirst .StructName }}SIFTSpecs() {
		keys = append(keys, sift.BuildKey(dbType, siftCompany, {{ .StructName }}TableName, tableName, spec))
	}
	return sift.Sync(db, dbType, siftCompany, {{ .StructName }}TableName, keys)
}

// {{ lowerFirst .StructName }}SIFTSpecs are the table's keys with sum_index_fields
func {{ lowerFirst .StructName }}SIFTSpecs() []sift.KeySpec {
	return []sift.KeySpec{
{{- range .SIFTKeys }}
		{
			Name: {{ quote .Name }},
			Fields: []sift.Column{ {{- range .Fields }}{Name: {{ quote .Name }}, Kind: sift.{{ .Kind }}}, {{ end -}} },
			Sums: []sift.Column{ {{- range .Sums }}{Name: {{ quote .Name }}, Kind: sift.{{ .Kind }}}, {{ end -}} },
		},
{{- end }}
	}
}

// VerifySIFT compares the table's SIFT totals with its entries (Verify SIFT codeunit); with
// repair it rebuilds the keys whose totals differ.
func (t *{{ .StructName }}) VerifySIFT(repair bool) ([]sift.VerifyResult, error) {
{{- if .Table.Global }}
	tableName, siftCompany := {{ .StructName }}TableName, ""
{{- else }}
	tableName, siftCompany := tables.CompanyTable(t.company, {{ .StructName }}TableName), t.company
{{- end }}
	var results []sift.VerifyResult
	for _, spec := range {{ lowerFirst .StructName }}SIFTSpecs() {
		n, err := sift.VerifyKey(t.db, t.dbType, siftCompany, {{ .StructName }}TableName, tableName, spec)
		if err != nil {
			return results, fmt.Errorf("%s: %w", spec.Name, err)
		}
		result := sift.VerifyResult{Table: {{ .StructName }}TableName, Key: spec.Name, Differences: n}
		if n > 0 && repair {
			if err := sift.RebuildKey(t.db, t.dbType, siftCompany, {{ .StructName }}TableName, tableName, spec); err != nil {
				return results, fmt.Errorf("%s: %w", spec.Name, err)
			}
			result.Rebuilt = true
		}
		results = append(results, result)
	}
	return results, nil
}

// ========================================
// Record Methods
// ========================================

// InitWithDBType initializes a new {{ .StructName }} record with database context and type.
// db can be *sql.DB or *sql.Tx. There is no Init without the type: the type decides the SQL
// placeholders, and a default (SQLite) silently broke code on PostgreSQL.
func (t *{{ .StructName }}) InitWithDBType(db database.Executor, company string, dbType database.DBType) {
	t.db = db
	t.company = company
	t.dbType = dbType
	t.oldValues = nil // Fresh record, no old values
	t.applyDefaults()
}

// InitRecord initializes a new, not yet inserted record (OnNewRecord).
// The base implementation applies the YAML default values; wrappers can override
// it to supply further defaults (call the base implementation first).
func (t *{{ .StructName }}) InitRecord() {
	t.applyDefaults()
}

// applyDefaults assigns the YAML default values and auto timestamps
func (t *{{ .StructName }}) applyDefaults() {
{{- range .Table.Fields }}
{{- if .AutoTimestamp }}
	t.{{ upperFirst .Name }} = time.Now()
{{- else if .Default }}
	t.{{ upperFirst .Name }} = {{ goDefault . }}
{{- end }}
{{- end }}
}

// StoreOldValues stores current field values for change detection
// Call this after loading a record from the database
func (t *{{ .StructName }}) StoreOldValues() {
	t.oldValues = {{ lowerFirst .StructName }}Fields.OldValues(t.fieldRef)
}

// OldValue returns a field's value as last read from or written to the database (
// xRec), e.g. the old key in OnRename; nil when the record was not loaded.
func (t *{{ .StructName }}) OldValue(fieldName string) interface{} {
	return t.oldValues[fieldName]
}

// XRec returns the record as it was last read from or written to the database (classic xRec),
// in the same database and company: xRec := rec.XRec(); if rec.No != xRec.No { … }. For a new
// record (never read) it is a blank record with the definition's defaults.
func (t *{{ .StructName }}) XRec() *{{ .StructName }} {
	x := &{{ .StructName }}{db: t.db, company: t.company, dbType: t.dbType, temp: t.temp}
	x.InitRecord()
	{{ lowerFirst .StructName }}Fields.SetOldValues(x.fieldRef, t.oldValues)
	return x
}

// New{{ .StructName }} returns a {{ .Table.Name }} record in the database and company of another
// record (from) — a classic Record variable: glAcc := gtables.NewGLAccount(rec)
func New{{ .StructName }}(from tables.Source) *{{ .StructName }} {
	tables.CheckSource(from, {{ .StructName }}TableName)
	rec := &{{ .StructName }}{}
	rec.InitWithDBType(from.GetDB(), from.GetCompany(), from.GetDBType())
	return rec
}

// IsGlobal reports whether the table is global (no company prefix, e.g. User, Company)
func (t *{{ .StructName }}) IsGlobal() bool {
	return {{ .Table.Global }}
}

// convertPlaceholders converts SQLite-style ? placeholders to PostgreSQL-style $1, $2, etc.
// when running on PostgreSQL
func (t *{{ .StructName }}) convertPlaceholders(sql string, count int) string {
	if t.dbType != database.DBTypePostgres {
		return sql
	}
	result := sql
	for i := 1; i <= count; i++ {
		result = strings.Replace(result, "?", fmt.Sprintf("$%d", i), 1)
	}
	return result
}

// Get retrieves a record from the database by primary key (interface{} for generic API)
// For single primary key: pass the value directly (string, int, etc.)
// For composite keys: pass a map[string]interface{} with field names as keys
func (t *{{ .StructName }}) Get(primaryKey interface{}) bool {
	// A composite primary key (map[string]interface{}, values also as text)
	if pkMap, ok := primaryKey.(map[string]interface{}); ok {
		key := {{ lowerFirst .StructName }}Fields.KeyFromMap(pkMap)
		return t.GetByPK({{ keyArgsFrom .StructName .Table.Fields "key" }})
	}
{{- if eq (pkCount .Table.Fields) 1 }}
	// The primary key itself (a table with one primary key field)
	if key, ok := {{ lowerFirst .StructName }}Fields.KeyFromValue(primaryKey); ok {
		return t.GetByPK({{ keyArgsFrom .StructName .Table.Fields "[]any{key}" }})
	}
{{- end }}

	fmt.Printf("Error: Invalid primary key type for {{ .Table.Name }}.Get: %T (use map for composite keys)\n", primaryKey)
	return false
}

// GetByPK retrieves a record by its typed primary key(s) - for direct typed access
func (t *{{ .StructName }}) GetByPK({{- range $i, $f := .Table.Fields }}{{- if $f.PrimaryKey }}{{ lowerFirst $f.Name }} {{ fieldGoType $.StructName $f }}{{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{- end }}{{- end }}) bool {
	// Collect arguments for query
	args := []interface{}{
		{{- range $i, $f := .Table.Fields }}{{- if $f.PrimaryKey }}
		{{ keyArg $f (lowerFirst $f.Name) }},
		{{- end }}{{- end }}
	}
	return t.rec().Get(args)
}

// Insert inserts the record into the database
func (t *{{ .StructName }}) Insert(runTrigger bool) bool {
	// OnInsert trigger of the business logic, then the field checks of the definition
	t.triggerErr = nil
{{- if .Table.Protected }}
	if err := t.checkWrite(tables.ChangeInsertion); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
{{- if .Table.Posted }}
	if err := t.checkPosted(tables.ChangeInsertion); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
	if runTrigger {
		if err := t.runOnInsert(); err != nil {
			fmt.Printf("Error: OnInsert trigger failed: %v\n", err)
			t.triggerErr = err
			return false
		}
	}
{{- if .Table.Protected }}
	if runTrigger { // again, after the triggers
		if err := t.checkWrite(tables.ChangeInsertion); err != nil {
			t.triggerErr = err
			return false
		}
	}
{{- end }}
{{- if .EncryptedFields }}
	if err := t.encryptSecrets(); err != nil {
		fmt.Printf("Error: %v\n", err)
		t.triggerErr = err
		return false
	}
{{- end }}

	// A taken key inserts nothing (ON CONFLICT … DO NOTHING) instead of failing: on PostgreSQL
	// a failed INSERT would abort the transaction
	switch t.rec().Insert() {
	case tables.InsertFailed:
		return false
	case tables.KeyTaken:
		// INSERT fails in the classic way: "<Table> <key> already exists"
		_, key := t.recordKey()
		t.triggerErr = apperrors.TableRecordExists({{ .StructName }}TableName, key)
		return false
	}
	// The record as written: its xRec from now on (a following Modify or Rename compares with it)
	t.StoreOldValues()
	return true
}

// InsertAll inserts records in bulk (demo data, imports): multi-row INSERT statements, one
// round trip per batch instead of one per record. With runTrigger every record's OnInsert
// trigger runs first, as Insert(true) would; the first failure stops before anything is
// written. Records are written with the receiver's database and company. Errors are
// *tables.BatchInsertError (Index = the record in records). Use it in a transaction: a
// failed batch leaves the earlier batches written.
func (t *{{ .StructName }}) InsertAll(records []*{{ .StructName }}, runTrigger bool) error {
{{- if .Table.Posted }}
	if len(records) > 0 {
		if err := t.checkPosted(tables.ChangeInsertion); err != nil {
			return &tables.BatchInsertError{Index: 0, Trigger: true, Err: err}
		}
	}
{{- end }}
	rows := make([][]interface{}, 0, len(records))
	for i, r := range records {
		r.triggerErr = nil
		if runTrigger {
			if err := r.runOnInsert(); err != nil {
				r.triggerErr = err
				return &tables.BatchInsertError{Index: i, Trigger: true, Err: err}
			}
		}
{{- if .Table.Protected }}
		if t.temp == nil {
			if r.db == nil { // the check reads the receiver's database
				r.db, r.company, r.dbType = t.db, t.company, t.dbType
			}
			if err := r.checkWrite(tables.ChangeInsertion); err != nil {
				r.triggerErr = err
				return &tables.BatchInsertError{Index: i, Trigger: true, Err: err}
			}
		}
{{- end }}
{{- if .EncryptedFields }}
		if err := r.encryptSecrets(); err != nil {
			return &tables.BatchInsertError{Index: i, Trigger: true, Err: err}
		}
{{- end }}
		rows = append(rows, {{ lowerFirst .StructName }}Fields.RowValues(r.fieldRef))
	}
{{- if .Table.Global }}
	tableName := {{ .StructName }}TableName
{{- else }}
	tableName := tables.CompanyTable(t.company, {{ .StructName }}TableName)
{{- end }}
	return tables.InsertRows(t.exec(), t.dbType, tableName, {{ lowerFirst .StructName }}Fields.Columns(), rows)
}

{{ if .EncryptedFields -}}
// ========================================
// Encrypted fields (encrypted: true)
// ========================================

// encryptSecrets stores the encrypted fields encrypted (secrets.Encrypt) when they hold a
// new value as typed. Without an encryption key (neither OPENERP_ENCRYPTION_KEY nor
// JWT_SECRET set — development) the value stays as typed; the backend warns at startup.
func (t *{{ .StructName }}) encryptSecrets() error {
{{- range .EncryptedFields }}
	if v := t.{{ upperFirst .Name }}.String(); v != "" && !secrets.IsEncrypted(v) {
		// Encrypted, the value must still fit the {{ .Length }}-character column
		if len(v) > {{ maxEncryptedPlain .Length }} {
			return apperrors.FieldTooLong({{ $.StructName }}TableName, {{ quote .Name }}, {{ maxEncryptedPlain .Length }})
		}
		stored, err := secrets.Encrypt(v)
		if err != nil && !errors.Is(err, secrets.ErrNoKey) {
			return err
		}
		if err == nil {
			t.{{ upperFirst .Name }} = types.NewText(stored)
		}
	}
{{- end }}
	return nil
}
{{- range .EncryptedFields }}

// Plain{{ upperFirst .Name }} returns {{ .Name }} decrypted, for the server code that uses the
// secret (never send it to the client). secrets.ErrDecrypt means it was encrypted with
// another key: it has to be entered again.
func (t *{{ $.StructName }}) Plain{{ upperFirst .Name }}() (string, error) {
	return secrets.Decrypt(t.{{ upperFirst .Name }}.String())
}
{{- end }}

// EncryptStoredSecrets encrypts the values of encrypted fields that are stored as typed
// (saved before the field was encrypted, or without a key) and encrypts those encrypted with
// an old key again with the current one (secrets.Rewrap), in the table of the receiver's
// company. Run at startup; does nothing without a key. A value no key decrypts is left as it
// is (it has to be entered again). Returns how many it changed.
func (t *{{ .StructName }}) EncryptStoredSecrets() (int, error) {
	if secrets.Source() == "" {
		return 0, nil
	}
{{- if .Table.Global }}
	tableName := {{ .StructName }}TableName
{{- else }}
	tableName := tables.CompanyTable(t.company, {{ .StructName }}TableName)
{{- end }}
	done := 0
{{- range .EncryptedFields }}
	{
		rows, err := t.db.Query(fmt.Sprintf(` + "`SELECT {{ range $.Table.Fields }}{{ if .PrimaryKey }}{{ .DBName }}, {{ end }}{{ end }}{{ .DBName }} FROM \"%s\" WHERE {{ .DBName }} <> ''`" + `, tableName))
		if err != nil {
			return done, err
		}
		type plainRow struct {
			key   []interface{}
			value string
		}
		var plain []plainRow
		for rows.Next() {
			key := make([]interface{}, {{ pkCount $.Table.Fields }})
			dest := make([]interface{}, 0, len(key)+1)
			for i := range key {
				dest = append(dest, &key[i])
			}
			var value string
			dest = append(dest, &value)
			if err := rows.Scan(dest...); err != nil {
				_ = rows.Close()
				return done, err
			}
			plain = append(plain, plainRow{key, value})
		}
		if err := rows.Close(); err != nil {
			return done, err
		}
		for _, r := range plain {
			if !secrets.IsEncrypted(r.value) && len(r.value) > {{ maxEncryptedPlain .Length }} {
				return done, apperrors.FieldTooLong({{ $.StructName }}TableName, {{ quote .Name }}, {{ maxEncryptedPlain .Length }})
			}
			stored, changed, err := secrets.Rewrap(r.value)
			if errors.Is(err, secrets.ErrDecrypt) {
				continue
			}
			if err != nil {
				return done, err
			}
			if !changed {
				continue
			}
			sqlStr := t.convertPlaceholders(fmt.Sprintf(` + "`UPDATE \"%s\" SET {{ .DBName }} = ? WHERE {{ range $i, $f := $.Table.Fields }}{{ if $f.PrimaryKey }}{{ $f.DBName }} = ?{{ if not (isLastPK $i $.Table.Fields) }} AND {{ end }}{{ end }}{{ end }}`" + `, tableName), 1+len(r.key))
			if _, err := t.db.Exec(sqlStr, append([]interface{}{stored}, r.key...)...); err != nil {
				return done, err
			}
			done++
		}
	}
{{- end }}
	return done, nil
}

{{ end -}}
// Modify updates the record in the database
func (t *{{ .StructName }}) Modify(runTrigger bool) bool {
	// OnModify trigger of the business logic, then the field checks of the definition
	t.triggerErr = nil
{{- if .Table.Protected }}
	if err := t.checkWrite(tables.ChangeModification); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
{{- if .Table.Posted }}
	if err := t.checkPosted(tables.ChangeModification); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
	if runTrigger {
		if err := t.runOnModify(); err != nil {
			fmt.Printf("Error: OnModify trigger failed: %v\n", err)
			t.triggerErr = err
			return false
		}
	}
	// A changed primary key is a rename: run the OnRename trigger
	// before it is written; xRec values are available through OldValue
	keyChanged := {{ lowerFirst .StructName }}Fields.KeyChanged(t.fieldRef, t.oldValues)
	if runTrigger && keyChanged {
		if err := t.runOnRename(); err != nil {
			fmt.Printf("Error: OnRename trigger failed: %v\n", err)
			t.triggerErr = err
			return false
		}
	}
{{- if .Table.Protected }}
	if runTrigger { // again, after the triggers
		if err := t.checkWrite(tables.ChangeModification); err != nil {
			t.triggerErr = err
			return false
		}
	}
{{- end }}
{{- if .EncryptedFields }}
	if err := t.encryptSecrets(); err != nil {
		fmt.Printf("Error: %v\n", err)
		t.triggerErr = err
		return false
	}
{{- end }}


{{- if .References }}
	// Renamed key fields that other tables refer to (Rename): carried over below
	type renamedKey struct {
		field    string
		old, new interface{}
	}
	var renamed []renamedKey
	if t.oldValues != nil {
{{- range .Table.Fields }}
{{- if and .PrimaryKey (index $.References .DBName) }}
		if t.hasFieldChanged({{ quote .DBName }}) {
			renamed = append(renamed, renamedKey{ {{ quote .DBName }}, t.oldValues[{{ quote .DBName }}], t.{{ upperFirst .Name }}})
		}
{{- end }}
{{- end }}
	}
{{- end }}

	switch t.rec().Modify(t.oldValues) {
	case tables.ModifyFailed:
		return false
	case tables.NothingToSave:
		return true
	}
{{- if .References }}
	// A temporary record's rename stays in the record: other tables are not changed
	for _, r := range renamed {
		if t.temp != nil {
			break
		}
		if err := t.renameReferences(r.field, r.old, r.new); err != nil {
			fmt.Printf("Error: Failed to rename references to {{ .Table.Name }}: %v\n", err)
			t.triggerErr = err
			return false
		}
	}
{{- end }}
	// Fields of type RecordID that refer to the renamed record follow (not a temporary record's)
	if keyChanged && t.temp == nil && t.oldValues != nil && recordid.HasFields() {
		if err := recordid.RenameRecord(t.db, t.dbType, t.company, t, t.oldValues, {{ .Table.Global }}); err != nil {
			fmt.Printf("Error: Failed to rename RecordID references to {{ .Table.Name }}: %v\n", err)
			t.triggerErr = err
			return false
		}
	}
	// The stored record now matches the current values (including a renamed key)
	if t.oldValues != nil {
		t.StoreOldValues()
	}
	return true
}

// hasFieldChanged checks if a field value has changed from oldValues
func (t *{{ .StructName }}) hasFieldChanged(fieldName string) bool {
	return {{ lowerFirst .StructName }}Fields.Changed(t.fieldRef, t.oldValues, fieldName)
}

// SetDB changes the database executor of the record without touching its values — e.g. to
// run a Modify (with its rename cascade) inside a transaction.
func (t *{{ .StructName }}) SetDB(db database.Executor) {
	t.db = db
}
{{- if .References }}

// renameReferences carries a renamed key over to every field of another table that refers
// to it (Rename). References from company tables are updated in this company — in
// every company when this table is global. Runs on the record's executor, so inside the
// caller's transaction.
func (t *{{ .StructName }}) renameReferences(field string, oldValue, newValue interface{}) error {
	type reference struct {
		table      string
		global     bool
		column     string
		condColumn string // a conditional relation: only rows whose condColumn = condValue
		condValue  int
	}
	references := map[string][]reference{
{{- range $field, $refs := .References }}
		{{ quote $field }}: { {{- range $refs }}{ {{ quote .Table }}, {{ .Global }}, {{ quote .Column }}, {{ quote .CondColumn }}, {{ .CondValue }}}, {{ end -}} },
{{- end }}
	}
{{- if .Table.Global }}
	var companies []string
	rows, err := t.db.Query(` + "`SELECT name FROM \"Company\"`" + `)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		companies = append(companies, name)
	}
	rows.Close()
{{- else }}
	companies := []string{t.company}
{{- end }}
	for _, ref := range references[field] {
		targets := []string{ref.table}
		if !ref.global {
			targets = targets[:0]
			for _, c := range companies {
				targets = append(targets, tables.CompanyTable(c, ref.table))
			}
		}
		for _, tbl := range targets {
			stmt := fmt.Sprintf(` + "`UPDATE \"%s\" SET %s = ? WHERE %s = ?`" + `, tbl, ref.column, ref.column)
			args := []interface{}{newValue, oldValue}
			if ref.condColumn != "" {
				stmt += fmt.Sprintf(" AND %s = ?", ref.condColumn)
				args = append(args, ref.condValue)
			}
			query := t.convertPlaceholders(stmt, len(args))
			if _, err := t.db.Exec(query, args...); err != nil {
				return fmt.Errorf("%s.%s: %w", tbl, ref.column, err)
			}
		}
	}
	return nil
}
{{- end }}
{{- if .Table.RefuseDeleteWhenUsed }}

// refuseDeleteWhenUsed: a record still refers to this one
func (t *{{ .StructName }}) refuseDeleteWhenUsed() error {
{{- range .Table.Fields }}
{{- if .PrimaryKey }}
{{- $key := . }}
	return tables.RefuseDeleteWhenUsed(t.exec(), t.dbType, tables.DeletedRecord{
		Table: {{ $.StructName }}TableName, Global: {{ $.Table.Global }}, Company: t.company,
		KeyColumn: {{ quote .DBName }}, Key: t.{{ upperFirst .Name }}, KeyText: fmt.Sprint(t.{{ upperFirst .Name }}),
	}, []tables.Reference{
{{- range $refs := index $.References .DBName }}
{{- if or (eq $.Table.RefuseDeleteWhenUsed "all") (not .History) }}
		{Table: {{ quote .Table }},{{ if .Global }} Global: true,{{ end }} Column: {{ quote .Column }}{{ if .CondColumn }}, CondColumn: {{ quote .CondColumn }}, CondValue: {{ .CondValue }}{{ end }}},
{{- end }}
{{- end }}
	})
{{- end }}
{{- end }}
}
{{- end }}

// Delete removes the record from the database
func (t *{{ .StructName }}) Delete(runTrigger bool) bool {
	// OnDelete trigger of the business logic
	t.triggerErr = nil
{{- if .Table.Protected }}
	if err := t.checkWrite(tables.ChangeDeletion); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
{{- if .Table.Posted }}
	if err := t.checkPosted(tables.ChangeDeletion); err != nil {
		t.triggerErr = err
		return false
	}
{{- end }}
	if runTrigger {
		if err := t.runOnDelete(); err != nil {
			fmt.Printf("Error: OnDelete trigger failed: %v\n", err)
			t.triggerErr = err
			return false
		}
{{- if .Table.RefuseDeleteWhenUsed }}
		// Refused while a record still refers to this one (refuse_delete_when_used)
		if t.temp == nil {
			if err := t.refuseDeleteWhenUsed(); err != nil {
				t.triggerErr = err
				return false
			}
		}
{{- end }}
		// The rows that belong to the record (RecordID fields with on_owner_delete: delete,
		// e.g. its attachments) go with it, in the delete's transaction
		if t.temp == nil && recordid.HasOwnedFields() {
			if err := recordid.DeleteOwned(t.db, t.dbType, t.company, t, {{ .Table.Global }}); err != nil {
				t.triggerErr = err
				return false
			}
		}
	}

	return t.rec().Delete()
}

// ========================================
// FlowField Calculations
// ========================================

// CalcFields calculates FlowField values
// Usage:
//   customer.CalcFields("balance", "balance_lcy") - Calculate specific fields
//   customer.CalcFields() - Calculate all FlowFields
func (t *{{ .StructName }}) CalcFields(fieldNames ...string) {
{{- if .HasFlowField }}
	t.flow().CalcFields(fieldNames)
{{- end }}
}

// CalcFieldsForRecords calculates FlowFields for many records at once (list pages):
// one grouped query per FlowField instead of one query per record. records are
// ToMap() results; each gets its FlowField values under the field name. With no
// field names, all FlowFields are calculated.
func (t *{{ .StructName }}) CalcFieldsForRecords(records []map[string]interface{}, fieldNames ...string) {
{{- if .HasFlowField }}
	t.flow().CalcFieldsForRecords(records, fieldNames)
{{- end }}
}
{{- if .HasFlowField }}

// flow is what the FlowField functions of foundation/tables need of the record
func (t *{{ .StructName }}) flow() *tables.FlowRec {
	return &tables.FlowRec{
		Fields:     {{ lowerFirst .StructName }}Fields,
		Ref:        t.fieldRef,
		FlowFilter: t.flowFilterRef,
		DB:         t.db,
		Company:    t.company,
		Postgres:   t.dbType == database.DBTypePostgres,
		Outer:      "\"" + {{- if .Table.Global }}{{ .StructName }}TableName{{- else }}tables.CompanyTable(t.company, {{ .StructName }}TableName){{- end }} + "\"",
		One:        t.flowFieldOf,
	}
}

// flowFieldOf calculates a FlowField for one record of a list (a record from the map, with
// this record's FlowFilters), in its map form
func (t *{{ .StructName }}) flowFieldOf(rec map[string]any, flowField int) any {
	one := &{{ .StructName }}{}
	one.InitWithDBType(t.db, t.company, t.dbType)
	for i := range {{ lowerFirst .StructName }}Fields.FlowFilters {
		*one.flowFilterRef(i) = *t.flowFilterRef(i)
	}
	one.FromMap(rec)
	f := one.flow()
	f.Calc(flowField)
	return f.MapValue(flowField)
}

// flowFilterRef returns a pointer to the FlowFilter field with index i in {{ lowerFirst .StructName }}Fields.FlowFilters
func (t *{{ .StructName }}) flowFilterRef(i int) *string {
	switch i {
{{- range $i, $f := .FlowFilterFields }}
	case {{ $i }}:
		return &t.{{ upperFirst $f.Name }}
{{- end }}
	}
	return nil
}
{{- end }}

// ========================================
// Filtering and Search
// ========================================

// qt is what the record's Query needs to know of the table
func (t *{{ .StructName }}) qt() tables.QueryTable {
	return tables.QueryTable{
		Fields:          {{ lowerFirst .StructName }}Fields,
		NumericDecimals: t.dbType != database.DBTypePostgres || t.temp != nil,
{{- if .HasFilterableFlowField }}
		FlowFieldKind:   t.FlowFieldFilterKind,
		FlowFieldExpr:   t.flowFieldExpr,
{{- end }}
	}
}

// SetRange sets a range filter on a field
// Usage:
//   SetRange("No", "10000") - exact match (No = "10000")
//   SetRange("No", "10000", "20000") - range (No between "10000" and "20000")
//   SetRange("No") - removes the filter on the field
func (t *{{ .StructName }}) SetRange(fieldName string, values ...interface{}) {
	t.q.SetRange(t.qt(), fieldName, values...)
}

// SetFilter sets a filter expression on a field
// Supports filter syntax: "100..200|500" (range OR exact value)
// Operators: .. (range), | (OR), * (wildcard), <> (not equal), < <= > >=, '' (blank)
// Example: customer.SetFilter("No", "001..003|005")
func (t *{{ .StructName }}) SetFilter(fieldName, filterExpr string) {
	t.q.SetFilter(t.qt(), fieldName, filterExpr)
}

{{ if .HasFilterableFlowField -}}
// FlowFieldFilterKind reports whether a list can be filtered on FlowField field (Sum and
// Count FlowFields: SETFILTER on a FlowField) and the kind of its values.
func (t *{{ .StructName }}) FlowFieldFilterKind(field string) (flowfilter.Kind, bool) {
	return {{ lowerFirst .StructName }}Fields.FlowFieldFilterKind(field)
}

// flowFieldExpr is the SQL expression computing FlowField field for each row of a query
// on this table: a correlated subquery reading the source like CalcFieldsForRecords (the
// SIFT totals of a covering key, else the entries), with the FlowFilters set on t.
func (t *{{ .StructName }}) flowFieldExpr(field string) (string, []interface{}) {
	return t.flow().Expr(field)
}

{{ end -}}

// SetCurrentKey sets the sort order for queries
// Unknown fields are ignored (the primary key order is used if none remain).
// Example: customer.SetCurrentKey("City", "Name")
func (t *{{ .StructName }}) SetCurrentKey(fields ...string) {
	t.q.SetCurrentKey(t.qt(), fields...)
}

// SetAscending sets the sort direction of the current key (Ascending).
// The default is ascending.
func (t *{{ .StructName }}) SetAscending(ascending bool) {
	t.q.Descending = !ascending
}

// SetSearch limits the records to those where any of the given fields contains text,
// case-insensitive (the list page search box). Unknown fields are ignored; an empty
// text clears the search.
func (t *{{ .StructName }}) SetSearch(fields []string, text string) {
	t.q.SetSearch(t.qt(), fields, text)
}

// HasColumn reports whether fieldName (case-insensitive) is a stored column of this
// table. Only such names may be used in filters and sort keys.
func (t *{{ .StructName }}) HasColumn(fieldName string) bool {
	_, ok := t.columnName(fieldName)
	return ok
}

// columnName maps a field name (case-insensitive) to its database column. Field names
// end up in SQL text (WHERE / ORDER BY / SET), so only names from this allowlist are used.
func (t *{{ .StructName }}) columnName(fieldName string) (string, bool) {
	return {{ lowerFirst .StructName }}Fields.ColumnName(fieldName)
}

// Reset clears all filters (of all filter groups; back to group 0)
func (t *{{ .StructName }}) Reset() {
	t.q.Reset()
	t.oldValues = nil
	t.cur.CloseRows()
}

// buildWhereClause builds WHERE clause from current filters and search
func (t *{{ .StructName }}) buildWhereClause() (string, []interface{}) {
	return t.q.Where(t.qt())
}

// FilterGroup switches to filter group group and returns the current one; without an
// argument it only returns it (FilterGroup). Each group has its own filters — SetRange,
// SetFilter, GetFilter and CopyFilter work on the current group — and the filters of all
// groups apply together. Code sets filters the user must keep in group 2 and goes back to 0.
func (t *{{ .StructName }}) FilterGroup(group ...int) int {
	return t.q.FilterGroup(group...)
}

// isKeyDateColumn: a Date column of the primary key (a blank date is types.BlankKeyDate)
func (t *{{ .StructName }}) isKeyDateColumn(column string) bool {
	return {{ lowerFirst .StructName }}Fields.IsKeyDateColumn(column)
}

// cmpColumn is a column as filters, keys and the order compare it (a decimal on SQLite as a number)
func (t *{{ .StructName }}) cmpColumn(column string) string {
	return t.qt().CmpColumn(column)
}

// cmpParam is the placeholder of a value compared with a column (a decimal on SQLite as a number)
func (t *{{ .StructName }}) cmpParam(column string) string {
	return t.qt().CmpParam(column)
}

// getOrderByClause builds ORDER BY clause from current key and direction, with the
// arguments of its placeholders (they follow the WHERE arguments); the primary key columns
// always follow the current key, so paging never repeats or skips rows
func (t *{{ .StructName }}) getOrderByClause() (string, []interface{}) {
	return t.q.OrderByClause(t.qt())
}

// SetPage sets a pagination window for FindSet/FindSetBuffered: return at most
// limit rows, skipping the first offset rows. A limit of 0 disables pagination
// (all matching rows are returned). Negative values are treated as 0.
func (t *{{ .StructName }}) SetPage(limit, offset int) {
	t.cur.SetPage(limit, offset)
}

// rec is what the read functions of foundation/tables need of the record
func (t *{{ .StructName }}) rec() *tables.Rec {
	_, inTx := t.db.(*sql.Tx)
	return &tables.Rec{
		Fields:    {{ lowerFirst .StructName }}Fields,
		Ref:       t.fieldRef,
		QT:        t.qt(),
		Q:         &t.q,
		Cur:       &t.cur,
		Exec:      t.exec(),
		Buffered:  t.temp != nil || inTx,
		Postgres:  t.dbType == database.DBTypePostgres,
		Table:     {{- if .Table.Global }}{{ .StructName }}TableName{{- else }}tables.CompanyTable(t.company, {{ .StructName }}TableName){{- end }},
		ForUpdate: t.forUpdate(),
		Store:     t.StoreOldValues,
		TableID:   {{ .StructName }}TableID,
		Company:   {{- if .Table.Global }} ""{{- else }} t.company{{- end }},
		Temporary: t.temp != nil,
	}
}

// FindFirst finds the first record matching current filters
// Returns true if found, false if not found
func (t *{{ .StructName }}) FindFirst() bool {
	return t.rec().FindFirst()
}

// FindLast finds the last record matching current filters
// Returns true if found, false if not found
func (t *{{ .StructName }}) FindLast() bool {
	return t.rec().FindLast()
}

// Count returns the number of records matching current filters
func (t *{{ .StructName }}) Count() int {
	return t.rec().Count()
}

// FindSet opens a result set matching current filters
// Call Next() to iterate through the results
// Returns true if at least one record found, false otherwise. A temporary record, and a
// record in a transaction, reads all at once (FindSetBuffered).
func (t *{{ .StructName }}) FindSet() bool {
	return t.rec().FindSet()
}

// Next advances to the next record: in the result set after FindSet() or FindSetBuffered(),
// else from the current record in the current key (after Get, Find, FindFirst, FindLast)
// Optional steps parameter:
//   - Next() or Next(1): Move forward 1 record (default)
//   - Next(5): Skip forward 5 records
//   - Next(-1): Move backward 1 record (FindSetBuffered, or after Get/Find)
//   - Next(-3): Skip backward 3 records (FindSetBuffered, or after Get/Find)
// Returns true if a record was loaded, false if no more records or out of bounds
func (t *{{ .StructName }}) Next(steps ...int) bool {
	return t.rec().Next(steps, t.findInKey)
}

// FindSetBuffered loads all filtered records into memory for bidirectional navigation
// Use this when you need to move backward/forward with Next(steps)
// Returns true if at least one record found, false otherwise
func (t *{{ .StructName }}) FindSetBuffered() bool {
	return t.rec().FindSetBuffered()
}

// ========================================
// Phase 3: Advanced Methods
// ========================================

// IsEmpty returns true if no records match current filters
func (t *{{ .StructName }}) IsEmpty() bool {
	return t.Count() == 0
}

// ModifyAll updates a field for all records matching current filters
// Returns the number of records modified
func (t *{{ .StructName }}) ModifyAll(fieldName string, newValue interface{}) int {
{{- if .Table.Posted }}
	// an extension app's code: only a field users may change
	if t.temp == nil && !{{ lowerFirst .StructName }}PostedEditable[fieldName] && tables.CalledByApp() {
		t.triggerErr = apperrors.PostedTableApp({{ .StructName }}TableName)
		fmt.Printf("Error: ModifyAll of {{ .Table.Name }}: refused (posted table)\n")
		return 0
	}
{{- end }}
{{- if .Table.Protected }}
	// many records at once cannot be checked one by one: internal work only
	if t.temp == nil && !trusted.WithoutUser() {
		t.triggerErr = apperrors.ProtectedTable({{ .StructName }}TableName)
		fmt.Printf("Error: ModifyAll of {{ .Table.Name }}: refused (protected table)\n")
		return 0
	}
{{- end }}
	return t.rec().ModifyAll(fieldName, newValue)
}

// DeleteAll deletes all records matching current filters
// Returns the number of records deleted
func (t *{{ .StructName }}) DeleteAll() int {
{{- if .Table.Posted }}
	if t.temp == nil && tables.CalledByApp() {
		t.triggerErr = apperrors.PostedTableApp({{ .StructName }}TableName)
		fmt.Printf("Error: DeleteAll of {{ .Table.Name }}: refused (posted table)\n")
		return 0
	}
{{- end }}
{{- if .Table.Protected }}
	// many records at once cannot be checked one by one: internal work only
	if t.temp == nil && !trusted.WithoutUser() {
		t.triggerErr = apperrors.ProtectedTable({{ .StructName }}TableName)
		fmt.Printf("Error: DeleteAll of {{ .Table.Name }}: refused (protected table)\n")
		return 0
	}
{{- end }}
	return t.rec().DeleteAll()
}

// CopyFilters copies the filters (every filter group) and the current key of another record
func (t *{{ .StructName }}) CopyFilters(from *{{ .StructName }}) {
	t.q.CopyFilters(&from.q)
}

// GetFilters returns a string representation of current filters
// Useful for debugging and logging
func (t *{{ .StructName }}) GetFilters() string {
	return t.q.GetFilters()
}

// ========================================
// Field Validation
// ========================================

// ValidateField validates a field and calls its OnValidate trigger
// This is equivalent to the VALIDATE function
// Usage: customer.ValidateField("Payment_terms_code", types.NewCode("30DAYS"))
func (t *{{ .StructName }}) ValidateField(fieldName string, value interface{}) error {
	i, err := {{ lowerFirst .StructName }}Fields.ValidateSet(t.fieldRef, fieldName, value)
	if err != nil {
		return err
	}
	f := &{{ lowerFirst .StructName }}Fields.Fields[i]
	// TableRelation: the value must exist in the related table (before OnValidate) — a field
	// of an extension app while the app is enabled
	if f.Relation && (f.App == "" || extensions.Enabled(f.App)) {
		if err := tables.CheckRelation(t, t.db, t.company, t.dbType, f.Info.Name); err != nil {
			return err
		}
	}
	// OnValidate trigger of the business logic (OnValidate of the field)
	return tables.RunOnValidate(t.registeredLogic(), t, f.Trigger)
}


// ========================================
// Classic record functions
// ========================================

// TableFields describes the table's fields (number, name, type, options, relation, key):
// RecordRef, FieldRef and RecordID work with any table through it
func (t *{{ .StructName }}) TableFields() *tables.TableFields {
	return {{ lowerFirst .StructName }}Fields
}

// FieldValue returns the value of a stored field by its number (FlowFields are not stored)
func (t *{{ .StructName }}) FieldValue(no int) (any, bool) {
	return {{ lowerFirst .StructName }}Fields.FieldValue(t.fieldRef, no)
}

// flowFieldValue returns the value of a FlowField by its number, as CalcFields left it
func (t *{{ .StructName }}) flowFieldValue(no int) (any, bool) {
	return {{ lowerFirst .StructName }}Fields.FlowFieldValue(t.fieldRef, no)
}

// SetFieldValue sets a stored field by its number when the value has the field's type
// (options: any option value or int); it reports whether the field was set
func (t *{{ .StructName }}) SetFieldValue(no int, value any) bool {
	return {{ lowerFirst .StructName }}Fields.SetFieldValue(t.fieldRef, no, value)
}

// TransferFields copies the fields of another record that have the same field number and
// type (TransferFields): FlowFields are not copied, and with initPrimaryKey false the
// primary key fields keep their values (default true: they are copied too). No trigger runs.
func (t *{{ .StructName }}) TransferFields(from tables.FieldValuer, initPrimaryKey ...bool) {
	copyKey := len(initPrimaryKey) == 0 || initPrimaryKey[0]
	for _, f := range t.GetFields() {
		if f.FlowField || f.PrimaryKey && !copyKey {
			continue
		}
		if v, ok := from.FieldValue(f.No); ok {
			t.SetFieldValue(f.No, v)
		}
	}
}

// CompanyName returns the company the record reads and writes (the session's company)
func (t *{{ .StructName }}) CompanyName() string {
	return t.company
}

// ChangeCompany makes the record read and write another company's table (filters are kept);
// it reports false when the company does not exist.
{{- if .Table.Global }} {{ .Table.Name }} is a global table, the same in every company.{{ end }}
func (t *{{ .StructName }}) ChangeCompany(company string) bool {
	if !tables.CompanyExists(t.db, t.dbType, company) {
		return false
	}
	t.company = company
	return true
}

// TestField returns an error unless the field has a value — or, with a value, that value
// (TestField): the user's messages "X is required" / "X must be …"
func (t *{{ .StructName }}) TestField(fieldName string, value ...any) error {
	no := t.FieldNo(fieldName)
	current, ok := t.FieldValue(no)
	if !ok {
		// a FlowField: its value as CalcFields left it (classic TESTFIELD after CALCFIELDS)
		current, ok = t.flowFieldValue(no)
	}
	if !ok {
		return fmt.Errorf("TestField: %s is not a field of {{ .Table.Name }}", fieldName)
	}
	field := t.FieldName(no)
	if len(value) == 0 {
		if tables.IsEmptyValue(current) {
			return apperrors.FieldRequired({{ .StructName }}TableName, field)
		}
		return nil
	}
	if !tables.SameValue(current, value[0]) {
		return apperrors.FieldMustBeValue({{ .StructName }}TableName, field, value[0])
	}
	return nil
}

// FieldError returns an error about a field (FieldError): "<caption> <text>"; pass a
// translated text
func (t *{{ .StructName }}) FieldError(fieldName string, text string) error {
	return apperrors.FieldErrorText({{ .StructName }}TableName, strings.ToLower(fieldName), text)
}

// CalcSums sets each of the decimal or integer fields to its total over the records matching
// the current filters (CalcSums)
func (t *{{ .StructName }}) CalcSums(fieldNames ...string) error {
	return t.rec().CalcSums(fieldNames)
}

// LockTable locks the table until the transaction ends (classic LOCKTABLE): on Postgres a
// table lock (tables.LockTable) and the following reads (Get, FindFirst, FindLast, FindSet)
// lock the rows they read (SELECT … FOR UPDATE); SQLite locks the whole database on write
// anyway. Use it inside a transaction.
func (t *{{ .StructName }}) LockTable() {
	if !t.lockForUpdate {
		tables.LockTable(t.db, t.dbType, t.company, {{ .StructName }}TableName)
	}
	t.lockForUpdate = true
}

func (t *{{ .StructName }}) forUpdate() string {
	if t.lockForUpdate && t.dbType == database.DBTypePostgres {
		return " FOR UPDATE"
	}
	return ""
}

// MaxStrLen returns the maximum length of a Code or Text field (0 for other fields)
func (t *{{ .StructName }}) MaxStrLen(fieldName string) int {
	for _, f := range t.GetFields() {
		if strings.EqualFold(f.Name, fieldName) {
			return f.Length
		}
	}
	return 0
}

// GetFilter returns the filter on a field in the filter syntax ("" for none)
func (t *{{ .StructName }}) GetFilter(fieldName string) string {
	return t.q.GetFilter(t.qt(), fieldName)
}

// exec is the database of the record's own table: the temporary record's in-memory
// database, else the record's database
func (t *{{ .StructName }}) exec() database.Executor {
	if t.temp != nil {
		return t.temp.DB
	}
	return t.db
}

// InitTemporary makes the record temporary (Temporary): its table lives in a private
// in-memory database — Insert, Modify, Delete, Find, filters, keys and CalcSums work as usual
// and nothing reaches the real database. Triggers (Insert(true)) and FlowFields still use the
// real database (db) for other tables; a rename does not change other tables. The records
// are gone when the record is no longer used.
func (t *{{ .StructName }}) InitTemporary(db database.Executor, company string, dbType database.DBType) error {
	t.InitWithDBType(db, company, dbType)
	store, err := tables.NewTemporaryStore()
	if err != nil {
		return err
	}
	if err := t.CreateTableWithDBType(store.DB, company, database.DBTypeSQLite); err != nil {
		return err
	}
	t.temp = store
	return nil
}

// IsTemporary reports whether the record is temporary (InitTemporary)
func (t *{{ .StructName }}) IsTemporary() bool {
	return t.temp != nil
}

// Consistent marks the table consistent or inconsistent in the record's transaction
// (Consistent): tables.Commit refuses to commit while a table is inconsistent — e.g. G/L
// entries while the posting does not balance yet. Marking it inconsistent outside a transaction
// is an error (no commit would read the mark).
func (t *{{ .StructName }}) Consistent(ok bool) error {
	if t.temp != nil {
		return nil
	}
	return tables.SetConsistent(t.db, {{ .StructName }}TableName, ok)
}

// FilterExpressions returns the filters of all filter groups as field and expression
func (t *{{ .StructName }}) FilterExpressions() []tables.FieldFilter {
	return t.q.FilterExpressions()
}

// FilterExpressionsByGroup returns the filters of each filter group (as FilterExpressions,
// sorted by field) — a page opened from code shows group 0 as the user's filters and keeps the
// other groups fixed, so two filters on one field in different groups both apply
func (t *{{ .StructName }}) FilterExpressionsByGroup() map[int][]tables.FieldFilter {
	return t.q.FilterExpressionsByGroup()
}

// KeyText returns the primary key of the current record as text, the values joined by ","
// (the record id of the API and the pages)
func (t *{{ .StructName }}) KeyText() string {
	_, text := t.recordKey()
	return text
}

// CopyFilter copies the filter on a field to a field of another record (CopyFilter)
func (t *{{ .StructName }}) CopyFilter(fieldName string, to tables.FilterTarget, toFieldName string) {
	t.q.CopyFilter(t.qt(), fieldName, to, toFieldName)
}

// GetRangeMin returns the lower end of the SetRange filter on a field (nil without one)
func (t *{{ .StructName }}) GetRangeMin(fieldName string) interface{} {
	return t.q.RangeMin(t.qt(), fieldName)
}

// GetRangeMax returns the upper end of the SetRange filter on a field (nil without one)
func (t *{{ .StructName }}) GetRangeMax(fieldName string) interface{} {
	return t.q.RangeMax(t.qt(), fieldName)
}

// SetRecFilter filters on the primary key of the current record (SetRecFilter)
func (t *{{ .StructName }}) SetRecFilter() {
{{- range .Table.Fields }}
{{- if .PrimaryKey }}
	t.SetRange({{ quote .DBName }}, t.{{ upperFirst .Name }})
{{- end }}
{{- end }}
}

// recordKey returns the primary key values of the current record and their text
func (t *{{ .StructName }}) recordKey() ([]interface{}, string) {
	values := []interface{}{ {{- range $i, $f := .Table.Fields }}{{ if $f.PrimaryKey }}{{ keyArg $f (printf "t.%s" (upperFirst $f.Name)) }}{{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{ end }}{{ end -}} }
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = fmt.Sprint(v)
	}
	return values, strings.Join(parts, ",")
}

// Mark marks (or with false unmarks) the current record and reports whether it is marked;
// without an argument it only reports it (Mark)
func (t *{{ .StructName }}) Mark(mark ...bool) bool {
	values, key := t.recordKey()
	return t.q.Mark(key, values, mark...)
}

// MarkedOnly limits the following reads to the marked records (MarkedOnly)
func (t *{{ .StructName }}) MarkedOnly(only bool) {
	t.q.MarkedOnly(only)
}

// ClearMarks removes all marks (ClearMarks)
func (t *{{ .StructName }}) ClearMarks() {
	t.q.ClearMarks()
}

// RecordId returns the table and the primary key of the current record: "Customer: C1"
func (t *{{ .StructName }}) RecordId() string {
	_, key := t.recordKey()
	return {{ .StructName }}TableName + ": " + key
}

// CountApprox returns the number of records matching the filters (the same as Count)
func (t *{{ .StructName }}) CountApprox() int {
	return t.Count()
}

// Rename gives the current (read) record a new primary key — the values in key order — and
// modifies it with the OnRename trigger; fields of other tables that refer to it follow
// (Rename). It reports false when a value has the wrong type or the modify fails.
func (t *{{ .StructName }}) Rename(newKey ...interface{}) bool {
	numbers := []int{ {{- range $i, $f := .Table.Fields }}{{ if $f.PrimaryKey }}{{ $f.No }}{{ if not (isLastPK $i $.Table.Fields) }}, {{ end }}{{ end }}{{ end -}} }
	if len(newKey) != len(numbers) {
		return false
	}
	for i, no := range numbers {
		if !t.SetFieldValue(no, newKey[i]) {
			return false
		}
	}
	return t.Modify(true)
}

// Copy copies another record's values and filters (Copy)
func (t *{{ .StructName }}) Copy(from *{{ .StructName }}) {
	t.TransferFields(from)
	t.CopyFilters(from)
	// The copy is the record as read: its stored values (xRec, the key a Modify matches) are
	// the source's — a Modify after Copy changes the copied record, never the one read before
	if from.oldValues != nil {
		t.oldValues = make(map[string]interface{}, len(from.oldValues))
		for k, v := range from.oldValues {
			t.oldValues[k] = v
		}
	} else {
		t.oldValues = nil
	}
}

// Find finds a record (Find) within the filters, in the current key and direction
// (SetCurrentKey, SetAscending): "-" the first, "+" the last, "=" the record with the
// current primary key, ">" the next record after the current one, "<" the one before it.
// "=<>" combine, tried in that order: "=<>" the current record, else the one before it, else
// the next one.
func (t *{{ .StructName }}) Find(which ...string) bool {
	how := "="
	if len(which) > 0 && which[0] != "" {
		how = which[0]
	}
	switch how {
	case "-":
		return t.findInKey("", false)
	case "+":
		return t.findInKey("", true)
	}
	if strings.Contains(how, "=") {
		// The record's key in a filter group of its own: the filters still apply (also those
		// on key fields)
		group := t.FilterGroup()
		t.FilterGroup(tables.FindKeyFilterGroup)
		t.q.ClearGroupFilters()
		t.SetRecFilter()
		found := t.FindFirst()
		t.q.ClearGroupFilters()
		t.FilterGroup(group)
		if found {
			return true
		}
	}
	if strings.Contains(how, "<") && t.findInKey("<", true) {
		return true
	}
	if strings.Contains(how, ">") && t.findInKey(">", false) {
		return true
	}
	return false
}

// findInKey reads the first record in the current key and direction — reversed for the
// last — and with seek ">"/"<" only after/before the current record
func (t *{{ .StructName }}) findInKey(seek string, reverse bool) bool {
	return t.rec().FindInKey(seek, reverse)
}

// keyColumns returns the columns of the current key followed by the primary key's (the
// sort order of FindSet)
func (t *{{ .StructName }}) keyColumns() []string {
	return t.q.KeyColumns(t.qt())
}

// columnValue returns the value of a stored field by its column, as an SQL argument
func (t *{{ .StructName }}) columnValue(column string) (interface{}, bool) {
	return {{ lowerFirst .StructName }}Fields.ColumnValue(t.fieldRef, column)
}

// SetSelection keeps the records selected on the list a codeunit is run from (the API sets
// it from the list's selection; keys are field name → value); SetSelectionFilter applies it
func (t *{{ .StructName }}) SetSelection(keys []map[string]interface{}) {
	t.selection = nil
	for _, key := range keys {
		var r {{ .StructName }}
		r.FromMap(key)
		values, text := r.recordKey()
		if t.selection == nil {
			t.selection = map[string][]interface{}{}
		}
		t.selection[text] = values
	}
}

// SetSelectionFilter limits the record to the records selected on the list the codeunit was
// run from (SetSelectionFilter): several selected records are marked (MarkedOnly), else the
// filter is on the current record (SetRecFilter)
func (t *{{ .StructName }}) SetSelectionFilter() {
	if len(t.selection) <= 1 {
		for _, values := range t.selection {
			var r {{ .StructName }}
			r.setKeyValues(values)
			r.SetRecFilter()
			t.CopyFilters(&r)
			return
		}
		t.SetRecFilter()
		return
	}
	t.q.MarkOnly(t.selection)
}

// setKeyValues sets the primary key fields from their values (recordKey order)
func (t *{{ .StructName }}) setKeyValues(values []interface{}) {
	i := 0
{{- range .Table.Fields }}
{{- if .PrimaryKey }}
	if v, ok := values[i].({{ if eq .Type "Option" }}{{ $.StructName }}{{ upperFirst .Name }}{{ else }}{{ .Type }}{{ end }}); ok {
		t.{{ upperFirst .Name }} = v
	}
	i++
{{- end }}
{{- end }}
	_ = i
}

// Init clears the fields that are not part of the primary key and sets their initial values
// from the definition (Init); the primary key keeps its values
func (t *{{ .StructName }}) Init() {
{{- range .Table.Fields }}
{{- if and (not .PrimaryKey) (not .FlowField) }}
{{- if eq .Type "Option" }}
	t.{{ upperFirst .Name }} = 0
{{- else }}
	t.{{ upperFirst .Name }} = *new({{ .Type }})
{{- end }}
{{- end }}
{{- end }}
	t.applyDefaults()
}

// Validate sets a field and runs its OnValidate triggers (the same as ValidateField)
func (t *{{ .StructName }}) Validate(fieldName string, value interface{}) error {
	return t.ValidateField(fieldName, value)
}

// TableCaption returns the table's caption in a language (default en-US)
func (t *{{ .StructName }}) TableCaption(language ...string) string {
	return t.GetCaption(shared.CaptionLanguage(language))
}

// FieldCaption returns a field's caption in a language (default en-US)
func (t *{{ .StructName }}) FieldCaption(fieldName string, language ...string) string {
	return t.GetFieldCaption(fieldName, shared.CaptionLanguage(language))
}

// ========================================
// Interface Implementation (tables.Table)
// ========================================

// ClearFilters clears the filters of all filter groups and the current key
func (t *{{ .StructName }}) ClearFilters() {
	t.q.ClearFilters()
	// Note: Don't clear oldValues or iteration state here
}

// ToMap converts the current record to a map for JSON serialization
func (t *{{ .StructName }}) ToMap() map[string]interface{} {
	return {{ lowerFirst .StructName }}Fields.ToMap(t.fieldRef)
}

// FromMap populates the record fields from a map (for API POST/PUT)
func (t *{{ .StructName }}) FromMap(data map[string]interface{}) {
	{{ lowerFirst .StructName }}Fields.FromMap(t.fieldRef, data)
}

// UpdateFromMap updates only the provided fields (for PATCH-style updates)
func (t *{{ .StructName }}) UpdateFromMap(data map[string]interface{}) {
	// Same as FromMap - only updates fields present in the map
	t.FromMap(data)
}

// GetPrimaryKeyField returns the name of the primary key field
func (t *{{ .StructName }}) GetPrimaryKeyField() string {
{{- if .FirstPrimaryKey }}
	return {{ quote .FirstPrimaryKey.DBName }}
{{- else }}
	return ""
{{- end }}
}

// GetPrimaryKeyValue returns the current primary key value as a string
func (t *{{ .StructName }}) GetPrimaryKeyValue() string {
{{- if .FirstPrimaryKey }}
{{- if eq .FirstPrimaryKey.Type "types.Code" }}
	return t.{{ upperFirst .FirstPrimaryKey.Name }}.String()
{{- else if eq .FirstPrimaryKey.Type "types.Text" }}
	return t.{{ upperFirst .FirstPrimaryKey.Name }}.String()
{{- else if eq .FirstPrimaryKey.Type "int" }}
	return fmt.Sprintf("%d", t.{{ upperFirst .FirstPrimaryKey.Name }})
{{- else if eq .FirstPrimaryKey.Type "int64" }}
	return fmt.Sprintf("%d", t.{{ upperFirst .FirstPrimaryKey.Name }})
{{- else if eq .FirstPrimaryKey.Type "string" }}
	return t.{{ upperFirst .FirstPrimaryKey.Name }}
{{- else }}
	return fmt.Sprintf("%v", t.{{ upperFirst .FirstPrimaryKey.Name }})
{{- end }}
{{- else }}
	return ""
{{- end }}
}

// GetFields returns metadata about all fields
func (t *{{ .StructName }}) GetFields() []tables.FieldInfo {
	return {{ lowerFirst .StructName }}Fields.Infos()
}

// fieldRef returns a pointer to the field with index i in {{ lowerFirst .StructName }}Fields.Fields
func (t *{{ .StructName }}) fieldRef(i int) any {
	switch i {
{{- range $i, $f := .Table.Fields }}
	case {{ $i }}:
		return &t.{{ upperFirst $f.Name }}
{{- end }}
	}
	return nil
}

// {{ lowerFirst .StructName }}Fields describes the fields of {{ .Table.Name }} for the record functions
// written once in foundation/tables
var {{ lowerFirst .StructName }}Fields = &tables.TableFields{
	Table: {{ .StructName }}TableName,
	Fields: []tables.FieldMeta{
{{- range .Table.Fields }}
		{
			Info: tables.FieldInfo{
				No:         {{ .No }},
				Name:       {{ quote .DBName }},
				Type:       {{ fieldInfoType . }},
				Length:     {{ .Length }},
				Required:   {{ .Required }},
				Editable:   {{ not .PrimaryKey }},
				PrimaryKey: {{ .PrimaryKey }},
				FlowField:  {{ .FlowField }},
{{- if readOnly . }}
				ReadOnly:   true,
{{- end }}
{{- if .DecimalPlaces }}
				DecimalPlaces: {{ quote .DecimalPlaces }},
{{- end }}
{{- if .Sensitive }}
				Sensitive:  true,
{{- end }}
{{- if .Masked }}
				Masked:     true,
{{- end }}
{{- if eq .Content "any" }}
				AnyContent: true,
{{- end }}
{{- if .MaxSize }}
				MaxSize:    {{ .MaxSize }},
{{- end }}
			},
			Kind:    {{ fieldKind . }},
			Trigger: "OnValidate_{{ upperFirst .Name }}",
{{- if .Options }}
			Options: []string{ {{- range $i, $opt := .Options }}{{- if $i }}, {{ end }}{{ quote $opt }}{{- end }} },
{{- end }}
{{- if .DateFormula }}
			DateFormula: true,
{{- end }}
{{- if .TableRelation }}
			Relation: true,
{{- end }}
{{- if .App }}
			App: {{ quote .App }},
{{- end }}
		},
{{- end }}
	},
{{- if .HasFlowField }}
	FlowFields: []tables.FlowFieldMeta{
{{- range .Table.Fields }}
{{- if .FlowField }}
		{
			Field:        {{ quote .DBName }},
			Formula:      {{ quote .CalcFormula }},
			Source:       {{ sourceTableName .SourceTable }},
{{- if .SourceGlobal }}
			SourceGlobal: true,
{{- end }}
			SourceField:  {{ quote .SourceField }},
{{- if .ReverseSign }}
			ReverseSign:  true,
{{- end }}
{{- if .SIFTKey }}
			SIFTKey:      {{ quote .SIFTKey }},
{{- end }}
{{- if .SIFTKeyFiltered }}
			SIFTKeyFiltered: {{ quote .SIFTKeyFiltered }},
{{- end }}
{{- if .BatchKeyField }}
			BatchKeyField: {{ quote .BatchKeyField }},
			BatchKeyValue: {{ quote .BatchKeyValue }},
{{- end }}
{{- if .HasFieldFilter }}
			FieldFilterColumn: {{ quote .FieldFilterColumn }},
{{- end }}
			Filters: []tables.FlowFilterMeta{
{{- range .FlowFilters }}
{{- if eq .Type "const" }}
				{Type: tables.FlowConst, Column: {{ quote .Field }}, {{ if .Language }}Language: true{{ else }}Const: {{ constLiteral . }}{{ end }}},
{{- else if eq .Type "field" }}
				{Type: tables.FlowFieldValue, Column: {{ quote .Field }}, Value: {{ quote .Value }}, ValueColumn: {{ quote .ValueColumn }}{{ if .OverrideField }}, Override: {{ quote (lowerFirst .OverrideField) }}, OverrideKind: flowfilter.{{ .OverrideKind }}{{ end }}},
{{- else if eq .Type "filter" }}
				{Type: tables.FlowFilterSet, Column: {{ quote .Field }}, Value: {{ quote .Value }}, Kind: flowfilter.{{ .Kind }}{{ if .UpperLimit }}, UpperLimit: true{{ end }}},
{{- end }}
{{- end }}
			},
		},
{{- end }}
{{- end }}
	},
{{- end }}
{{- if .FlowFilterFields }}
	FlowFilters: []tables.FieldInfo{
{{- range .FlowFilterFields }}
		{No: {{ .No }}, Name: {{ quote .DBName }}},
{{- end }}
	},
{{- end }}
}

// SetFlowFilter sets a FlowFilter field's filter expression (SETFILTER on a
// FlowFilter field); FlowFields applying it use it from then on. "" clears it.
func (t *{{ .StructName }}) SetFlowFilter(field, expr string) error {
	switch field {
{{- range .FlowFilterFields }}
	case {{ quote .DBName }}:
		if err := flowfilter.Validate(flowfilter.{{ flowFilterKind . }}, expr); err != nil {
			return err
		}
		t.{{ upperFirst .Name }} = expr
		return nil
{{- end }}
	}
	return fmt.Errorf("%q is not a FlowFilter field of {{ .Table.Name }}", field)
}

// FlowFilterExpressions returns the FlowFilters set (SetFlowFilter), so they can go along with
// the record's filters (a page opened with SetTableView shows them)
func (t *{{ .StructName }}) FlowFilterExpressions() []tables.FieldFilter {
	var result []tables.FieldFilter
{{- range .FlowFilterFields }}
	if t.{{ upperFirst .Name }} != "" {
		result = append(result, tables.FieldFilter{Field: {{ quote .DBName }}, Expression: t.{{ upperFirst .Name }}})
	}
{{- end }}
	return result
}

// GetFlowFilterFields returns the FlowFilter fields (name and flowfilter kind)
func (t *{{ .StructName }}) GetFlowFilterFields() []tables.FlowFilterFieldInfo {
	return []tables.FlowFilterFieldInfo{
{{- range .FlowFilterFields }}
		{Name: {{ quote .DBName }}, Kind: string(flowfilter.{{ flowFilterKind . }})},
{{- end }}
	}
}

// GetFlowFields returns names of FlowFields that need CalcFields
func (t *{{ .StructName }}) GetFlowFields() []string {
	return []string{
{{- range .Table.Fields }}
{{- if .FlowField }}
		{{ quote .DBName }},
{{- end }}
{{- end }}
	}
}

// GetOptionFields returns Option field names mapped to their option values
func (t *{{ .StructName }}) GetOptionFields() map[string][]string {
	return map[string][]string{
{{- range .Table.Fields }}
{{- if eq .Type "Option" }}
		{{ quote .DBName }}: { {{- range $i, $opt := .Options }}{{ if $i }}, {{ end }}{{ quote $opt }}{{- end }} },
{{- end }}
{{- end }}
	}
}

// GetTableRelationFields returns fields that have table relations (foreign keys)
func (t *{{ .StructName }}) GetTableRelationFields() map[string]tables.TableRelationInfo {
	return map[string]tables.TableRelationInfo{
{{- range .Table.Fields }}
{{- if .TableRelation }}
{{- if .TableRelation.Conditions }}
		{{ quote .DBName }}: {
			Conditions: []tables.ConditionalRelationInfo{
{{- range .TableRelation.Conditions }}
				{Field: {{ quote (dbFieldName $.Table.Fields .When.Field) }}, Value: {{ .When.Equal }}, Relation: tables.TableRelationInfo{
					Table: {{ quote .Table }}, Field: {{ quote .Field }}, DisplayField: {{ quote .DisplayField }},
{{- if .LookupColumns }}
					LookupColumns: []tables.LookupColumnInfo{ {{- range .LookupColumns }}{Source: {{ quote .Source }}, Width: {{ .Width }}{{ if .Search }}, Search: {{ quote .Search }}{{ end }}}, {{ end -}} },
{{- end }}
					SearchTimeout: {{ .SearchTimeout }},
{{- if not .ShouldValidate }}
					NoValidate: true,
{{- end }}
{{- if .Filters }}
					Filters: []tables.RelationFilterInfo{
{{- range .SortedFilters }}
						{Column: {{ quote .Column }}, Field: {{ quote .Field }}, Const: {{ quote (constText .Const) }}},
{{- end }}
					},
{{- end }}
				}},
{{- end }}
			},
		},
{{- else }}
		{{ quote .DBName }}: {
			Table:        {{ quote .TableRelation.Table }},
			Field:        {{ quote .TableRelation.Field }},
			DisplayField: {{ quote .TableRelation.DisplayField }},
{{- if .TableRelation.LookupColumns }}
			LookupColumns: []tables.LookupColumnInfo{
{{- range .TableRelation.LookupColumns }}
				{Source: {{ quote .Source }}, Width: {{ .Width }}{{ if .Search }}, Search: {{ quote .Search }}{{ end }}},
{{- end }}
			},
{{- end }}
			SearchTimeout: {{ .TableRelation.SearchTimeout }},
{{- if not .TableRelation.ShouldValidate }}
			NoValidate:    true,
{{- end }}
{{- if .TableRelation.Filters }}
			Filters: []tables.RelationFilterInfo{
{{- range .TableRelation.SortedFilters }}
				{Column: {{ quote .Column }}, Field: {{ quote .Field }}, Const: {{ quote (constText .Const) }}},
{{- end }}
			},
{{- end }}
		},
{{- end }}
{{- end }}
{{- end }}
	}
}
`

const businessTemplate = `package tables

import (
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// {{ lowerFirst .StructName }}Logic is the business logic of table {{ .Table.ID }} {{ .Table.Name }}.
// Add a trigger when it is needed: the available triggers are listed at the
// top of generated/tables/internal/{{ .PackageName }}/{{ .PackageName }}_gen.go. The field rules of the definition
// (required, length, range) are checked after OnInsert and OnModify.
type {{ lowerFirst .StructName }}Logic struct{}

func init() { gtables.Register{{ .StructName }}Logic({{ lowerFirst .StructName }}Logic{}) }

// OnInsert runs before a new record is inserted
func ({{ lowerFirst .StructName }}Logic) OnInsert(rec *gtables.{{ .StructName }}) error {
	return nil
}

// OnModify runs before a record is modified
func ({{ lowerFirst .StructName }}Logic) OnModify(rec *gtables.{{ .StructName }}) error {
	return nil
}

// OnDelete runs before a record is deleted
func ({{ lowerFirst .StructName }}Logic) OnDelete(rec *gtables.{{ .StructName }}) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func ({{ lowerFirst .StructName }}Logic) OnRename(rec *gtables.{{ .StructName }}) error {
	return nil
}
`

// tablesTemplate is tables_gen.go: what concerns all tables — the table registry (the
// API creates records by table name) and the check of registered business logic.
const tablesTemplate = `// Code generated by tablegen. DO NOT EDIT.

package tables

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/recordid"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/recref"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
)

// tableRegistry holds the factory of every table by name
var tableRegistry = map[string]tables.TableFactory{
{{- range . }}
	{{ quote (or .Table.APIName .Table.Name) }}: func() tables.Table { return &{{ .StructName }}{} },
{{- end }}
}

// NewRecords returns a new record of every table by table ID (the object registry)
func NewRecords() map[int]tables.Table {
	return map[int]tables.Table{
{{- range . }}
		{{ .StructName }}TableID: &{{ .StructName }}{},
{{- end }}
	}
}

// NewRecordByID returns a new record of the table with the number (RecordRef)
func NewRecordByID(tableID int) (tables.Table, bool) {
	switch tableID {
{{- range . }}
	case {{ .StructName }}TableID:
		return &{{ .StructName }}{}, true
{{- end }}
	}
	return nil, false
}

// tableIDs are the tables' numbers by name (the registry name, and the YAML name)
var tableIDs = map[string]int{
{{- range . }}
	{{ quote (or .Table.APIName .Table.Name) }}: {{ .StructName }}TableID,
{{- if and .Table.APIName (ne .Table.APIName .Table.Name) }}
	{{ quote .Table.Name }}: {{ .StructName }}TableID,
{{- end }}
{{- end }}
}

// TableIDByName returns a table's number by its name (RecordRef)
func TableIDByName(name string) (int, bool) {
	id, ok := tableIDs[name]
	return id, ok
}

// registryNames are the tables' registry names (the table API's and the permissions') by number
var registryNames = map[int]string{
{{- range . }}
	{{ .StructName }}TableID: {{ quote (or .Table.APIName .Table.Name) }},
{{- end }}
}

// RegistryNameByID returns a table's registry name by its number — the name the table API and
// the permissions use (an attachment's table)
func RegistryNameByID(tableID int) (string, bool) {
	name, ok := registryNames[tableID]
	return name, ok
}

// ProtectedTables lists the records of the protected tables (protected: true), by table number:
// the security and system tables whose every write is checked
func ProtectedTables() map[int]string {
	return map[int]string{
{{- range . }}
{{- if .Table.Protected }}
		{{ .StructName }}TableID: {{ quote .StructName }},
{{- end }}
{{- end }}
	}
}

// tableFieldsByID describes a table's fields by its number (RecordID's Display)
func tableFieldsByID(tableID int) (*tables.TableFields, bool) {
	rec, ok := NewRecordByID(tableID)
	if !ok {
		return nil, false
	}
	described, ok := rec.(interface{ TableFields() *tables.TableFields })
	if !ok {
		return nil, false
	}
	return described.TableFields(), true
}

// RecordRef and RecordID find the tables here; the fields of type RecordID are registered
// so a rename updates the references they hold
func init() {
	recordid.RegisterTables(tableFieldsByID)
	recref.RegisterTables(NewRecordByID, TableIDByName)
{{- range $t := . }}
{{- range $t.Table.Fields }}
{{- if .RecordID }}
	recordid.RegisterField(recordid.Field{Table: {{ $t.StructName }}TableName, Column: {{ quote .DBName }}, Global: {{ $t.Table.Global }}{{ if eq .OnOwnerDelete "delete" }}, DeleteWithOwner: true{{ end }}})
{{- end }}
{{- end }}
{{- end }}
}

// RegisterTableFactory registers a table factory by name (tests)
func RegisterTableFactory(name string, id int, factory tables.TableFactory) {
	tableRegistry[name] = factory
}

// The relation check of Validate finds related tables in this registry
func init() { tables.RegisterRelatedTables(GetTableFactory) }

// GetTableFactory returns a table factory by name
func GetTableFactory(name string) (tables.TableFactory, bool) {
	factory, ok := tableRegistry[name]
	return factory, ok
}

// ListTableNames returns all registered table names
func ListTableNames() []string {
	names := make([]string, 0, len(tableRegistry))
	for name := range tableRegistry {
		names = append(names, name)
	}
	return names
}

// TableExists checks if a table name is registered
func TableExists(name string) bool {
	_, ok := tableRegistry[name]
	return ok
}

// EncryptStoredSecrets encrypts values of encrypted fields (encrypted: true in the table
// YAML) that are stored as typed — saved before the field was encrypted or while no key
// was set — in every table that has such fields: global tables once, company tables in
// each company. Run at startup; does nothing without an encryption key. Returns how many
// values it encrypted.
func EncryptStoredSecrets(db database.Executor, dbType database.DBType, companies []string) (int, error) {
	type secretTable interface {
		tables.Table
		IsGlobal() bool
		EncryptStoredSecrets() (int, error)
	}
	total := 0
	names := ListTableNames()
	sort.Strings(names)
	for _, name := range names {
		probe, ok := tableRegistry[name]().(secretTable)
		if !ok {
			continue // no encrypted fields
		}
		scopes := companies
		if probe.IsGlobal() {
			scopes = []string{""}
		}
		for _, company := range scopes {
			t := tableRegistry[name]().(secretTable)
			t.InitWithDBType(db, company, dbType)
			n, err := t.EncryptStoredSecrets()
			total += n
			if err != nil {
				return total, fmt.Errorf("encrypt stored secrets of %s (%s): %w", name, company, err)
			}
		}
	}
	return total, nil
}
`

// sharedTemplate is internal/shared/shared_gen.go: what the table packages share
const sharedTemplate = `// Code generated by tablegen. DO NOT EDIT.

// Package shared holds what the generated table packages share.
package shared

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
)

// CaptionLanguage is the language of TableCaption/FieldCaption: the one given, else en-US
func CaptionLanguage(language []string) string {
	if len(language) > 0 && language[0] != "" {
		return language[0]
	}
	return "en-US"
}

// CheckLogic panics when business logic registered for a table has a method named like a
// trigger ("On…") that the table does not have, or with the wrong signature: such a
// trigger would never run. The message names the method and the table.
func CheckLogic(table, record string, logic any, trigger func(name string, logic any) (known, ok bool)) {
	if logic == nil {
		panic(fmt.Sprintf("business logic of table %s is nil", table))
	}
	// the file the logic is registered from: Code Coverage puts its lines under the table. The
	// business logic calls the facade's Register<Table>Logic (tables_gen.go), which calls the
	// table package's, which calls this — the caller is three frames up
	objects.NoteSource(objects.TypeTable, 0, table, 3)
	typ := reflect.TypeOf(logic)
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		if !strings.HasPrefix(name, "On") {
			continue
		}
		known, ok := trigger(name, logic)
		switch {
		case !known:
			panic(fmt.Sprintf("business logic %v: %s is not a trigger of table %s (misspelled, or the field was renamed or removed in the table definition)", typ, name, table))
		case !ok:
			panic(fmt.Sprintf("business logic %v: trigger %s of table %s must be func(rec *%s) error", typ, name, table, record))
		}
	}
}
`

// fieldKinds: the field types the record functions in foundation/tables handle (tables.Kind)
var fieldKinds = map[string]string{
	"types.Code":     "tables.KindCode",
	"types.Text":     "tables.KindText",
	"types.Decimal":  "tables.KindDecimal",
	"types.Date":     "tables.KindDate",
	"types.DateTime": "tables.KindDateTime",
	"[]byte":         "tables.KindBlob",
	"bool":           "tables.KindBool",
	"Option":         "tables.KindOption",
	"int":            "tables.KindInt",
}

// fieldKind: the tables.Kind of a field; another type is refused
func fieldKind(f Field) (string, error) {
	kind, ok := fieldKinds[f.Type]
	if !ok {
		return "", fmt.Errorf("field %s: type %q is not supported (types.Code, types.Text, types.Decimal, types.Date, types.DateTime, []byte, bool, Option, int)", f.Name, f.Type)
	}
	if f.DBName != "" && f.Name != f.DBName {
		return "", fmt.Errorf("field %s: db_name %q must be the field's name", f.Name, f.DBName)
	}
	return kind, nil
}

// fieldInfoType: the tables.FieldType of a field (FieldInfo.Type)
func fieldInfoType(f Field) string {
	switch f.Type {
	case "types.Code":
		return "tables.FieldTypeCode"
	case "int":
		return "tables.FieldTypeInteger"
	case "types.Decimal":
		return "tables.FieldTypeDecimal"
	case "bool":
		return "tables.FieldTypeBoolean"
	case "types.Date":
		return "tables.FieldTypeDate"
	case "types.DateTime":
		return "tables.FieldTypeDateTime"
	case "Option":
		return "tables.FieldTypeOption"
	case "[]byte":
		return "tables.FieldTypeBlob"
	}
	return "tables.FieldTypeText"
}

// keyArgsFrom: the primary key fields' typed values taken from a []any of key values (in key
// order, an option as its number) — the arguments of GetByPK
func keyArgsFrom(structName string, fields []Field, values string) string {
	var args []string
	i := 0
	for _, f := range fields {
		if !f.PrimaryKey {
			continue
		}
		v := fmt.Sprintf("%s[%d]", values, i)
		if f.Type == "Option" {
			args = append(args, fmt.Sprintf("%s%s(%s.(int))", structName, upperFirst(f.Name), v))
		} else {
			args = append(args, fmt.Sprintf("%s.(%s)", v, f.Type))
		}
		i++
	}
	return strings.Join(args, ", ")
}

// The generated table code is one package per table (internal/<package>/<package>_gen.go), so
// a change of one table compiles that table's package and not every table's code (an app's F5
// after a table change). The package backend/generated/tables stays what the base and the
// apps import: tables_gen.go declares every exported name of the table packages again —
// type aliases, constants, variables and functions that call the table package's function
// (real functions, never function variables: Go inlines them) — so gtables.Customer,
// gtables.NewCustomer and gtables.RegisterCustomerLogic work as before. Apps cannot import the
// table packages themselves (Go's internal rule).

// generatedModule: the import path of the generated table code
const generatedModule = "github.com/hansjlachmann/goeasyerp/backend/generated/tables"

// sharedPackage: what the table packages share (CaptionLanguage, CheckLogic)
const sharedPackage = "shared"

// reservedPackageNames: names a table package cannot take — Go's keywords and predeclared
// names, and the names the table code and tables_gen.go import (an import of the same name
// would hide the table package in tables_gen.go). A table whose name is one of them gets
// the suffix "tbl".
var reservedPackageNames = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`break case chan const continue default defer else fallthrough for func go goto if
import interface map package range return select struct switch type var
any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string
uint uint8 uint16 uint32 uint64 uintptr true false iota nil append cap clear close complex copy delete imag
len make max min new panic print println real recover
sql base64 errors fmt slices strconv strings time reflect sort
database apperrors extensions i18n recordid recref flowfilter secrets sift tables types shared`) {
		m[w] = true
	}
	return m
}()

// tablePackageName: the package of a table's generated code — its struct name in lower case
func tablePackageName(structName string) string {
	name := strings.ToLower(structName)
	if reservedPackageNames[name] {
		name += "tbl"
	}
	return name
}

// tablePackageDir: the folder of a table package under the output folder
func tablePackageDir(outDir, pkg string) string {
	return filepath.Join(outDir, "internal", pkg)
}

// facadeDecls: the declarations tables_gen.go repeats for one table package's exported
// names (src: the package's formatted code), and the imports its function signatures use
// (path → name)
func facadeDecls(pkg string, src []byte) (string, map[string]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, pkg+"_gen.go", src, parser.ParseComments)
	if err != nil {
		return "", nil, err
	}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	doc := func(cg *ast.CommentGroup) string {
		if cg == nil {
			return ""
		}
		return text(cg) + "\n"
	}
	byName := map[string]string{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return "", nil, err
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		byName[name] = path
	}
	imports := map[string]string{}
	useImports := func(n ast.Node) {
		ast.Inspect(n, func(m ast.Node) bool {
			if se, ok := m.(*ast.SelectorExpr); ok {
				if id, ok := se.X.(*ast.Ident); ok {
					if path, ok := byName[id.Name]; ok {
						imports[path] = id.Name
					}
				}
			}
			return true
		})
	}

	var b strings.Builder
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if !s.Name.IsExported() {
						continue
					}
					if s.TypeParams != nil {
						return "", nil, fmt.Errorf("%s: generic type %s cannot be aliased", pkg, s.Name.Name)
					}
					comment := s.Doc
					if comment == nil && len(d.Specs) == 1 {
						comment = d.Doc
					}
					fmt.Fprintf(&b, "%stype %s = %s.%s\n\n", doc(comment), s.Name.Name, pkg, s.Name.Name)
				case *ast.ValueSpec:
					keyword := "var"
					if d.Tok == token.CONST {
						keyword = "const"
					}
					for _, n := range s.Names {
						if n.IsExported() {
							fmt.Fprintf(&b, "%s %s = %s.%s\n", keyword, n.Name, pkg, n.Name)
						}
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv != nil || !d.Name.IsExported() {
				continue
			}
			if d.Type.TypeParams != nil {
				return "", nil, fmt.Errorf("%s: generic function %s cannot be repeated", pkg, d.Name.Name)
			}
			useImports(d.Type)
			var params, args []string
			variadic := false
			for _, field := range d.Type.Params.List {
				if _, ok := field.Type.(*ast.Ellipsis); ok {
					variadic = true
				}
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for i := 0; i < count; i++ {
					name := fmt.Sprintf("p%d", len(params))
					params = append(params, name+" "+text(field.Type))
					args = append(args, name)
				}
			}
			call := fmt.Sprintf("%s.%s(%s", pkg, d.Name.Name, strings.Join(args, ", "))
			if variadic {
				call += "..."
			}
			call += ")"
			results := ""
			if d.Type.Results != nil {
				results = " " + text(d.Type.Results)
				call = "return " + call
			}
			fmt.Fprintf(&b, "\n%sfunc %s(%s)%s {\n\t%s\n}\n", doc(d.Doc), d.Name.Name, strings.Join(params, ", "), results, call)
		}
	}
	return b.String(), imports, nil
}

// facadeSource: tables_gen.go — the registry (tablesSrc, from tablesTemplate) with the table
// packages imported and their exported names repeated
func facadeSource(tablesSrc []byte, jobs []genJob) ([]byte, error) {
	imports := map[string]string{}
	var decls strings.Builder
	for _, job := range jobs {
		pkg := job.data.PackageName
		imports[generatedModule+"/internal/"+pkg] = pkg
		d, used, err := facadeDecls(pkg, job.src)
		if err != nil {
			return nil, err
		}
		for path, name := range used {
			imports[path] = name
		}
		decls.WriteString("\n// Table " + strconv.Itoa(job.data.Table.ID) + " " + job.data.Table.Name + "\n\n")
		decls.WriteString(d)
	}
	src := string(tablesSrc)
	marker := "import (\n"
	at := strings.Index(src, marker)
	if at < 0 {
		return nil, fmt.Errorf("tables_gen.go has no import block")
	}
	paths := make([]string, 0, len(imports))
	for path := range imports {
		if !strings.Contains(src[at:at+strings.Index(src[at:], "\n)\n")], strconv.Quote(path)) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var lines strings.Builder
	for _, path := range paths {
		name := imports[path]
		if path[strings.LastIndex(path, "/")+1:] == name {
			fmt.Fprintf(&lines, "\t%q\n", path)
		} else {
			fmt.Fprintf(&lines, "\t%s %q\n", name, path)
		}
	}
	src = src[:at+len(marker)] + lines.String() + src[at+len(marker):] + decls.String()
	return formatWithoutUnusedImports([]byte(src))
}

// writeIfChanged writes a generated file only when its bytes changed, so an unchanged table
// keeps its file as it is
func writeIfChanged(filename string, src []byte) error {
	old, err := os.ReadFile(filename)
	if err == nil && string(old) == string(src) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filename, src, 0o644)
}

// removeStale removes what an earlier run left that this run did not write: table files of
// the former single package in the output folder (all *_gen.go but tables_gen.go), and every
// folder and file under internal/ that is not a package or file of this run — the generator
// owns internal/ completely (a removed table or an uninstalled app leaves nothing behind)
func removeStale(outDir string, written map[string]bool) error {
	old, _ := filepath.Glob(filepath.Join(outDir, "*_gen.go"))
	for _, f := range old {
		if filepath.Base(f) == "tables_gen.go" {
			continue
		}
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	internal := filepath.Join(outDir, "internal")
	dirs, err := os.ReadDir(internal)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, dir := range dirs {
		path := filepath.Join(internal, dir.Name())
		if !dir.IsDir() {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		files, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		kept := 0
		for _, f := range files {
			fp := filepath.Join(path, f.Name())
			if written[fp] {
				kept++
				continue
			}
			if err := os.RemoveAll(fp); err != nil {
				return err
			}
		}
		if kept == 0 {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// tableNameByStruct: every table's name by its struct name (set before the files are
// generated; tests that generate one table leave it empty)
var tableNameByStruct map[string]string

// sourceTableName: the name of the table a FlowField sums or looks up, as a Go string
// literal — the value of its <Table>TableName constant, which another table's package
// cannot refer to; without the map (a test generating one table) the constant
func sourceTableName(sourceTable string) (string, error) {
	structName := toPascalCase(sourceTable)
	if name, ok := tableNameByStruct[structName]; ok {
		return strconv.Quote(name), nil
	}
	if len(tableNameByStruct) > 0 || !tableNamePattern.MatchString(sourceTable) {
		return "", fmt.Errorf("there is no table %q", sourceTable)
	}
	return structName + "TableName", nil
}
