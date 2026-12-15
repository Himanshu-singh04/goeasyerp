#!/usr/bin/env bash
# Checks the agent skill for extension apps (deploy/app-skill): the code in its instructions is
# the example app's (tools/appskill), and the example passes the app audit, builds with the base
# application and passes its tests. CI runs it.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
example=deploy/app-skill/skills/goeasyerp-app/example
go test ./tools/appskill -count=1
go run ./cmd/app-audit "$example"
scripts/check-extension-fixture.sh "$example"
echo "✓ The app skill's example builds with the base application"
