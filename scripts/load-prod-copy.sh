#!/usr/bin/env bash
#
# Load a copy of the production database into a development container, to investigate a
# production problem with Code Coverage or the debugger without slowing production down.
#
#   scripts/load-prod-copy.sh <dump file> [--dir DIR] [--project NAME] [--yes] [--allow-version-mismatch]
#
#   <dump file>   a dump of the production database: scripts/backup.sh on the production server
#                 (pg_dump -Fc), copied to this machine
#   --dir DIR     the folder with the development container's docker-compose.local.yml,
#                 docker-compose.dev.yml and .env (default: the current folder)
#   --project     the compose project (default: the name in docker-compose.dev.yml, goeasyerp-dev)
#   --yes         do not ask before the development database is replaced
#   --allow-version-mismatch
#                 go on although production ran another base version than the container (the
#                 code and its line numbers then differ from production's)
#
# What it does: stops the backend and the app builder, replaces the development database with
# the dump, runs the safety step (api-server prepare-dev-copy: every Job Queue entry On Hold,
# only users with SUPER can log in, API tokens revoked, AI agents and e-mail off, the local
# builder) and starts the containers again. The copy holds real data: delete it when done
# (docker compose down -v in the same folder). Never copy prod.env to the development machine —
# the copy's stored secrets stay unreadable without production's key, on purpose.
# docs/operations.md, "A production copy for development".

set -euo pipefail

say() { printf '%s\n' "$*"; }
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }

dump=""
dir="."
project=""
yes=false
mismatch=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dir) dir="${2:?--dir needs a folder}"; shift 2 ;;
    --project) project="${2:?--project needs a name}"; shift 2 ;;
    --yes) yes=true; shift ;;
    --allow-version-mismatch) mismatch="--allow-version-mismatch"; shift ;;
    -h|--help) sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    -*) fail "unknown option $1 (see --help)" ;;
    *) [ -z "$dump" ] || fail "one dump file only"; dump="$1"; shift ;;
  esac
done
[ -n "$dump" ] || fail "name the dump file (see --help)"
[ -f "$dump" ] || fail "$dump not found"
dump="$(cd "$(dirname "$dump")" && pwd)/$(basename "$dump")"
name="$(basename "$dump")"
cd "$dir"
[ -f docker-compose.local.yml ] && [ -f docker-compose.dev.yml ] ||
  fail "$(pwd) has no docker-compose.local.yml and docker-compose.dev.yml (use --dir)"

# the command that deletes the copy (shown at the end and when the safety step fails)
down="docker compose${project:+ -p $project} -f docker-compose.local.yml -f docker-compose.dev.yml down -v"

compose() {
  if [ -n "$project" ]; then
    docker compose -p "$project" -f docker-compose.local.yml -f docker-compose.dev.yml --profile apps "$@"
  else
    docker compose -f docker-compose.local.yml -f docker-compose.dev.yml --profile apps "$@"
  fi
}
psql_db() { compose exec -T db psql -v ON_ERROR_STOP=1 -U openerp -d postgres -tAc "$1"; }

compose ps --status running --services 2>/dev/null | grep -qx db ||
  fail "the development container's database is not running (start the development container first)"
psql_db "SELECT 1 FROM pg_roles WHERE rolname = 'goeasyerp'" | grep -qx 1 ||
  fail "the database role goeasyerp does not exist yet: start the development container's backend once first"

if [ "$yes" != true ]; then
  printf 'This replaces the database of the development container in %s with %s.\nThe copy holds real data. Go on? [y/N] ' "$(pwd)" "$name"
  read -r answer
  case "$answer" in y|Y|yes|Yes) ;; *) say "Nothing changed."; exit 1 ;; esac
fi

say "→ Stopping the backend and the app builder"
compose stop backend builder >/dev/null

tmp="/tmp/prod-copy-$$.dump"
cleanup() { compose exec -T db rm -f "$tmp" >/dev/null 2>&1 || true; }
trap cleanup EXIT

say "→ Copying $name into the database container"
compose cp "$dump" "db:$tmp" >/dev/null

say "→ Replacing the development database"
psql_db "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'openerp' AND pid <> pg_backend_pid()" >/dev/null
compose exec -T db dropdb -U openerp --if-exists openerp
compose exec -T db createdb -U openerp -O goeasyerp openerp
say "→ Restoring (this takes a while for a large database)"
compose exec -T db pg_restore -U goeasyerp -d openerp --no-owner --no-privileges --exit-on-error "$tmp"
cleanup

say "→ The safety step"
if ! compose run --rm --no-deps -e JOB_QUEUE_ENABLED=false backend \
  ./api-server prepare-dev-copy --source-file "$name" --loaded-by "${USER:-developer}" $mismatch; then
  say ""
  say "The safety step did not finish: the backend is NOT started. The development database holds"
  say "the production copy as loaded — fix the cause and run this script again, or delete it with"
  say "  $down"
  exit 1
fi

say "→ Starting the containers"
compose up -d >/dev/null
# the web proxy looks the backend up when it starts: the restarted backend may have another address
compose restart web >/dev/null

say ""
say "✓ The production copy is loaded."
say "  - Log in with a production user that has SUPER (its production password); the other users are deactivated."
say "  - E-mail, AI agents and API tokens are off; jobs are On Hold."
say "  - Installed extension apps are built again at their versions first (the server shows maintenance until then)."
say "  - It holds real data: delete it when you are done:"
say "      $down"
