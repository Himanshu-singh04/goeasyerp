<p align="center">
  <img src="goeasyerp-brand/goeasyerp-wordmark-slate.svg" alt="GoEasyERP" height="64">
</p>

<p align="center">
  <strong>Open-source ERP for small businesses, built in Go.</strong><br>
  Finance, sales, purchasing, inventory, resources, projects and fixed assets in one system.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-MIT-F2A900" alt="Licence: MIT"></a>
  <a href="https://github.com/hansjlachmann/goeasyerp/releases"><img src="https://img.shields.io/github/v/release/hansjlachmann/goeasyerp?color=1F2933" alt="Latest release"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/hansjlachmann/goeasyerp?color=1F2933" alt="Go version"></a>
</p>

<p align="center">
  <a href="https://goeasyerp.org">Website</a> ·
  <a href="https://goeasyerp.org/demo/">Live demo</a> ·
  <a href="https://www.youtube.com/watch?v=PDqZt30Qk_w">GoEasyERP in 4 minutes (video)</a> ·
  <a href="https://goeasyerp.org/docs/">Documentation</a>
</p>

<p align="center">
  <img src="docs/images/sales-order.png" alt="A sales order in GoEasyERP" width="900">
</p>

## Why GoEasyERP

- **No licence fees.** GoEasyERP is free under the MIT licence, with no charge per user or per company.
- **Your data stays yours.** It lives in your own PostgreSQL or SQLite database, on hardware or a cloud account you choose.
- **Made for the keyboard.** Posting, navigation, switching company and searching the menu all have shortcuts, so daily work goes fast.
- **Light on hardware.** A single Go program serves the application, and the [live demo runs on a Raspberry Pi 5](https://goeasyerp.org/blog/demo-on-raspberry-pi/).
- **Runs where containers run.** Ready-made images for amd64 and arm64 run with Docker Compose on one server, on Kubernetes, or with any cloud provider that hosts containers, such as Azure, AWS and Google Cloud.
- **Extend without changing the base.** Your own tables, pages and business logic go into separate extension apps.

## Features

| Module | What is built |
|---|---|
| **General Ledger** | Chart of accounts, general and recurring journals, bank accounts and reconciliation, VAT/sales tax with settlement, budgets, account schedules, multiple currencies, dimensions, accounting periods, consolidation business units, Intrastat |
| **Sales** | Customers, quotes, blanket orders, orders, invoices and credit memos with posting and posting preview, shipments, cash receipts, reminders and finance charge memos, aged receivables, customer statements |
| **Purchases** | Vendors, quotes, blanket orders, orders, invoices and credit memos with posting and posting preview, receipts, payment journals, requisition worksheets, aged payables |
| **Items & Inventory** | Items, locations, bins, units of measure, item, transfer and physical inventory journals, bills of materials, reservations, inventory valuation, serial numbers |
| **Resources** | Resources and resource groups, capacity, journals, work types, costs and prices |
| **Projects** | Projects with phases, tasks and steps, budgets, journals, actual-to-budget and billing reports |
| **Assets & Depreciation** | Fixed assets, depreciation books and tables, fixed asset journals, insurance, maintenance |
| **Administration** | Several companies in one installation, users, roles and permissions, job queue, email (SMTP), interface in English, Danish and Norwegian, themes, configurable menus, extension apps |

In every module, **Navigate** finds all entries and documents linked to a posting. Every journal is checked to balance before it posts.

## Quick start

All you need is Docker: Docker Desktop on Windows or macOS, or Docker Engine on Linux.

**Windows** (PowerShell, when Docker Desktop shows "Engine running"):

```powershell
irm https://raw.githubusercontent.com/hansjlachmann/goeasyerp/main/scripts/goeasyerp.ps1 | iex
```

**Linux, macOS, WSL:**

```bash
curl -fsSL https://raw.githubusercontent.com/hansjlachmann/goeasyerp/main/scripts/goeasyerp.sh | sh
```

After 2–3 minutes, open http://localhost:8000 and create the first user with the setup token the script shows. Run the same line again to upgrade.

**Is it safe to run?** A line like this runs a script from the internet with your rights, so it's fair to check it first. Both scripts are public ([`goeasyerp.ps1`](scripts/goeasyerp.ps1), [`goeasyerp.sh`](scripts/goeasyerp.sh)) and do the same:

- they need no administrator rights and install no software, and stop if Docker is missing;
- they write only in one folder of their own (`C:\GoEasyERP` on Windows, `~/goeasyerp` elsewhere): a settings file with new random secrets, the compose file and backups;
- they download only from GitHub: the compose file from this repository and the container images that this project's public CI builds from the source code.

GoEasyERP then answers on `localhost:8000` only, so other computers can't reach it. To read the script before it runs, or to install without it, see [docs/installation.md](docs/installation.md); it also covers Windows Server and servers for several users.

## Documentation

- Installation: [Windows](https://goeasyerp.org/docs/installation-windows/) · [Linux and macOS](https://goeasyerp.org/docs/installation-linux-macos/) · [Kubernetes](https://goeasyerp.org/docs/installation-kubernetes/) · [all options](docs/installation.md)
- Running a server (HTTPS, backups): [docs/operations.md](docs/operations.md)
- Demo data: [docs/demo-data.md](docs/demo-data.md)
- API for integrations (API tokens, OpenAPI description): [docs/api.md](docs/api.md)
- AI agents (sales orders and purchase invoices from e-mail): [docs/ai-agents.md](docs/ai-agents.md)
- Extension apps: [EXTENSIONS.md](EXTENSIONS.md)
- Database migrations: [docs/migrations.md](docs/migrations.md)
- All guides: [goeasyerp.org/docs](https://goeasyerp.org/docs/)

## Development

Backend in Go, frontend in SvelteKit (Svelte 5) with Tailwind CSS. Tables, pages and menus are defined in YAML, and the table code is generated from the definitions.

### Project structure

```
openerp/
├── cmd/api-server/      # Go API server entry point
├── backend/
│   ├── api/             # HTTP handlers, middleware, server
│   ├── definitions/     # Table, page and menu definitions (YAML)
│   ├── generated/       # Code generated from the table definitions (never edit)
│   ├── business-logic/  # Table triggers, routines, migrations
│   └── foundation/      # Core framework (types, database, i18n, etc.)
├── frontend/            # SvelteKit frontend
├── tools/tablegen/      # Code generation tool
└── translations/        # Interface languages (en-US, da-DK, nb-NO)
```

### Build and run

```bash
# API server (from the project root)
go run ./cmd/api-server

# Frontend
cd frontend && npm install && npm run dev

# Regenerate table code after changing a table YAML
go generate ./backend/generated/tables

# Format, check and tidy
go fmt ./... && go vet ./... && go mod tidy
```

A production build of the frontend is `npm run build` in `frontend/`, and the API server binary is built with `cd cmd/api-server && go build -o api-server .`.

### SQLite database

```bash
sqlite3 test.db
```

```sql
.tables
.schema "main$Payment Terms"
.mode column
.headers on
SELECT * FROM "main$Payment Terms";
```

## Contributing and support

Questions and ideas are welcome in [Discussions](https://github.com/hansjlachmann/goeasyerp/discussions), and bug reports as [issues](https://github.com/hansjlachmann/goeasyerp/issues/new/choose). If you want to contribute, [CONTRIBUTING.md](CONTRIBUTING.md) explains how, and the issues labelled [good first issue](https://github.com/hansjlachmann/goeasyerp/labels/good%20first%20issue) are a good place to begin. For security reports, see [SECURITY.md](SECURITY.md).

GoEasyERP is developed by ERP Development AS, which offers consulting for companies that want help with installation, setup or extensions: [contact@goeasyerp.org](mailto:contact@goeasyerp.org).

## Licence

GoEasyERP is published under the [MIT licence](LICENSE). Third-party components are listed in [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES).

---

<p align="center">If GoEasyERP is useful to you, a ⭐ on GitHub helps others find it.</p>
