# My App

An extension app for [GoEasyERP](https://github.com/hansjlachmann/goeasyerp), made from the
GoEasyERP app template. The guide to extension apps is
[`EXTENSIONS.md`](https://github.com/hansjlachmann/goeasyerp/blob/main/EXTENSIONS.md) in the base
repository.

<!-- setup:start -->
## Starting a new app from this template

1. On GitHub, **Use this template → Create a new repository**, then clone it.
2. Set the app up, once, in the repository's folder (Go 1.26 or later):

   ```bash
   go run ./.setup
   ```

   It asks for the app's name, publisher, contact, **prefix** (the start of the app's own names,
   e.g. `dp` — names must not clash with other apps) and **number series** (the first of 100
   numbers for its objects and fields, from 50000 up — ask whoever runs the installation which
   numbers are free). It gives the app a new id, renames the example to your prefix, moves its
   numbers into your series and sets the Go module path from the repository's address. Then it
   removes itself (this section of the README goes too). Commit the result:

   ```bash
   git add -A && git commit -m "chore: set up the app"
   ```

   Flags instead of questions: `go run ./.setup -help`.
3. Open the folder in VS Code with the GoEasyERP extension: **F5** publishes the app to your
   local development container and opens it in the browser (`.vscode/launch.json`). The
   development container is described in `EXTENSIONS.md` §12.
4. Replace the example with your app — or keep it while you learn where things go.

CI fails while the app still has the template's id, so an app is never released without step 2.
<!-- setup:end -->

## What it adds

The example the template starts with, **delivery zones**:

- A table **Delivery Zone** (50000) — code, description, delivery days, blocked, and the number of
  customers in the zone (a FlowField) — and a list page **Delivery Zones** (50000) to maintain
  them, in the main menu under Sales → Setup and on the Customer Card and Customer List.
- A field **Delivery Zone Code** on Customer, shown in the Customer Card's Shipping section and as
  a column of the Customer List.
- Business logic (`app.go`): a blocked zone cannot be given to a customer, and a new sales order
  for a customer in a zone is to be shipped the zone's delivery days after its order date.
- Texts in en-US, nb-NO and da-DK.

## Layout

| Path | Holds |
|------|-------|
| `application.yaml` | the app's identity, prefix, number series and the base version it needs |
| `custom/tables/`, `custom/pages/` | the app's own tables and pages |
| `custom/reports/` | the layouts of the app's printed reports (base releases after 0.1.232) |
| `tables/*.extend.yaml` | fields added to base tables |
| `pages/*.extend.yaml` | fields, columns, sections and buttons added to base pages |
| `menus/*.extend.yaml` | entries added to the main menu |
| `translations/<language>/` | the app's texts — every language of the base (en-US, nb-NO, da-DK) |
| `go.mod`, `*.go` | the business logic: `Register()` and the triggers it registers |
| `*_test.go` | the app's tests (`backend/apptest`: a company of their own, with demo data if asked) |
| `.github/workflows/ci.yml` | builds and tests the app against the base release in `BASE_VERSION` |
| `.vscode/` | publishing to the development container (F5, Ctrl+F5) and Compile |
| `AGENTS.md`, `.claude/skills/goeasyerp-app/` | instructions for coding agents (below), not part of the app |

`EXTENSIONS.md` §1–8 describes every file.

## Working with a coding agent

The repository has the GoEasyERP skill for coding agents: the rules of the platform, with a small
example app. Claude Code finds it in `.claude/skills/`; `AGENTS.md` points other agents to it. A
skill is instructions your agent follows, so read it as you would read code you take in.

It belongs to the base release the app started with. When you raise `min_version`, take the
skill of that release from
[goeasyerp-skills](https://github.com/hansjlachmann/goeasyerp-skills), which has a tag for each:

```bash
tag=v0.1.0   # the base release in min_version
git clone --depth 1 --branch "$tag" https://github.com/hansjlachmann/goeasyerp-skills /tmp/goeasyerp-skills
rm -r .claude/skills/goeasyerp-app
cp -r /tmp/goeasyerp-skills/skills/goeasyerp-app .claude/skills/
```

Without an agent, delete `.claude/` and `AGENTS.md`.

## Testing

The tests run against the base merged with the app, as an installation builds it:

- **In VS Code** (GoEasyERP extension): the Testing view, or **GoEasyERP: Run Tests**.
- **In CI**: every push and pull request (`.github/workflows/ci.yml`).
- **By hand**: check out the base release next to the app and run the steps of the CI workflow
  (merge, generate, then `CGO_ENABLED=0 go test ./...` in the app's folder with the base's
  `go.work`).

The tests need no database server, container or C compiler.

## Releasing

1. Raise `version` in `application.yaml` (and `min_version` of the base when the app needs a
   newer base — with `BASE_VERSION` in the CI workflow).
2. Commit, then tag the commit `v<version>` and push the tag; CI refuses a tag that does not match
   the version.

## Installing

In GoEasyERP, **Administration → Installed Apps → Install App** (SUPER in all companies), with the
repository's address, the version tag and the folder left **empty** (the app is the
repository's root). The app's repository must be in App Build Setup's Allowed Repositories. The
installation's builder then builds the program with the app; `EXTENSIONS.md` §10 describes
installing, updating and uninstalling, §11 disabling and enabling.
