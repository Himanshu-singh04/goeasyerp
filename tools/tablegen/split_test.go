package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A table package takes the struct name in lower case; a name Go or the generated code
// already uses gets the suffix "tbl"
func TestTablePackageName(t *testing.T) {
	for in, want := range map[string]string{
		"Customer":          "customer",
		"GenJournalLine":    "genjournalline",
		"Type":              "typetbl",
		"Tables":            "tablestbl",
		"Shared":            "sharedtbl",
		"Strings":           "stringstbl",
		"CustomerLedgEntry": "customerledgentry",
	} {
		if got := tablePackageName(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// tables_gen.go repeats a table package's exported names: aliases for types, constants and
// variables by name, functions as real functions calling the package's (variadic too); the
// unexported names and methods stay in the package
func TestFacadeDecls(t *testing.T) {
	src := []byte(`package customer

import "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"

// Customer is a record
type Customer struct{ No string }

type customerTrigger func()

const CustomerTableID = 18
const CustomerTableName = "Customer"

var Customer_FieldNo = struct{ No int }{1}

// NewCustomer opens a record
func NewCustomer(from tables.Source) *Customer { return &Customer{} }

func RegisterCustomerLogic(logic any) {}

func Join(sep string, parts ...string) string { return "" }

func (c *Customer) Insert() bool { return true }

func helper() {}
`)
	decls, imports, err := facadeDecls("customer", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// Customer is a record\ntype Customer = customer.Customer",
		"const CustomerTableID = customer.CustomerTableID",
		"const CustomerTableName = customer.CustomerTableName",
		"var Customer_FieldNo = customer.Customer_FieldNo",
		"// NewCustomer opens a record\nfunc NewCustomer(p0 tables.Source) *Customer {\n\treturn customer.NewCustomer(p0)\n}",
		"func RegisterCustomerLogic(p0 any) {\n\tcustomer.RegisterCustomerLogic(p0)\n}",
		"func Join(p0 string, p1 ...string) string {\n\treturn customer.Join(p0, p1...)\n}",
	} {
		if !strings.Contains(decls, want) {
			t.Errorf("missing %q in\n%s", want, decls)
		}
	}
	for _, not := range []string{"customerTrigger", "helper", "Insert", "var New"} {
		if strings.Contains(decls, not) {
			t.Errorf("%q repeated:\n%s", not, decls)
		}
	}
	if imports["github.com/hansjlachmann/goeasyerp/backend/foundation/tables"] != "tables" {
		t.Errorf("imports: %v", imports)
	}
}

// A FlowField names its source table by the literal name (no table package imports another);
// without the table map (one table generated alone) the constant
func TestSourceTableNameLiteral(t *testing.T) {
	old := tableNameByStruct
	defer func() { tableNameByStruct = old }()
	tableNameByStruct = map[string]string{"CustomerLedgerEntry": "Customer Ledger Entry"}
	if got, err := sourceTableName("Customer_Ledger_Entry"); err != nil || got != `"Customer Ledger Entry"` {
		t.Errorf("literal: %s", got)
	}
	if got, err := sourceTableName(`""+x()+Customer`); err == nil {
		t.Errorf("a table that does not exist: %s", got)
	}
	tableNameByStruct = nil
	if got, err := sourceTableName("Customer_Ledger_Entry"); err != nil || got != "CustomerLedgerEntryTableName" {
		t.Errorf("constant: %s", got)
	}
}

// What an earlier run left and this one did not write goes: the former single-package files,
// a removed table's folder, stray files; the files written this run stay
func TestRemoveStale(t *testing.T) {
	out := t.TempDir()
	write := func(rel string) string {
		p := filepath.Join(out, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("customer_gen.go")
	tablesGen := write("tables_gen.go")
	generate := write("generate.go")
	kept := write("internal/customer/customer_gen.go")
	shared := write("internal/shared/shared_gen.go")
	write("internal/customer/old_gen.go")
	write("internal/removedtable/removedtable_gen.go")
	write("internal/stray.txt")

	if err := removeStale(out, map[string]bool{kept: true, shared: true}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{tablesGen, generate, kept, shared} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("removed %s", p)
		}
	}
	for _, rel := range []string{"customer_gen.go", "internal/customer/old_gen.go", "internal/removedtable", "internal/stray.txt"} {
		if _, err := os.Stat(filepath.Join(out, rel)); !os.IsNotExist(err) {
			t.Errorf("left %s", rel)
		}
	}
}

// A generated file whose bytes did not change is not written again
func TestWriteIfChanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "x_gen.go")
	if err := writeIfChanged(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	if err := writeIfChanged(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); !st.ModTime().Equal(past) {
		t.Error("an unchanged file was written again")
	}
	if err := writeIfChanged(p, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "two" {
		t.Errorf("changed file: %q", b)
	}
}
