#!/bin/sh
# Tests for restore-drill.sh with a stubbed docker: it must fail when a check
# fails and leave nothing behind. The real run is ci-e2e-stack.yml.
#   sh infra/scripts/test-restore-drill.sh
set -eu
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Ubuntu's /bin/sh is dash, which skips the EXIT trap on an untrapped signal.
shell=$(command -v dash || command -v sh)

mkdir -p "$tmp/infra/scripts" "$tmp/bin" "$tmp/work"
cp "$here/lib.sh" "$here/restore-drill.sh" "$tmp/infra/scripts/"
printf '    image: postgres:16-alpine\n' > "$tmp/infra/docker-compose.yml"
printf '%s\n' POSTGRES_USER=postgres POSTGRES_DB=securepatrol KC_DB_NAME=keycloak \
  MINIO_BUCKET_BACKUPS=backups MINIO_BUCKET_PHOTOS=photos > "$tmp/infra/.env"

cat > "$tmp/bin/docker" <<'STUB'
#!/bin/sh
echo "docker $*" >> "$STUB_LOG"
case "$*" in
  *"restic snapshots"*) echo snapshot ;;
  *"restic ls latest /cache/staging/backups/postgres"*) echo "/cache/staging/backups/postgres/securepatrol-${STUB_STAMP}.dump" ;;
  *"restic ls latest /cache/staging/backups/keycloak"*) echo "/cache/staging/backups/keycloak/keycloak-${STUB_STAMP}.dump" ;;
  *"restic ls --recursive"*) echo /cache/staging/photos/a.jpg ;;
  *"restic ls latest /cache/staging/config"*) echo /cache/staging/config/infra.env ;;
  *"restic dump"*) echo dump ;;
  *pg_restore*) if [ -n "${STUB_HANG:-}" ]; then : > "$STUB_HANG"; sleep 2; fi ;;
  *" df -Pk "*) printf 'Filesystem 1024-blocks Used Available Capacity Mounted\n/dev/x 0 0 %s 0%% /\n' "${STUB_FREE_KB:-100000000}" ;;
  *pg_database_size*) echo "${STUB_DB_BYTES:-1000000}" ;;
  *to_timestamp*) echo "${STUB_FRESH:-t}" ;;
  *schema_migrations*) echo 17 ;;
  *"count(*) from user_entity"*) [ -z "${STUB_NO_USER_TABLE:-}" ] || exit 1; echo "${STUB_USERS:-4}" ;;
  *"count(*) from"*)
    case "$*" in *"${STUB_FAIL_COUNT:-no-such-table}"*) exit 1 ;; esac
    echo 1 ;;
esac
STUB
chmod +x "$tmp/bin/docker"

export STUB_LOG="$tmp/log" STUB_STAMP=20261208-045655 TMPDIR="$tmp/work" PATH="$tmp/bin:$PATH"
fails=0
bad() { echo "FAIL: $*" >&2; sed 's/^/    /' "$tmp/out" >&2; fails=$((fails + 1)); }

drill() { # env assignments...
  : > "$STUB_LOG"
  env "$@" "$shell" "$tmp/infra/scripts/restore-drill.sh" > "$tmp/out" 2>&1
}
cleaned() { # case
  grep -q '^docker rm -f -v sp-restore-drill-' "$STUB_LOG" || bad "$1: the container was not removed"
  [ -z "$(ls -A "$tmp/work")" ] || { bad "$1: a copy was left in TMPDIR"; rm -rf "$tmp/work"/*; }
}
must_fail() { # case message env...
  _case=$1 _msg=$2; shift 2
  if drill "$@"; then bad "$_case: exit 0"; return; fi
  grep -q 'restore drill passed' "$tmp/out" && bad "$_case: says passed"
  grep -qi -- "$_msg" "$tmp/out" || bad "$_case: no message '$_msg'"
}

drill STUB_NOTHING=1 || bad "a good drill fails"
grep -q 'restore drill passed' "$tmp/out" || bad "a good drill does not say passed"
cleaned "good drill"

must_fail "count query fails" "count" STUB_FAIL_COUNT=incidents
cleaned "count query fails"
must_fail "login dump without users table" "count" STUB_NO_USER_TABLE=1
must_fail "login dump without users" "no users" STUB_USERS=0
must_fail "old dump" "older than" STUB_FRESH=f
cleaned "old dump"
must_fail "disk too full" "free" STUB_FREE_KB=500000
grep -q pg_restore "$STUB_LOG" && bad "disk too full: restored anyway"
cleaned "disk too full"

# A dropped SSH session (SIGHUP) in the middle of a restore.
: > "$STUB_LOG"
STUB_HANG="$tmp/hanging" "$shell" "$tmp/infra/scripts/restore-drill.sh" > "$tmp/out" 2>&1 &
pid=$!
n=0
while [ ! -f "$tmp/hanging" ] && [ "$n" -lt 20 ]; do sleep 1; n=$((n + 1)); done
kill -HUP "$pid"
wait "$pid" && bad "HUP: exit 0"
cleaned "HUP"

[ "$fails" -eq 0 ] || { echo "$fails failure(s)" >&2; exit 1; }
echo "restore-drill tests passed"
