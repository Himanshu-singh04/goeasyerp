# The GoEasyERP API

Outside programs read and write GoEasyERP's data through the **table API**: every table has the
same addresses to list, read, insert, modify and delete its records. They post and print through
the **job API** (see [Running routines](#running-routines)). The same business rules apply as on
the pages: field checks, the tables' triggers, number series, permissions.

## Getting access

An integration calls the API with an **API token** of an integration user. A token belongs to one
user and one company, and can do what that user's roles allow there, nothing more. How to set
one up (role, permissions, user, token): [Integration users and API tokens](operations.md#integration-users-and-api-tokens).

Send the token in every request:

```
Authorization: Bearer gee_<token id>_<secret>
```

## The API description (OpenAPI)

`GET /api/openapi.json` gives an [OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0) description
of the API **as the caller may use it**:

- only the tables the caller may read, with insert, modify and delete only where the caller's
  roles allow them;
- a schema per table from its definition: the fields with their types, lengths, options,
  whether they are part of the primary key, required, or read only (calculated fields and
  fields the system sets), and the field captions as titles. Secret fields (password hashes) are
  left out;
- the routines, reports and page functions the caller may run, with the job API that runs them;
- the version of the server that answers it, with its installed apps.

Load it into a tool that reads OpenAPI (Postman, Insomnia, an n8n HTTP node, a client generator)
to see the addresses and fields. The whole description is large (a few MB for a user who may
read every table). Ask for the tables you need with `tables`:

```bash
curl -H "Authorization: Bearer gee_…" \
  "https://erp.example.com/api/openapi.json?tables=Vendor,Purchase_Header,Purchase_Line" \
  -o goeasyerp-openapi.json
```

A table named in `tables` that does not exist, or that the caller may not read, answers 404.
**API Endpoints** (Administration) lists the same addresses on a page.

## Addresses

| Method | Address | Permission | What it does |
| --- | --- | --- | --- |
| GET | `/api/tables/<table>/list` | read | The records in the filters |
| GET | `/api/tables/<table>/card/<key>` | read | One record, with its calculated fields |
| POST | `/api/tables/<table>/insert` | insert | Insert a record |
| PUT | `/api/tables/<table>/modify/<key>` | modify | Change a record's fields |
| DELETE | `/api/tables/<table>/delete/<key>` | delete | Delete a record |

- `<table>` is the table's API name (`Vendor`, `Purchase_Header`, `G_L_Account`), as in the
  description and on API Endpoints.
- `<key>` is the record's primary key. A key of several fields is its values joined by commas,
  in key order: a purchase order line is `1,PO000012,10000` (document type, document no., line
  no.). URL-encode the key.
- A setup table (General Ledger Setup, Sales & Receivables Setup …) has one record and no key:
  `/card` and `/modify`.
- Ledger entries and registers are written by posting only: they have no insert or delete, and
  modify changes only the few fields users may change on them (a customer entry's Due Date, On
  Hold …).

## Values

| Field type | In JSON | Example |
| --- | --- | --- |
| Code, Text | string | `"V00010"` — codes are stored in capitals |
| Decimal | string with a point | `"1234.50"` (insert and modify also take a number) |
| Integer | number | `10000` |
| Boolean | true / false | `true` |
| Option | its number | `1` (the description names each number) |
| Date | `YYYY-MM-DD`, blank `""` | `"2026-12-05"`; a closing date is `"C2026-12-31"` |
| DateTime | RFC 3339, blank `""` | `"2026-12-05T14:30:00Z"` |

Picture and file fields are `true` when there is one; they have their own addresses.

## Reading

`/list` takes these query parameters (JSON values URL-encoded, e.g. with `curl -G --data-urlencode`):

- `filters`: `[{"field": "no", "expression": "V00010..V00090"}]`. Expressions as in the filter
  pane: a value, `a..b`, `a..`, `..b`, `<`, `<=`, `>`, `>=`, `<>`, `|` (or), `*` (any text),
  `''` (blank). Dates as `YYYY-MM-DD`, Yes/No fields as `true`/`false`, options by number.
- `flow_filters`: filters of the calculated fields, e.g. a balance up to a date:
  `[{"field": "date_filter", "expression": "..2026-12-31"}]`.
- `search` and `search_fields`: text to find (contains, any case) in the fields listed.
- `sort_by` and `sort_order` (`asc`, `desc`).
- `offset` and `limit`, or `page` and `page_size`: at most 1,000 records a time; `data.total` is
  the number of all records in the filters. Without them at most 10,000 come back, and
  `data.truncated` says when more matched.
- `compact=true` with `fields=["no","name","balance_lcy"]`: only those fields (and the primary
  key), without the captions the pages need. Recommended for integrations.

```bash
curl -G -H "Authorization: Bearer gee_…" https://erp.example.com/api/tables/Vendor/list \
  --data-urlencode compact=true \
  --data-urlencode 'fields=["no","name","balance_lcy"]' \
  --data-urlencode 'filters=[{"field":"blocked","expression":"false"}]' \
  --data-urlencode limit=100
```

## Writing

Insert and modify take the record's fields as a JSON object. Each field sent is validated as if
it were typed on a page, in the table's field order, so a field's rules can fill others (a
vendor number fills the order's address, payment terms and currency). Then the record is saved
with its triggers, in one transaction. Modify needs only the fields to change; changing a
primary key field renames the record.

```bash
curl -X POST -H "Authorization: Bearer gee_…" -H "Content-Type: application/json" \
  https://erp.example.com/api/tables/Purchase_Header/insert \
  -d '{"document_type": 2, "buy_from_vendor_no": "V00010", "vendor_invoice_no": "INV-4711"}'
```

A blank number on a table with a number series (customers, vendors, items, documents …) takes
the next number of the series. The answer holds the saved record, with what the triggers filled.

## Answers

Every answer is JSON: `{"success": true, "data": …}` or `{"success": false, "error": "…"}`. The
message is in the user's language.

| Status | Meaning |
| --- | --- |
| 200 | Done |
| 400 | Refused: a field's value, a filter, or a rule of the table (the message says which) |
| 401 | No valid token: unknown, revoked or expired, or its user is not active |
| 403 | The user's roles do not allow it, or the table is a posted one |
| 404 | No such record or table |
| 409 | The record exists already; the token's company is not the one in `X-Company`; or a question (below) |
| 413 | The request is larger than 8 MB |
| 415 | The body is compressed (`Content-Encoding`): send it as it is |
| 429 | Too many requests: 300 a minute per address; ten failed tokens from one address lock it for 15 minutes (a correct token still works) |

**Questions.** A rule that would ask the user a question (for example whether to change the lines
when an order's vendor changes) answers 409 with the question in the header `X-App-Question`
(URL-encoded text). Nothing is saved. Send the same request again with `X-App-Answers: 1` (Yes)
or `0` (No); several answers comma-separated, in the order the questions came.

**Notes.** A message the user would see as a note (a number series running out, a credit limit
warning) comes in the header `X-App-Notes` (a URL-encoded JSON list of texts) of a successful
answer.

## Running routines

Posting, printing and the other functions of the pages are **routines**, **reports** and **page
functions**, run through the job API the pages use. They run as the token's user, with the same
rules as from a page:

| What | Request | Permission |
| --- | --- | --- |
| A routine | `{"codeunit_id": 91, "record": {…}}` | Execute on the routine |
| A report | `{"report_id": 406, "record": {…}}` | Execute on the report |
| A page function | `{"function": "table:Purch_Inv_Header.PrintRecords", "record": {…}}` | Modify on its table (a print function: Read, and Execute on the reports it prints) |

The description lists the routines and reports the caller may run, each with the table its
record comes from, and the functions of the tables it describes (`?tables=` limits them too).
Grant Execute in the role's permissions: Object Type Routine or Report, Object ID.

`record` names the record by its key fields; the routine reads the stored record. `filters`,
`fixed_filters` and `selection` (`{"keys": […]}` or `{"all": true}`) give it the records of a
list to work on, as a list page does (a journal's batch, the documents to batch-post).

### The flow

1. `POST /api/jobs/start`. A run that ends within 2 seconds without asking anything answers
   with its result: `{"success": true, "data": {"success": true, "message": "…", "data": …}}`.
   Otherwise the answer is `{"data": {"job_id": "…"}}`.
2. `GET /api/jobs/<job_id>/events` streams the job's events (Server-Sent Events, `event: progress`,
   the data JSON). Events sent before the stream is opened are kept.
3. Answer what the routine asks with `POST /api/jobs/<job_id>/confirm`:
   - `confirm` (a question, `message`): `{"confirm_id": "…", "response": true}`;
   - `request_input` (a request page or a choice; `data.fields` describes the fields):
     `{"confirm_id": "…", "values": {"<field>": "<value>"}}` — dates `YYYY-MM-DD`, choices by
     their number from 1, a data item's filters as `"filters:<data item>"`, a printed report's
     output as `"_output": "pdf"`; `{}` cancels;
   - `run_page` (the routine opens a page and waits): `{"confirm_id": "…", "values": {"action": "LookupCancel"}}`.
   A question not answered within 5 minutes is answered No.
4. The last event has `"completed": true`: with `error` when the run failed (nothing it did is
   saved), else its `message` and `data` — a printed report's `pdf` (base64) and `filename`, a
   file the routine wrote (`file`, `filename`), `open_page` (the record it made, as a page would
   open it).

`notify` events carry notes (`message`); `POST /api/jobs/<job_id>/cancel` cancels a job. A file
for an upload field goes up with `POST /api/jobs/<job_id>/uploads` and
`PUT /api/jobs/<job_id>/uploads/<upload_id>?offset=<bytes sent>` before the field is answered
with its `upload_id`. A user runs a few routines at once at most (429 for more).

### Example: post a purchase invoice and print it

```bash
# start routine 91 Purch.-Post (Yes/No) on the invoice
curl -X POST -H "Authorization: Bearer gee_…" -H "Content-Type: application/json" \
  https://erp.example.com/api/jobs/start \
  -d '{"codeunit_id": 91, "record": {"document_type": 2, "no": "PINV000003"}}'
# → {"success": true, "data": {"job_id": "8f1c…"}}

# follow it: the routine asks whether to post
curl -N -H "Authorization: Bearer gee_…" https://erp.example.com/api/jobs/8f1c…/events
# event: progress
# data: {"event_type": "confirm", "confirm_id": "c1", "message": "Do you want to post the Invoice?", …}

# answer Yes (from a second connection, the stream stays open)
curl -X POST -H "Authorization: Bearer gee_…" -H "Content-Type: application/json" \
  https://erp.example.com/api/jobs/8f1c…/confirm -d '{"confirm_id": "c1", "response": true}'

# the stream ends with the result: the posted invoice in data.open_page.key
# data: {"completed": true, "data": {"open_page": {"page_id": 138, "key": "PI000152"}}, …}
```

Printing the posted invoice runs its reports with their request page, answered with the PDF as
the output:

```bash
curl -X POST … https://erp.example.com/api/jobs/start \
  -d '{"function": "table:Purch_Inv_Header.PrintRecords", "record": {"no": "PI000152"}}'
# events: request_input (confirm_id r1, data.printed true) → answer
curl -X POST … https://erp.example.com/api/jobs/<job_id>/confirm \
  -d '{"confirm_id": "r1", "values": {"_output": "pdf"}}'
# the last event: data.pdf (base64) and data.filename
```

Document attachments have their own addresses, listed on API Endpoints; they are not in the
description yet.
