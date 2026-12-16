---
name: goeasyerp-app
description: Write, change, review or test a GoEasyERP extension app — its application.yaml, tables, fields, pages, menus, translations, Go business logic (triggers, events, page functions, page triggers, routines, reports) and tests. Use when a repository has an application.yaml with number_series and a dependency on the GoEasyERP Base Application, has *.extend.yaml files, or when the user asks for a GoEasyERP app, field, page or trigger.
license: MIT
metadata:
  base-version: "0.1.232"
---

# GoEasyERP extension apps

An extension app adds to [GoEasyERP](https://github.com/hansjlachmann/goeasyerp) without changing
it: YAML definitions (tables, fields, pages, menus, texts) and a Go module with the business
logic. A build merges the app with the base application, generates typed Go records from the
merged tables and compiles one program.

This skill is written for base release **0.1.232**. The app's own target is `min_version` in
`application.yaml`: when it is lower, a function or check named here may be missing there (the
tests with `apptest` and the text check came with 0.1.229, routines with 0.1.232, page triggers
and printed reports after 0.1.232). Tell the user rather than raising it yourself. The base's guide for that release, `EXTENSIONS.md`, and the base's source
decide when they differ from this skill.

## Before you write anything

1. **Find the app's folder**: the one with `application.yaml` (the repository's root, or
   `extensions/`). Read it: the `prefix`, the two number series, `min_version`.
2. **No app yet?** Start from the template, not from nothing:
   https://github.com/hansjlachmann/goeasyerp-app-template ("Use this template", then
   `go run ./.setup` once). Ask the user for the name, prefix and number series.
3. **Get the base's source at the app's base version**; you need it to look names up. Use the
   folder the GoEasyERP VS Code extension downloaded if there is one, else ask before cloning
   `https://github.com/hansjlachmann/goeasyerp` at tag `v<min_version>` outside the app's folder.
4. **Look names up, never guess them**: table and field names in `backend/definitions/tables/`,
   page, section and action names in `backend/definitions/pages/`, menu names in
   `backend/definitions/menus/`, Go functions in `backend/`.

## Rules that always hold

- **An app only adds.** Never edit the base's files, never replace or remove what the base or
  another app has. The merge refuses it.
- **Business logic is Go, in the app's module.** Rules, checks, defaults and calculations never
  go anywhere else.
- **Numbers are identities.** Every table, page, report and routine takes a free number from the app's
  `objects` series, every field one from `fields`. Numbers are unique per kind: a table, a page
  and a report may share one. Once released, a number never changes and the
  number of a removed field is never used again. To rename a field, keep its number.
- **The prefix goes on the app's names**: `lx_points` (a field on another table),
  `LX_Loyalty_Tier` (a table), `LX Loyalty Tiers` (a page), `LxAddPoints` (a function),
  `LX_TIER_CLOSED` (a message). Fields of the app's own tables need none.
- **Every text in every language**: en-US, nb-NO and da-DK, in `translations/<language>/`. Never
  put a text the user sees into Go code. Tell the user which translations you wrote so that a
  speaker can check them.
- **Never edit generated code** (`backend/generated/`, `backend/installedapps/`, `go.work`) and
  never commit it.
- **Check every error.** Go has no exceptions: an unchecked error is silently ignored.
- **The app's code is audited** before any installation builds it: no files, network,
  environment, SQL, `reflect` or `unsafe`, and only part of the base may be imported. Read
  [the limits](references/business-logic.md#what-an-app-may-not-use) before you design something.

## What to read for the task

| Task | Read |
|------|------|
| A table, field, page, column, button, menu entry or text | [references/definitions.md](references/definitions.md) |
| A trigger, check, event, page function, dialog, batch job or printed report | [references/business-logic.md](references/business-logic.md) |
| Tests, building, CI, publishing, releasing | [references/test-and-release.md](references/test-and-release.md) |
| How it all looks together | [example/](example/): a complete app that builds and passes its tests |

## Order of work

1. Definitions: table or field, then the page that shows it, then the menu or button.
2. Texts in all three languages.
3. Business logic, with the smallest trigger or event that does the job.
4. Tests of the rule, including the case it refuses.
5. The checks in [test-and-release.md](references/test-and-release.md#the-checks): audit, texts,
   merge and build, tests. Say which of them you ran and which you could not.

Ask the user instead of deciding when a change would give up stored data, change a released
number, skip a base trigger (`handled`), or post amounts.
