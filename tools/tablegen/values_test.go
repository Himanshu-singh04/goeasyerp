package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const valuesOrder = `table:
  id: 50001
  app: 11111111-2222-4333-8444-555555555555
  name: XX_Order
  api_name: XX_Order
  fields:
    - {no: 1, name: "no", type: types.Code, length: 20, primary_key: true}
    - {no: 2, name: kind, type: Option, options: ["Cash", "Post Code+City"], default: 1}
    - {no: 3, name: customer_no, type: types.Code, length: 20}
    - {no: 4, name: amount, type: types.Decimal}
    - {no: 5, name: open, type: bool}
    - {no: 6, name: secret, type: types.Text, length: 250, sensitive: true}
  keys:
    - {name: customer, fields: [customer_no, open], sum_index_fields: [amount]}
`

const valuesCustomer = `table:
  id: 50000
  app: 11111111-2222-4333-8444-555555555555
  name: XX_Customer
  fields:
    - {no: 1, name: "no", type: types.Code, length: 20, primary_key: true}
    - {no: 2, name: rate, type: types.Decimal, default: 0.01, validation: {min: 0}}
    - {no: 3, name: days, type: int, default: 5, validation: {max: 365}}
    - {no: 4, name: note, type: types.Text, length: 50, default: "it's"}
    - {no: 5, name: active, type: bool, default: true}
    - no: 6
      name: balance
      type: types.Decimal
      flow_field: true
      calc_formula: Sum
      source_table: XX_Order
      source_field: amount
      flow_filters:
        - {field: customer_no, type: field, value: "no"}
        - {field: kind, type: const, value: 1}
        - {field: open, type: const, value: true}
        - {field: "no", type: const, value: A1}
    - no: 7
      name: order_no
      type: types.Code
      length: 20
      table_relation: {table: XX_Order, field: "no", lookup_columns: [{source: "no"}, {source: amount}], filters: {kind: {const: 0}}}
`

// readValues reads the two definitions as the program does
func readValues(t *testing.T, customer, order string) ([]parsed, map[string]*TableDef, bool) {
	t.Helper()
	dir := t.TempDir()
	var files []string
	for name, text := range map[string]string{"customer.yaml": customer, "order.yaml": order} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return readDefinitions(files, &application{})
}

// The values of a definition become Go code and SQL as values: numbers, quoted texts
func TestDefinitionValuesRendered(t *testing.T) {
	defs, byStruct, failed := readValues(t, valuesCustomer, valuesOrder)
	if failed {
		t.Fatal("the definitions are refused")
	}
	old := tableNameByStruct
	t.Cleanup(func() { tableNameByStruct = old })
	tableNameByStruct = map[string]string{}
	for s, d := range byStruct {
		tableNameByStruct[s] = d.Table.Name
	}
	var src string
	for _, d := range defs {
		resolveFlowFieldSIFT(d.def, byStruct)
		out, err := renderFile("gen", boilerplateTemplate, prepareTemplateData(d.def))
		if err != nil {
			t.Fatal(err)
		}
		src += string(out)
	}
	for _, want := range []string{`Column: "kind", Const: 1}`, `Column: "open", Const: true}`, `Column: "no", Const: "A1"}`,
		`types.MustDecimal("0.01")`, `DEFAULT 'it''s'`, `tables.CheckMax(XXCustomerTableName, "days", t.Days, 365)`, `"Post Code+City"`, `Source:`} {
		if !strings.Contains(src, want) {
			t.Errorf("the code has no %s", want)
		}
	}
}

// No text of a definition becomes code: a value that is not one of its field, a name that is no
// name and a reference to something that does not exist stop the generator (S64)
func TestDefinitionValuesRefused(t *testing.T) {
	code := `'func() int { panic(1) }()'`
	for name, c := range map[string][2]string{
		"decimal default":        {"default: 0.01", `default: "0); SELECT (1"`},
		"whole number default":   {"default: 5", "default: " + code},
		"bool default":           {"type: bool, default: true", "type: bool, default: " + code},
		"lone min":               {"{min: 0}", "{min: " + code + "}"},
		"lone max":               {"{max: 365}", "{max: " + code + "}"},
		"max not whole":          {"{max: 365}", "{max: 1.5}"},
		"line break in text":     {`default: "it's"`, `default: "a\nb"`},
		"quote in text":          {`default: "it's"`, `default: 'a"b'`},
		"backquote in text":      {`default: "it's"`, "default: 'a`b'"},
		"const of an option":     {"type: const, value: 1", "type: const, value: " + code},
		"const of a bool":        {"type: const, value: true", "type: const, value: " + code},
		"flow filter type":       {"type: const, value: 1", "type: raw, value: 1"},
		"flow filter field":      {"{field: kind, type: const", `{field: "1=1 OR kind", type: const`},
		"formula":                {"calc_formula: Sum", "calc_formula: Sum2"},
		"source table":           {"source_table: XX_Order", `source_table: 'XX()+Order'`},
		"unknown source table":   {"source_table: XX_Order", "source_table: Nothing"},
		"source field":           {"source_field: amount", `source_field: "(SELECT 1)"`},
		"unknown source field":   {"source_field: amount", "source_field: nothing"},
		"secret source field":    {"source_field: amount", "source_field: secret"},
		"secret filter field":    {"{field: kind, type: const, value: 1}", "{field: secret, type: const, value: a}"},
		"field name":             {"name: rate", `name: "rate int); --"`},
		"column name":            {"name: rate", `name: rate, db_name: "a b"`},
		"field used twice":       {"name: rate", "name: rate, db_name: days"},
		"type":                   {"type: int", "type: types.Integer"},
		"table name":             {"name: XX_Customer", `name: 'XX"Customer'`},
		"table of another":       {"name: XX_Customer", "name: XX_Customer\n  api_name: XX_Order"},
		"app":                    {"app: 11111111", "app: x1111111"},
		"relation table":         {"{table: XX_Order,", "{table: 'a-b',"},
		"relation field":         {`field: "no", lookup`, `field: "no, x", lookup`},
		"lookup column":          {"{source: amount}", "{source: 'amount+1'}"},
		"lookup of a secret":     {"{source: amount}", "{source: secret}"},
		"search in a secret":     {"{source: amount}", "{source: amount, search: secret}"},
		"relation filter":        {"filters: {kind:", "filters: {'kind=0 OR kind':"},
		"relation on a secret":   {"filters: {kind: {const: 0}}", "filters: {secret: {const: a}}"},
		"order: option text":     {`"Post Code+City"`, `'a"+x()+"b'`},
		"order: api name":        {"api_name: XX_Order", `api_name: 'X"+x()+"'`},
		"order: key name":        {"{name: customer,", `{name: 'x"+x()+"',`},
		"order: key field":       {"fields: [customer_no, open]", "fields: ['customer_no); --', open]"},
		"order: key FlowField":   {"fields: [customer_no, open]", "fields: [nothing]"},
		"order: two keys a name": {"  keys:\n", "  keys:\n    - {name: Customer, fields: [open]}\n"},
	} {
		customer, order := valuesCustomer, valuesOrder
		changed := &customer
		if strings.HasPrefix(name, "order:") {
			changed = &order
		}
		text := strings.Replace(*changed, c[0], c[1], 1)
		if text == *changed {
			t.Fatalf("%s: %q is not in the definition", name, c[0])
		}
		*changed = text
		if _, _, failed := readValues(t, customer, order); !failed {
			t.Errorf("%s: %s accepted", name, c[1])
		}
	}
}
