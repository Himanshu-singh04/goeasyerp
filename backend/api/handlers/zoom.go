package handlers

import (
	"sort"

	"github.com/gofiber/fiber/v2"

	apitypes "github.com/hansjlachmann/goeasyerp/backend/api/types"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/extensions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
)

// zoomField is one field of a record as Zoom shows it: its number, database name, caption in the
// user's language, type and value. Class tells a stored field ("") from a FlowField ("flow_field",
// calculated) and a FlowFilter field ("flow_filter", its filter expression).
type zoomField struct {
	No            int         `json:"no"`
	Name          string      `json:"name"`
	Caption       string      `json:"caption"`
	Type          string      `json:"type"`
	Class         string      `json:"class,omitempty"`
	PrimaryKey    bool        `json:"primary_key,omitempty"`
	DecimalPlaces string      `json:"decimal_places,omitempty"`
	Value         interface{} `json:"value"`
}

// zoomTableFields is implemented by every generated table: its fields with the app that adds them
type zoomTableFields interface {
	TableFields() *ftables.TableFields
}

// zoomFlowFilters is implemented by generated tables with FlowFilter fields: the filters set
type zoomFlowFilters interface {
	FlowFilterExpressions() []ftables.FieldFilter
}

// GetZoom returns every field of one record in field-number order (classic Zoom): stored fields,
// FlowFields calculated with the FlowFilters of the request (flow_filters, as /card takes them)
// and the FlowFilter fields with their filter. Sensitive and masked fields and the fields of a
// disabled extension app are left out; a picture is Yes/No as in every table answer. Read
// permission on the table (the permission middleware) and the row restriction apply.
// GET /api/tables/:table/zoom/:id (and /zoom: a setup table's single record)
func (h *TablesHandler) GetZoom(c *fiber.Ctx) error {
	tableName := c.Params("table")
	id := c.Params("id")
	sess := getSession(c)
	if sess == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(apitypes.NewErrorResponse(apperrors.NoActiveSession().Message("en-US")))
	}
	company := sess.GetCompany()
	language := sess.GetLanguage()
	ts := i18n.GetInstance()
	tableCaption := ts.TableCaption(tableName, language)

	table, err := h.getTable(tableName, company)
	if err != nil {
		return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.TableNotFound(tableName).Message(language)))
	}
	if id == "" && table.IsSetupTable() {
		h.ensureSetupRecord(tableName, company)
	}
	if !table.Get(parseRecordKey(id, table)) || !rowAllowed(table, tableName, sess) {
		return c.Status(404).JSON(apitypes.NewErrorResponse(apperrors.RecordNotFound(tableCaption, id).Message(language)))
	}
	if err := applyFlowFilters(c, table); err != nil {
		return c.Status(400).JSON(apitypes.NewErrorResponse(err.Error()))
	}

	// The fields of a disabled app, by the generated field list (FlowFields included)
	disabled := map[string]bool{}
	if tf, ok := table.(zoomTableFields); ok {
		for _, f := range tf.TableFields().Fields {
			if f.App != "" && !extensions.Enabled(f.App) {
				disabled[f.Info.Name] = true
			}
		}
	}

	var flowFields []string
	for _, name := range table.GetFlowFields() {
		if !disabled[name] {
			flowFields = append(flowFields, name)
		}
	}
	if len(flowFields) > 0 {
		table.CalcFields(flowFields...)
	}

	values := ftables.PublicMap(table)
	options := optionCaptions(tableName, table, language)
	fields := make([]zoomField, 0, len(values))
	for _, f := range table.GetFields() {
		if f.Sensitive || f.Masked || disabled[f.Name] {
			continue
		}
		zf := zoomField{
			No:            f.No,
			Name:          f.Name,
			Caption:       ts.FieldCaption(tableName, f.Name, language),
			Type:          string(f.Type),
			PrimaryKey:    f.PrimaryKey,
			DecimalPlaces: f.DecimalPlaces,
			Value:         values[f.Name],
		}
		if f.FlowField {
			zf.Class = "flow_field"
		}
		fields = append(fields, zf)
	}

	// FlowFilter fields: the filter set (by the request's flow_filters), else blank
	if tf, ok := table.(zoomTableFields); ok {
		set := map[string]string{}
		if ff, ok := table.(zoomFlowFilters); ok {
			for _, f := range ff.FlowFilterExpressions() {
				set[f.Field] = f.Expression
			}
		}
		for _, f := range tf.TableFields().FlowFilters {
			if disabled[f.Name] {
				continue
			}
			fields = append(fields, zoomField{
				No:      f.No,
				Name:    f.Name,
				Caption: ts.FieldCaption(tableName, f.Name, language),
				Type:    string(f.Type),
				Class:   "flow_filter",
				Value:   set[f.Name],
			})
		}
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].No < fields[j].No })

	return c.JSON(apitypes.NewSuccessResponse(fiber.Map{
		"table":   tableCaption,
		"fields":  fields,
		"options": options,
	}))
}
