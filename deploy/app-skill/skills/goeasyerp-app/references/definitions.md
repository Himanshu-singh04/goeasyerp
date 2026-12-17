# Definitions: tables, fields, pages, menus, texts

All YAML. The base's JSON schemas (`backend/schemas/*.schema.json`) know every key. The merge
refuses unknown keys, names that do not exist and numbers outside the app's series. A new table's
or page's file starts with its number; defaults, bounds and filter constants must fit the field's
type; no text has a double quote, backslash, backquote or line break; a FlowField or lookup never
reads a `sensitive` or `masked` field.

| File | Holds |
|------|-------|
| `application.yaml` | id, prefix, number series, the base version needed |
| `custom/tables/<no>-<name>.yaml` | the app's own tables |
| `custom/pages/<no>-<name>.yaml` | the app's own pages |
| `custom/reports/<no>-<name>.yaml` | the layouts of its printed reports ([business-logic.md](business-logic.md#printed-reports)) |
| `tables/<no>-<name>.extend.yaml` | fields added to another table |
| `pages/<no>-<name>.extend.yaml` | fields, sections, columns, buttons added to another page |
| `menus/admin.extend.yaml` | main menu entries |
| `translations/<language>/*.yaml` | texts |

## A table

```yaml example/custom/tables/50200-lx-loyalty-tier.yaml
table:
  id: 50200
  name: "LX_Loyalty_Tier"
  description: "Loyalty Tier: the tier a customer reaches with its points"
  fields:
    - name: code
      no: 50200
      type: types.Code
      db_name: code
      length: 10
      primary_key: true
      required: true
```

- **Types**: `types.Code` (upper case, needs `length`), `types.Text` (`length`), `int`, `bool`,
  `types.Decimal`, `types.Date`, `types.DateTime`, `Option` (with `options: [Active, Closed]`),
  `"[]byte"` (a picture or file).
- **Amounts** are `types.Decimal` with `precision: 18` and `scale: 2` (the digits stored). Give an
  amount in local currency a name ending in `_lcy`.
- **Checks the definition makes**, so never write them in Go: `required: true`, `length`,
  `validation: {min: 0, max: 100}`, `table_relation`, `date_formula: true` (a Code field).
- **Other keys**: `default:`, `decimal_places: "2:5"`, `editable: false` (only business logic
  sets it: every page shows it read-only and the API never writes it).
- **Names** are lower case with underscores. The Go field is the name with a capital first
  letter: `min_points` → `rec.Min_points`.
- **An option's order is its stored value**: add new options at the end, never reorder them.

A FlowField is calculated from another table, not stored:

```yaml example/custom/tables/50200-lx-loyalty-tier.yaml
    - name: no_of_customers
      no: 50204
      type: int
      flow_field: true
      calc_formula: Count
      source_table: Customer
      source_field: no
      flow_filters:
        - field: lx_tier_code
          type: field
          value: code
```

`calc_formula` is `Sum`, `Count`, `Exist` or `Lookup`. `field` is the source table's field, `value`
this table's field.

## Fields on another table

```yaml example/tables/18-customer.extend.yaml
extends_table: Customer
fields:
  - name: lx_points
    no: 50200
    type: int
    db_name: lx_points
    editable: false
    validation: {min: 0}
  - name: lx_tier_code
    no: 50201
    type: types.Code
    db_name: lx_tier_code
    length: 10
    table_relation: {table: LX_Loyalty_Tier, field: code}
```

A field the user enters on a document is not carried to the posted document by itself unless
the posted table has a field with the same number and type: add it there too, with the same
`no`, when it must be kept.

A relation to G/L Account offers posting accounts only:
`table_relation: {table: G_L_Account, field: no, filters: {account_type: {const: 0}}}`.

## Pages

A list (`type: List`) has `layout.repeater.fields`, a card (`type: Card`) `layout.sections`. A
small code table needs only an editable list:

```yaml example/custom/pages/50200-lx-loyalty-tiers.yaml
page:
  id: 50200
  type: List
  name: LX Loyalty Tiers
  source_table: LX_Loyalty_Tier
  caption: Loyalty Tiers
  editable: true
```

Give a list the user enters records in the actions New, Edit and Delete, with the base's names and
keys; without them the buttons are missing:

```yaml example/custom/pages/50200-lx-loyalty-tiers.yaml
  actions:
    - name: New
      image: New
      shortcut: Alt+N
      promoted: true
    - name: Edit
      image: Edit
      shortcut: Ctrl+E
      promoted: true
    - name: Delete
      image: Delete
      shortcut: Ctrl+D
      promoted: true
```

Adding to a page of the base:

```yaml example/pages/21-customer-card.extend.yaml
extends: Customer Card
layout:
  sections:
    - name: Loyalty
      caption: Loyalty
      after: Payments
      fields:
        - source: lx_points
          editable: false
        - source: lx_tier_code
        - source: lx_points_to_next_tier
          calculated: true
          type: int
actions:
  - name: Add Loyalty Points
    in: Customer
    run_object: "table:Customer.LxAddPoints"
  - name: Next Loyalty Tiers
    in: Customer
    run_page: 50200
    run_page_params: {points: lx_points}
```

- A field with `calculated: true` and a `type:` is not in the table: the page's
  `OnAfterGetRecord` trigger fills it (business-logic.md, Page triggers). Its caption is in
  `pages.yaml`, per page it is on.
- `run_page_params` gives the opened page parameters from the record's fields, read by its
  `OnOpenPage` trigger.

- `extends` takes the page's name or number. Sales Orders and Purchase Orders are names of two
  pages each: use the number.
- `after:` / `before:` name a field by its `source`, a section, action or menu entry by its
  `name`. Naming an existing section adds fields to it.
- `in:` puts an action into a menu button of the page.
- `promoted: true` gives an action a button of its own; without it the action is in the page's
  Actions menu. `image:` names its icon, as on the base's pages.
- An action does one thing: `run_page: <no>` or `run_object:` with `"table:<Table>.<Function>"`,
  `"report:<no>"` or `"codeunit:<no>"` (a routine).

**Shortcuts.** Every action that is not inside a menu button needs a `shortcut:`, written
`Ctrl+Alt+Shift+Key` in that order. An action name has the same key on every page. Browser keys
and the pages' own keys are refused, and so are new `Ctrl+Alt+<letter>` keys (AltGr). Search the
base's page for the key first; `Alt+Shift+<letter>` is often free, except
`Alt+Shift+X`.

## The main menu

```yaml example/menus/admin.extend.yaml
extends: admin.yaml
items:
  - in: [Sales, Setup]
    name: Loyalty Tiers
    page_id: 50200
  - in: [Sales, Activities]
    name: Update Loyalty Tiers
    run_object: "report:50200"
  - in: [Sales, Reports]
    name: Loyalty List
    run_object: "report:50201"
  - in: [Sales, Activities]
    name: Start Loyalty Year
    run_object: "codeunit:50200"
```

## Texts

A key is the name in lower case with every run of other characters as one `_`: "LX Loyalty
Tiers" → `lx_loyalty_tiers`.

| File | Keys |
|------|------|
| `tables.yaml` | `tables.<table>.caption`, `.fields.<field>`, `.options.<field>.<value>` |
| `pages.yaml` | `pages.<page name>.caption`, `.fields.<calculated field>` |
| `common.yaml` | `common.actions.<action>`, `common.sections.<section>`, `common.menu.<entry>` |
| `messages.yaml` | `messages.<KEY>`, read by the Go code |
| `reports.yaml` | `reports."<no>".caption`, `.options.<option>`, `.texts.<KEY>` |
| `codeunits.yaml` | `codeunits."<no>".caption`, `.texts.<KEY>` of a routine |

A key the base already has is refused: leave out the caption of an action or section name the
base uses already. The text check (test-and-release.md) lists what is missing, with YAML to
paste.
