package schemas

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Check validates a YAML file against the schema with the name: its problems (a key the schema
// does not know, a value of another type …), each with the place in the file; none: valid
func Check(name string, data []byte) ([]string, error) {
	raw, ok := Get(name)
	if !ok {
		return nil, fmt.Errorf("there is no schema %s", name)
	}
	var s map[string]interface{}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var doc interface{}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	problems := (&validator{root: s}).check(s, doc, "")
	sort.Strings(problems)
	return problems, nil
}

// validator: the part of JSON Schema the generated schemas use
type validator struct {
	root map[string]interface{}
}

func (v *validator) resolve(s map[string]interface{}) map[string]interface{} {
	for {
		ref, ok := s["$ref"].(string)
		if !ok {
			return s
		}
		defs, _ := v.root["$defs"].(map[string]interface{})
		next, _ := defs[strings.TrimPrefix(ref, "#/$defs/")].(map[string]interface{})
		if next == nil {
			return map[string]interface{}{"not": "unresolved " + ref}
		}
		s = next
	}
}

// check: the problems of a value against a schema (path: where it is)
func (v *validator) check(s map[string]interface{}, value interface{}, path string) []string {
	s = v.resolve(s)
	if msg, ok := s["not"].(string); ok {
		return []string{path + ": " + msg}
	}
	if options, ok := s["anyOf"].([]interface{}); ok {
		for _, o := range options {
			if len(v.check(o.(map[string]interface{}), value, path)) == 0 {
				return nil
			}
		}
		return []string{path + ": matches none of the choices"}
	}
	if values, ok := s["enum"].([]interface{}); ok && value != nil {
		found := false
		for _, e := range values {
			if fmt.Sprint(e) == fmt.Sprint(value) {
				found = true
			}
		}
		if !found {
			return []string{fmt.Sprintf("%s: %v is not one of %v", path, value, values)}
		}
	}
	typ, _ := s["type"].(string)
	if value == nil {
		return nil // an empty value (key:) — YAML's null
	}
	switch typ {
	case "object":
		m, ok := value.(map[string]interface{})
		if !ok {
			return []string{fmt.Sprintf("%s: an object expected, not %T", path, value)}
		}
		var problems []string
		props, _ := s["properties"].(map[string]interface{})
		for _, req := range asStrings(s["required"]) {
			if _, ok := m[req]; !ok {
				problems = append(problems, path+": "+req+" is missing")
			}
		}
		for key, child := range m {
			childPath := path + "." + key
			if p, ok := props[key].(map[string]interface{}); ok {
				problems = append(problems, v.check(p, child, childPath)...)
				continue
			}
			switch extra := s["additionalProperties"].(type) {
			case bool:
				if !extra {
					problems = append(problems, childPath+": unknown key")
				}
			case map[string]interface{}:
				problems = append(problems, v.check(extra, child, childPath)...)
			}
		}
		return problems
	case "array":
		list, ok := value.([]interface{})
		if !ok {
			return []string{fmt.Sprintf("%s: a list expected, not %T", path, value)}
		}
		var problems []string
		items, _ := s["items"].(map[string]interface{})
		for i, child := range list {
			if items != nil {
				problems = append(problems, v.check(items, child, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
		return problems
	case "string":
		if _, ok := value.(string); !ok {
			return []string{fmt.Sprintf("%s: a text expected, not %v", path, value)}
		}
	case "integer":
		if _, ok := value.(int); !ok {
			return []string{fmt.Sprintf("%s: a whole number expected, not %v", path, value)}
		}
	case "number":
		switch value.(type) {
		case int, float64:
		default:
			return []string{fmt.Sprintf("%s: a number expected, not %v", path, value)}
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return []string{fmt.Sprintf("%s: true or false expected, not %v", path, value)}
		}
	}
	return nil
}

func asStrings(v interface{}) []string {
	list, _ := v.([]interface{})
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	return out
}
