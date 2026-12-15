#!/usr/bin/env bash
# Checks the app template (deploy/app-template), the repository new extension apps start from:
# the template as it is and the app its setup program makes from it (another name, prefix and
# number series) both build with the base application and pass their tests
# (scripts/check-extension-fixture.sh), and the setup program's own tests pass. CI runs it.
set -euo pipefail

root=$(git rev-parse --show-toplevel)
template=deploy/app-template
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$root"

echo "== The setup program's tests"
(cd "$template" && GOWORK=off go test ./.setup -count=1)

echo "== The app audit of the template"
go run ./cmd/app-audit "$template"

echo "== The template as it is"
scripts/check-extension-fixture.sh "$template"

echo "== An app made from the template"
cp -r "$template" "$work/app"
(cd "$work/app" && GOWORK=off go run ./.setup -name "Delivery Planning" -publisher "Example AS" \
  -contact https://example.org -prefix dp -series 60100 -module example.org/delivery-planning < /dev/null)
if [ -e "$work/app/.setup" ] || grep -rqi 'myapp' "$work/app"; then
  echo "the setup left the template's names or itself behind" >&2
  exit 1
fi
go run ./cmd/app-audit "$work/app"
scripts/check-extension-fixture.sh "$work/app"

echo "✓ The app template and an app made from it build with the base application"
