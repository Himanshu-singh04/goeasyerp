#!/usr/bin/env bash
# Publishes the app template (deploy/app-template) to its GitHub template repository for a base
# release: the template's files replace the repository's, the base version it targets
# (application.yaml min_version, the CI workflow's BASE_VERSION) becomes that release, and the
# change is committed and pushed. The agent skill of the same release (deploy/app-skill) comes
# with it, in .claude/skills. Run it after a release whose changes the template uses:
#
#   scripts/publish-app-template.sh v0.1.229 [--dry-run]
#
# --dry-run prepares the commit in a temporary clone and shows it without pushing.
set -euo pipefail

repo=hansjlachmann/goeasyerp-app-template
tag=${1:?usage: publish-app-template.sh <base release tag, e.g. v0.1.229> [--dry-run]}
dry_run=${2:-}
case "$tag" in v[0-9]*.[0-9]*.[0-9]*) ;; *) echo "not a release tag: $tag" >&2; exit 1 ;; esac
version=${tag#v}

root=$(git rev-parse --show-toplevel)
cd "$root"
git rev-parse -q --verify "refs/tags/$tag" > /dev/null || { echo "no tag $tag here (git fetch --tags)" >&2; exit 1; }
# the template as released with the tag, not the working tree
if ! git cat-file -e "$tag:deploy/app-template/application.yaml" 2>/dev/null; then
  echo "the release $tag has no app template" >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh repo clone "$repo" "$work/repo" -- --quiet
git -C "$work/repo" config user.name "$(git config user.name)"
git -C "$work/repo" config user.email "$(git config user.email)"

# the repository's files become the template's (its .git stays)
find "$work/repo" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
git archive "$tag" deploy/app-template | tar -x -C "$work" 
cp -a "$work/deploy/app-template/." "$work/repo/"

sed -i "s/^\(      min_version: \)[0-9.]*/\1$version/" "$work/repo/application.yaml"
sed -i "s/^\(  BASE_VERSION: \)v[0-9.]*/\1$tag/" "$work/repo/.github/workflows/ci.yml"
grep -q "min_version: $version" "$work/repo/application.yaml"
grep -q "BASE_VERSION: $tag" "$work/repo/.github/workflows/ci.yml"

# the agent skill of the same release, where Claude Code finds it and AGENTS.md points to; a
# release whose setup program does not know the folder goes without it
if git cat-file -e "$tag:deploy/app-template/AGENTS.md" 2>/dev/null; then
  skill="$work/repo/.claude/skills/goeasyerp-app"
  scripts/app-skill-files.sh "$tag" "$skill"
  git show "$tag:deploy/app-skill/LICENSE" > "$skill/LICENSE"
fi

cd "$work/repo"
git add -A
if git diff --cached --quiet; then
  echo "The template repository already has the template of $tag."
  exit 0
fi
git commit -q -m "chore: the app template for GoEasyERP $tag"
git show --stat HEAD
if [ "$dry_run" = --dry-run ]; then
  echo "(dry run: not pushed)"
  exit 0
fi
git push -q origin HEAD:main
echo "✓ Published the app template for $tag to https://github.com/$repo"
