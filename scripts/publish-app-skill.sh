#!/usr/bin/env bash
# Publishes the agent skill for extension apps (deploy/app-skill) to its GitHub repository: the
# files of a base release replace the repository's, the change is committed, tagged with the
# release and pushed.
#
#   scripts/publish-app-skill.sh v0.1.230 [--dry-run]
#
# The skill's base-version (SKILL.md) and the example's min_version become that release: its
# example is built and tested with the release's code. --dry-run prepares the commit in a
# temporary clone and shows it without pushing.
set -euo pipefail

repo=hansjlachmann/goeasyerp-skills
tag=${1:?usage: publish-app-skill.sh <base release tag, e.g. v0.1.230> [--dry-run]}
dry_run=${2:-}
case "$tag" in v[0-9]*.[0-9]*.[0-9]*) ;; *) echo "not a release tag: $tag" >&2; exit 1 ;; esac
case "$dry_run" in ''|--dry-run) ;; *) echo "unknown option: $dry_run" >&2; exit 1 ;; esac

cd "$(git rev-parse --show-toplevel)"
git rev-parse -q --verify "refs/tags/$tag" > /dev/null || { echo "no tag $tag here (git fetch --tags)" >&2; exit 1; }
if ! git cat-file -e "$tag:deploy/app-skill/README.md" 2>/dev/null; then
  echo "the release $tag has no app skill" >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
gh repo clone "$repo" "$work/repo" -- --quiet
git -C "$work/repo" config user.name "$(git config user.name)"
git -C "$work/repo" config user.email "$(git config user.email)"

# the repository's files become the release's (its .git stays)
find "$work/repo" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
git archive "$tag" deploy/app-skill | tar -x -C "$work"
cp -a "$work/deploy/app-skill/." "$work/repo/"

version=${tag#v}
skill="$work/repo/skills/goeasyerp-app"
sed -i -e "s/^\(  base-version: \)\"[0-9.]*\"/\1\"$version\"/" \
  -e "s/\(written for base release \)\*\*[0-9.]*\*\*/\1**$version**/" "$skill/SKILL.md"
sed -i "s/^\(      min_version: \)[0-9.]*/\1$version/" "$skill/example/application.yaml"
grep -q "base-version: \"$version\"" "$skill/SKILL.md"
grep -qF "written for base release **$version**" "$skill/SKILL.md"
grep -q "min_version: $version" "$skill/example/application.yaml"

cd "$work/repo"
git add -A
if git diff --cached --quiet; then
  echo "The skill repository already has the skill of $tag."
  exit 0
fi
git commit -q -m "chore: the app skill of GoEasyERP $tag"
git tag -a "$tag" -m "The app skill of GoEasyERP $tag"
git show --stat --format=medium HEAD
if [ "$dry_run" = --dry-run ]; then
  echo "(dry run: not pushed)"
  exit 0
fi
git push -q --atomic origin HEAD:main "$tag"
echo "✓ Published the app skill of $tag to https://github.com/$repo"
