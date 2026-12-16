#!/usr/bin/env bash
# Writes the agent skill for extension apps (deploy/app-skill) of a base release into a folder,
# as it is published: its base-version (SKILL.md) and the example's min_version are the release.
# The skill repository (publish-app-skill.sh) and the app template (publish-app-template.sh) get
# it this way.
#
#   scripts/app-skill-files.sh v0.1.234 <folder that becomes the skill>
set -euo pipefail

tag=${1:?usage: app-skill-files.sh <base release tag> <folder>}
target=${2:?usage: app-skill-files.sh <base release tag> <folder>}
version=${tag#v}
source=deploy/app-skill/skills/goeasyerp-app

mkdir -p "$target"
target=$(cd "$target" && pwd)
cd "$(git rev-parse --show-toplevel)"
git archive "$tag:$source" | tar -x -C "$target"

sed -i -e "s/^\(  base-version: \)\"[0-9.]*\"/\1\"$version\"/" \
  -e "s/\(written for base release \)\*\*[0-9.]*\*\*/\1**$version**/" "$target/SKILL.md"
sed -i "s/^\(      min_version: \)[0-9.]*/\1$version/" "$target/example/application.yaml"
grep -q "base-version: \"$version\"" "$target/SKILL.md"
grep -qF "written for base release **$version**" "$target/SKILL.md"
grep -q "min_version: $version" "$target/example/application.yaml"
