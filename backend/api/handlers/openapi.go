package handlers

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"

	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	blpages "github.com/hansjlachmann/goeasyerp/backend/business-logic/pages"
	fapps "github.com/hansjlachmann/goeasyerp/backend/foundation/apps"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/pages"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// The API description for integrations (GET /api/openapi.json): an OpenAPI 3.1 document of the
// table API as the caller may use it — the tables the caller may read, the addresses page 919
// API Endpoints lists for each (blpages.TableEndpoints: list, card, insert, modify, delete),
// insert/modify/delete only with those permissions, and a schema per table from its definition.
// Made on every request, so it follows the running version, its installed apps and the
// caller's roles; ?tables=A,B limits it to some tables. Texts are in English (field captions
// as descriptions). The job API (/api/jobs) comes with the routines, reports and functions the
// caller may run (openapi_jobs.go).

// OpenAPIHandler serves the API description
type OpenAPIHandler struct {
	version string
}

// NewOpenAPIHandler creates the handler; version is the running GoEasyERP version
func NewOpenAPIHandler(version string) *OpenAPIHandler {
	return &OpenAPIHandler{version: version}
}

const openAPILanguage = "en-US"

// GetOpenAPI answers GET /api/openapi.json
func (h *OpenAPIHandler) GetOpenAPI(c *fiber.Ctx) error {
	sess := getSession(c)
	if sess == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message(openAPILanguage)))
	}
	language := sess.GetLanguage()

	var names []string
	if raw := strings.TrimSpace(c.Query("tables")); raw != "" {
		for _, name := range strings.Split(raw, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			// unknown, or not readable: the same answer, so the description tells nothing of
			// the tables the caller may not read
			if !openAPITableVisible(sess, name) {
				return c.Status(fiber.StatusNotFound).JSON(apitypes.NewErrorResponse(apperrors.TableNotFound(name).Message(language)))
			}
			names = append(names, name)
		}
	} else {
		for _, name := range gtables.ListTableNames() {
			if openAPITableVisible(sess, name) {
				names = append(names, name)
			}
		}
	}
	return c.JSON(BuildOpenAPI(h.version, sess, names))
}

// openAPITableVisible: a table of the registry, not of a disabled app, the caller may read
func openAPITableVisible(sess *session.Session, name string) bool {
	factory, ok := gtables.GetTableFactory(name)
	if !ok {
		return false
	}
	if !extensions.ObjectEnabled(fapps.Table, factory().GetTableID()) {
		return false
	}
	return sess.HasPermission(name, session.PermRead)
}

// BuildOpenAPI makes the document for the tables (registry names the caller may read)
func BuildOpenAPI(version string, sess *session.Session, tableNames []string) map[string]any {
	names := append([]string(nil), tableNames...)
	sort.Strings(names)

	paths := map[string]any{
		"/api/version": map[string]any{
			"get": map[string]any{
				"operationId": "getVersion",
				"tags":        []string{"System"},
				"summary":     "The running GoEasyERP version",
				"security":    []any{}, // no login needed
				"responses": map[string]any{
					"200": jsonResponse("The version", map[string]any{
						"type": "object",
						"properties": map[string]any{
							"version":  map[string]any{"type": "string"},
							"build":    map[string]any{"type": "integer", "description": "The app build the server runs (0: the base without extension apps)"},
							"debugger": map[string]any{"type": "boolean", "description": "The build runs under the debugger (development container only; left out otherwise)"},
						},
					}),
				},
			},
		},
		"/api/auth/user": map[string]any{
			"get": map[string]any{
				"operationId": "getCurrentUser",
				"tags":        []string{"System"},
				"summary":     "The user the token or session belongs to, and its company",
				"responses": map[string]any{
					"200": jsonResponse("The user", envelope(map[string]any{"type": "object", "additionalProperties": true})),
					"401": refResponse("Unauthorized"),
				},
			},
		},
	}
	schemas := map[string]any{
		"Error": map[string]any{
			"type":     "object",
			"required": []string{"success", "error"},
			"properties": map[string]any{
				"success": map[string]any{"type": "boolean", "const": false},
				"error":   map[string]any{"type": "string", "description": "The message, in the user's language"},
			},
		},
	}
	var tags []any
	tags = append(tags, map[string]any{"name": "System", "description": "Version and the caller"})

	metadata := pages.GetTableMetadata()
	for _, name := range names {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			continue
		}
		table := factory()
		caption := i18n.GetInstance().TableCaption(name, openAPILanguage)
		schemaName := openAPISchemaName(name)
		schemas[schemaName] = tableSchema(name, table)
		tags = append(tags, map[string]any{"name": name, "description": caption})
		for _, endpoint := range blpages.TableEndpoints(name) {
			op, method := tableOperation(name, schemaName, caption, table, metadata, sess, endpoint)
			if op == nil {
				continue
			}
			path := openAPIPath(endpoint.Path)
			item, _ := paths[path].(map[string]any)
			if item == nil {
				item = map[string]any{}
				paths[path] = item
			}
			item[method] = op
		}
	}
	if addJobPaths(paths, schemas, sess, names) {
		tags = append(tags, map[string]any{"name": "Routines", "description": "Running routines, reports and page functions (posting, printing)"})
	}

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "GoEasyERP API",
			"version": version,
			"description": "The API of this GoEasyERP installation, as the caller may use it: the tables " +
				"the caller may read, insert, modify and delete where the caller's roles allow them, and the " +
				"routines, reports and functions the caller may run (posting, printing). " +
				"Send an API token as `Authorization: Bearer gee_…` (see docs/api.md). Every answer is " +
				"`{\"success\": true, \"data\": …}` or `{\"success\": false, \"error\": \"…\"}`.",
			"license": map[string]any{"name": "MIT", "identifier": "MIT"},
		},
		"servers":  []any{map[string]any{"url": "/", "description": "This installation"}},
		"security": []any{map[string]any{"bearerAuth": []string{}}, map[string]any{"cookieAuth": []string{}}},
		"tags":     tags,
		"paths":    paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "gee_<token id>_<secret>",
					"description":  "An API token of an integration user (API Tokens, SUPER users create them)",
				},
				"cookieAuth": map[string]any{
					"type":        "apiKey",
					"in":          "cookie",
					"name":        "openerp_session",
					"description": "The browser's session after logging in",
				},
			},
			"parameters": openAPIParameters(),
			"headers": map[string]any{
				"X-App-Notes": map[string]any{
					"description": "Notes to the user (a number series running out, a credit limit warning): a URL-encoded JSON list of texts",
					"schema":      map[string]any{"type": "string"},
				},
			},
			"responses": openAPIResponses(),
			"schemas":   schemas,
		},
	}
}

// openAPIPath turns page 919's placeholders (<key>) into OpenAPI's ({key})
var openAPIPlaceholder = regexp.MustCompile(`<([a-z_ ]+)>`)

func openAPIPath(path string) string {
	return openAPIPlaceholder.ReplaceAllStringFunc(path, func(m string) string {
		return "{" + strings.ReplaceAll(strings.Trim(m, "<>"), " ", "_") + "}"
	})
}

// openAPISchemaName: a component name (letters, digits, _ . -)
var openAPINameChars = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

func openAPISchemaName(name string) string {
	return openAPINameChars.ReplaceAllString(name, "_")
}

// tableOperation makes the operation of one of the table's addresses, nil when the caller may
// not use it (insert, modify, delete need those permissions)
func tableOperation(name, schemaName, caption string, table ftables.Table, metadata *pages.TableMetadata, sess *session.Session, endpoint blpages.APIEndpoint) (map[string]any, string) {
	ref := map[string]any{"$ref": "#/components/schemas/" + schemaName}
	permissions := gtables.APIEndpoint_Permission
	var op map[string]any
	suffix := endpoint.Path[strings.LastIndex(endpoint.Path, "/")+1:]
	hasKey := strings.Contains(endpoint.Path, "<key>")
	keyText := "The record's primary key: " + keyDescription(table) + ". Several key fields are joined with commas; URL-encode the value."

	switch endpoint.Permission {
	case permissions.Insert:
		if !sess.HasPermission(name, session.PermInsert) {
			return nil, ""
		}
	case permissions.Modify:
		if !sess.HasPermission(name, session.PermModify) {
			return nil, ""
		}
	case permissions.Delete:
		if !sess.HasPermission(name, session.PermDelete) {
			return nil, ""
		}
	}

	switch {
	case endpoint.Method == "GET" && suffix == "list":
		op = map[string]any{
			"operationId": "list_" + schemaName,
			"summary":     "List " + caption + " records",
			"description": "The records in the filters, at most 1,000 at a time (offset/limit, or page/page_size). Without either at most 10,000 records come back, and truncated says when more matched.",
			"parameters": []any{
				paramRef("filters"), paramRef("flow_filters"), paramRef("search"), paramRef("search_fields"),
				paramRef("sort_by"), paramRef("sort_order"), paramRef("offset"), paramRef("limit"), paramRef("page"), paramRef("page_size"),
				paramRef("fields"), paramRef("compact"),
			},
			"responses": map[string]any{
				"200": jsonResponse("The records", envelope(map[string]any{
					"type": "object",
					"properties": map[string]any{
						"records":   map[string]any{"type": "array", "items": ref},
						"total":     map[string]any{"type": "integer", "description": "All records in the filters (with limit)"},
						"offset":    map[string]any{"type": "integer"},
						"page":      map[string]any{"type": "integer"},
						"page_size": map[string]any{"type": "integer"},
						"truncated": map[string]any{"type": "boolean", "description": "true: more records than returned (no limit given)"},
					},
				})),
				"400": refResponse("BadRequest"), "401": refResponse("Unauthorized"), "403": refResponse("Forbidden"), "429": refResponse("TooManyRequests"),
			},
		}
	case endpoint.Method == "GET":
		op = map[string]any{
			"operationId": "get_" + schemaName,
			"summary":     "Get one " + caption + " record",
			"parameters":  []any{paramRef("flow_filters"), paramRef("fields"), paramRef("compact")},
			"responses": map[string]any{
				"200": jsonResponse("The record, with its calculated fields", envelope(ref)),
				"401": refResponse("Unauthorized"), "403": refResponse("Forbidden"), "404": refResponse("NotFound"),
			},
		}
	case endpoint.Method == "POST":
		op = map[string]any{
			"operationId": "insert_" + schemaName,
			"summary":     "Insert a " + caption + " record",
			"description": "The fields are validated in the table's field order, as entered on a page, then the record is inserted with its triggers in one transaction." + autoKeyText(name, metadata),
			"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": ref}}},
			"responses": map[string]any{
				"200": withNotes(jsonResponse("The inserted record", envelope(ref))),
				"400": refResponse("BadRequest"), "401": refResponse("Unauthorized"), "403": refResponse("Forbidden"), "409": refResponse("Conflict"),
			},
		}
	case endpoint.Method == "PUT":
		description := "Send only the fields to change. Each changed field is validated, then the record is modified with its triggers in one transaction. Changing a primary key field renames the record."
		if metadata.IsPosted(name) {
			description = "A posted table: only the fields marked editable can be changed; the others are left as they are."
		}
		op = map[string]any{
			"operationId": "modify_" + schemaName,
			"summary":     "Modify a " + caption + " record",
			"description": description,
			"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": ref}}},
			"responses": map[string]any{
				"200": withNotes(jsonResponse("The modified record", envelope(ref))),
				"400": refResponse("BadRequest"), "401": refResponse("Unauthorized"), "403": refResponse("Forbidden"), "404": refResponse("NotFound"), "409": refResponse("Conflict"),
			},
		}
	case endpoint.Method == "DELETE":
		op = map[string]any{
			"operationId": "delete_" + schemaName,
			"summary":     "Delete a " + caption + " record",
			"description": "The record is deleted with its triggers in one transaction; a record other records still use is refused.",
			"responses": map[string]any{
				"200": withNotes(jsonResponse("Deleted", envelope(map[string]any{}))),
				"400": refResponse("BadRequest"), "401": refResponse("Unauthorized"), "403": refResponse("Forbidden"), "404": refResponse("NotFound"),
			},
		}
		if metadata.IsTypeToDelete(name) {
			op["parameters"] = []any{map[string]any{
				"name": "confirm", "in": "query", "required": true,
				"description": "The record's key again: this table's records are deleted only when it is confirmed",
				"schema":      map[string]any{"type": "string"},
			}}
		}
	default:
		return nil, ""
	}
	op["tags"] = []string{name}
	if hasKey {
		params, _ := op["parameters"].([]any)
		op["parameters"] = append([]any{map[string]any{
			"name": "key", "in": "path", "required": true,
			"description": keyText,
			"schema":      map[string]any{"type": "string"},
		}}, params...)
	}
	return op, strings.ToLower(endpoint.Method)
}

// keyDescription names a table's primary key fields in key order
func keyDescription(table ftables.Table) string {
	var keys []string
	for _, f := range table.GetFields() {
		if f.PrimaryKey {
			keys = append(keys, f.Name)
		}
	}
	return strings.Join(keys, ", ")
}

// autoKeyText: a table whose number comes from a number series
func autoKeyText(name string, metadata *pages.TableMetadata) string {
	if !metadata.IsAutoKey(name) {
		return ""
	}
	return " Leave the number blank to take the next one of the number series."
}

// tableSchema is a table's record: its stored fields and FlowFields (sensitive fields left out)
func tableSchema(name string, table ftables.Table) map[string]any {
	properties := map[string]any{}
	var keys []string
	options := table.GetOptionFields()
	for _, f := range table.GetFields() {
		if f.Sensitive {
			continue
		}
		properties[f.Name] = fieldSchema(name, f, options[f.Name])
		if f.PrimaryKey {
			keys = append(keys, f.Name)
		}
	}
	schema := map[string]any{
		"type":        "object",
		"title":       i18n.GetInstance().TableCaption(name, openAPILanguage),
		"description": "Table " + name + ". Primary key: " + strings.Join(keys, ", ") + ".",
		"properties":  properties,
	}
	if id := table.GetTableID(); id > 0 {
		schema["x-table-no"] = id
	}
	return schema
}

// fieldSchema is one field: its JSON type as the API sends it, its length, options, and what
// cannot be written
func fieldSchema(tableName string, f ftables.FieldInfo, options []string) map[string]any {
	s := map[string]any{}
	notes := []string{}
	switch f.Type {
	case ftables.FieldTypeCode:
		s["type"] = "string"
		notes = append(notes, "A code: stored in capitals.")
	case ftables.FieldTypeText:
		s["type"] = "string"
	case ftables.FieldTypeInteger:
		s["type"] = "integer"
	case ftables.FieldTypeDecimal:
		s["type"] = "string"
		s["pattern"] = `^-?[0-9]+(\.[0-9]+)?$`
		notes = append(notes, "A decimal number, sent as text (\"1234.50\"); insert and modify also take a JSON number.")
	case ftables.FieldTypeBoolean:
		s["type"] = "boolean"
	case ftables.FieldTypeDate:
		s["type"] = "string"
		notes = append(notes, "A date: YYYY-MM-DD, blank \"\"; a closing date is C followed by the date.")
	case ftables.FieldTypeDateTime:
		s["type"] = "string"
		notes = append(notes, "A date and time (RFC 3339), blank \"\".")
	case ftables.FieldTypeOption:
		s["type"] = "integer"
		var values []any
		var names []string
		for i, o := range options {
			values = append(values, i)
			if strings.TrimSpace(o) == "" {
				o = "(blank)"
			}
			names = append(names, o)
		}
		if len(values) > 0 {
			s["enum"] = values
			s["x-enum-varnames"] = names
			notes = append(notes, "An option, by its number: "+optionList(names)+". Insert and modify also take the option's name.")
		}
	case ftables.FieldTypeBlob:
		s["type"] = "boolean"
		s["readOnly"] = true
		notes = append(notes, "A file or picture: true when there is one; read and written through its own address, not here.")
	default:
		s["type"] = "string"
	}
	if f.Length > 0 && (f.Type == ftables.FieldTypeCode || f.Type == ftables.FieldTypeText) {
		s["maxLength"] = f.Length
	}
	if f.PrimaryKey {
		notes = append(notes, "Part of the primary key.")
	}
	if f.Required {
		notes = append(notes, "Required: must have a value when the record is saved (a trigger may fill it).")
	}
	if f.FlowField {
		s["readOnly"] = true
		notes = append(notes, "Calculated (from other tables): read only.")
	} else if f.ReadOnly {
		s["readOnly"] = true
		notes = append(notes, "Set by the system: read only.")
	}
	if f.Masked {
		notes = append(notes, "A secret: never sent back — a stored value reads as "+ftables.MaskedValue+"; send a new value to change it, \"\" clears it.")
	}
	caption := i18n.GetInstance().FieldCaption(tableName, f.Name, openAPILanguage)
	if caption != "" {
		s["title"] = caption
	}
	if len(notes) > 0 {
		s["description"] = strings.Join(notes, " ")
	}
	if f.No > 0 {
		s["x-field-no"] = f.No
	}
	return s
}

func optionList(names []string) string {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = strconv.Itoa(i) + " " + n
	}
	return strings.Join(parts, ", ")
}

func envelope(data map[string]any) map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []string{"success", "data"},
		"properties": map[string]any{
			"success": map[string]any{"type": "boolean", "const": true},
			"data":    data,
		},
	}
}

func jsonResponse(description string, schema map[string]any) map[string]any {
	return map[string]any{
		"description": description,
		"content":     map[string]any{"application/json": map[string]any{"schema": schema}},
	}
}

// withNotes adds the notes header to a successful answer of a write
func withNotes(response map[string]any) map[string]any {
	response["headers"] = map[string]any{"X-App-Notes": map[string]any{"$ref": "#/components/headers/X-App-Notes"}}
	return response
}

func refResponse(name string) map[string]any {
	return map[string]any{"$ref": "#/components/responses/" + name}
}

func paramRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/parameters/" + name}
}

// openAPIResponses are the error answers every table address can give
func openAPIResponses() map[string]any {
	errSchema := map[string]any{"$ref": "#/components/schemas/Error"}
	errResponse := func(description string, headers map[string]any) map[string]any {
		r := jsonResponse(description, errSchema)
		if headers != nil {
			r["headers"] = headers
		}
		return r
	}
	return map[string]any{
		"BadRequest":   errResponse("Refused: a field's value, a filter, or a rule of the table's triggers (the message says which)", nil),
		"Unauthorized": errResponse("No valid token or session: unknown, revoked or expired token, or its user is not active", nil),
		"Forbidden":    errResponse("The caller's roles do not allow it, or the table is a posted table", nil),
		"NotFound":     errResponse("No such record (or table)", nil),
		"Conflict": errResponse("The record exists already, the token's company is not the one asked for (X-Company), or a trigger asks a question (X-App-Question)", map[string]any{
			"X-App-Question": map[string]any{
				"description": "A question a trigger asks (URL-encoded text); nothing was saved. Send the request again with X-App-Answers: 1 (Yes) or 0 (No), several comma-separated in the order asked.",
				"schema":      map[string]any{"type": "string"},
			},
		}),
		"TooManyRequests": errResponse("Too many requests: 300 a minute (an API token: per address); ten failed tokens from one address lock it for 15 minutes", nil),
	}
}

// openAPIParameters are the query parameters of the list and card addresses
func openAPIParameters() map[string]any {
	q := func(name, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "in": "query", "description": description, "schema": schema}
	}
	str := map[string]any{"type": "string"}
	return map[string]any{
		"filters": q("filters", "Filters, a JSON array: [{\"field\": \"no\", \"expression\": \"10000..20000\"}, {\"field\": \"city\", \"expression\": \"Oslo|Bergen\"}]. "+
			"Expressions: a value, a..b, a.., ..b, <, <=, >, >=, <>, | (or), * (any text), '' (blank). Dates as YYYY-MM-DD; Yes/No for check boxes; options by their number.", str),
		"flow_filters":  q("flow_filters", "Filters of the calculated fields, a JSON array: [{\"field\": \"date_filter\", \"expression\": \"2026-01-01..2026-12-31\"}] — e.g. a balance up to a date.", str),
		"search":        q("search", "Text to find (case-insensitive, contains) in the search_fields.", str),
		"search_fields": q("search_fields", "The fields to search, a JSON array: [\"no\", \"name\"].", str),
		"sort_by":       q("sort_by", "A field to sort by (the primary key follows); without it the primary key order.", str),
		"sort_order":    q("sort_order", "asc (default) or desc.", map[string]any{"type": "string", "enum": []string{"asc", "desc"}}),
		"offset":        q("offset", "Records to skip.", map[string]any{"type": "integer", "minimum": 0}),
		"limit":         q("limit", "Records to return, at most 1,000. With limit the answer has total.", map[string]any{"type": "integer", "minimum": 1, "maximum": 1000}),
		"page":          q("page", "The page of page_size records, from 1.", map[string]any{"type": "integer", "minimum": 1}),
		"page_size":     q("page_size", "Records per page, at most 1,000 (instead of offset/limit).", map[string]any{"type": "integer", "minimum": 1, "maximum": 1000}),
		"fields":        q("fields", "A JSON array of field names: the calculated fields to calculate; with compact also the fields to return (the primary key is always returned).", str),
		"compact":       q("compact", "true: no captions in the answer, and with fields only those fields.", map[string]any{"type": "boolean"}),
	}
}

// OpenAPITableSchema is a table's schema as the API description gives it (fields with their
// types, captions, options, key, what cannot be written; no sensitive fields) — the AI agents'
// describe_table. False for an unknown table.
func OpenAPITableSchema(name string) (map[string]any, bool) {
	factory, ok := gtables.GetTableFactory(name)
	if !ok {
		return nil, false
	}
	return tableSchema(name, factory()), true
}
