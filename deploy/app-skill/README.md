# GoEasyERP skills for coding agents

Agent skills for [GoEasyERP](https://github.com/hansjlachmann/goeasyerp), in the open
agent-skills format (a folder with a `SKILL.md`).

| Skill | For |
|-------|-----|
| [goeasyerp-app](skills/goeasyerp-app/SKILL.md) | writing an extension app: tables, fields, pages, menus, texts, business logic, tests and releases |

The skill holds instructions and a small example app, and no scripts. The example is built and
tested with the base application, and the code in the instructions is taken from it.

## Installing

An app made from the
[app template](https://github.com/hansjlachmann/goeasyerp-app-template) for a base release after
0.1.233 has the skill already.

Copy the folder `skills/goeasyerp-app` to where your coding agent looks for skills, in your app's
repository or in your home folder. For Claude Code that is `.claude/skills/goeasyerp-app`:

```bash
git clone --depth 1 https://github.com/hansjlachmann/goeasyerp-skills /tmp/goeasyerp-skills
mkdir -p .claude/skills
cp -r /tmp/goeasyerp-skills/skills/goeasyerp-app .claude/skills/
```

For other agents see their documentation. A skill is instructions your agent follows: read it
before you install it, as with any skill.

## Versions

Each version is written for a GoEasyERP base release, named in the skill's `base-version`;
this repository has a tag for each base release it was published with. Use the one nearest your
app's `min_version`.

## Changes

The source is `deploy/app-skill` in the
[base repository](https://github.com/hansjlachmann/goeasyerp); this repository is published from
it. Report mistakes and suggestions there.

MIT licence.
