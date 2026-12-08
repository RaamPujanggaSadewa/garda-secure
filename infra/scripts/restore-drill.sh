#!/bin/sh
# Restore drill that touches nothing live (TAQ-37, docs/runbook.md §5): takes the
# newest database dumps out of the newest off-site snapshot, restores them into
# a throwaway PostgreSQL container without a network, and prints the row counts
# next to the live ones. Run it monthly on the server; needs the stack running.
# It reads live data only, but locks the off-site repository: do not run it while
# the off-site job runs (OFFSITE_SCHEDULE, 03:30), whose prune would then fail.
#   scripts/restore-drill.sh        (or: make restore-drill)
# Exit status 0 = both dumps are at most 36 h old and restore, the login database
# has users and there is a copy of .env. It stops before restoring if the disk
# could fill up. It does not prove that photos, .env or the
# certificates restore: it only checks they are in the snapshot. The full drill does.
set -eu
. "$(dirname -- "$0")/lib.sh"
load_env "$INFRA_DIR/.env"

staging=/cache/staging
restic() { compose exec -T backup-offsite restic "$@"; }

newest() { # directory in the snapshot
  restic ls latest "$1" | grep '\.dump$' | sort | tail -n 1
}

info "off-site snapshot"
restic snapshots latest --compact || die "cannot read the off-site repository (is backup-offsite running?)"
app_dump=$(newest "$staging/$MINIO_BUCKET_BACKUPS/postgres")
kc_dump=$(newest "$staging/$MINIO_BUCKET_BACKUPS/keycloak")
[ -n "$app_dump" ] || die "the snapshot holds no application database dump"
[ -n "$kc_dump" ] || die "the snapshot holds no login (Keycloak) database dump"

# The worker names its dumps <db>-YYYYMMDD-HHMMSS.dump (UTC).
stamp_of() { # dump-path
  _s=${1##*/}
  _s=${_s#*-}
  _s=${_s%.dump}
  case $_s in
    [0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]) echo "$_s" ;;
    *) die "cannot read the date of ${1##*/}" ;;
  esac
}
app_stamp=$(stamp_of "$app_dump")
kc_stamp=$(stamp_of "$kc_dump")

image=$(grep -o 'postgres:[0-9][^ "]*' "$INFRA_DIR/docker-compose.yml" | head -n 1)
box="sp-restore-drill-$$"
work=$(mktemp -d "${TMPDIR:-/tmp}/restore-drill.XXXXXX")
trap 'docker rm -f -v "$box" >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
# HUP: a dropped SSH session. Without it dash skips the EXIT trap.
trap 'exit 1' HUP INT TERM
info "throwaway $image ($box)"
docker run -d --name "$box" --network none -e POSTGRES_PASSWORD="$(openssl rand -hex 16)" "$image" >/dev/null
# -h 127.0.0.1: the temporary server of the first start listens on the socket only.
tries=0
until docker exec "$box" pg_isready -q -h 127.0.0.1 -U postgres; do
  tries=$((tries + 1))
  [ "$tries" -le 60 ] || die "the throwaway PostgreSQL did not start"
  sleep 2
done

drill_sql() { docker exec "$box" psql -U postgres -d "$1" -v ON_ERROR_STOP=1 -At -c "$2"; }
live_sql() { compose exec -T postgres psql -U "$POSTGRES_USER" -d "$1" -v ON_ERROR_STOP=1 -At -c "$2"; }

# 36 h: the daily dump, the nightly copy after it, and some slack.
for stamp in "$app_stamp" "$kc_stamp"; do
  fresh=$(drill_sql postgres "select to_timestamp('$stamp', 'YYYYMMDD-HH24MISS') > now() - interval '36 hours'") \
    || die "cannot check the age of the dumps"
  [ "$fresh" = t ] || die "the newest dump in the off-site snapshot ($stamp UTC) is older than 36 h: check the daily backup and make offsite-backup"
done

# The copy shares the Docker disk with the live database: filling it would stop
# the live one. Two times the live size plus 1 GiB of write-ahead log.
size=$(live_sql "$POSTGRES_DB" "select pg_database_size('$POSTGRES_DB') + pg_database_size('$KC_DB_NAME')") \
  || die "cannot read the size of the live databases"
free_kb() { awk 'NR == 2 { print $4 }'; }
need=$((size / 512 + 1048576))
have=$(docker exec "$box" df -Pk /var/lib/postgresql/data | free_kb)
[ "${have:-0}" -ge "$need" ] || die "not enough free disk for the Docker data: ${have:-0} KiB free, $need KiB needed"
have=$(df -Pk "$work" | free_kb)
[ "${have:-0}" -ge $((size / 1024)) ] || die "not enough free disk in ${TMPDIR:-/tmp}: ${have:-0} KiB free, $((size / 1024)) KiB needed"

restore() { # database dump-path
  info "restoring ${2##*/}"
  # Through a file: in a pipe a failed `restic dump` would go unnoticed.
  (umask 077 && restic dump latest "$2" > "$work/$1.dump") || die "could not read $2 from the snapshot"
  docker exec "$box" createdb -U postgres "$1"
  docker exec -i "$box" pg_restore -U postgres -d "$1" --no-owner --no-privileges --exit-on-error < "$work/$1.dump" \
    || die "${2##*/} does not restore"
  rm -f "$work/$1.dump"
}
restore app "$app_dump"
restore login "$kc_dump"

schema=$(drill_sql app 'select version from schema_migrations where not dirty')
[ -n "$schema" ] || die "the restored database is in a half-migrated state (schema_migrations.dirty)"

printf '\n%-22s %10s %10s\n' table restored live
count() { # restored-db live-db table; sets $restored
  # Assigned first: set -e ignores a failure inside the arguments of printf.
  restored=$(drill_sql "$1" "select count(*) from $3") || die "cannot count $3 in the restored database"
  live=$(live_sql "$2" "select count(*) from $3") || die "cannot count $3 in the live database"
  printf '%-22s %10s %10s\n' "$3" "$restored" "$live"
}
for t in sites guards attendance_records checkpoint_scans incidents record_chain signed_heads; do
  count app "$POSTGRES_DB" "$t"
done
count login "$KC_DB_NAME" user_entity
[ "$restored" -gt 0 ] || die "the restored login database has no users"

files=$(restic ls --recursive latest "$staging/$MINIO_BUCKET_PHOTOS") || die "cannot list the photos in the snapshot"
photos=$(printf '%s\n' "$files" | grep -Eci '\.(jpe?g|png|webp)$' || true)
restic ls latest "$staging/config" | grep -q '/config/infra\.env$' || die "the snapshot has no copy of .env"
printf '\nschema version %s; photos in the snapshot: %s; .env copy: present\n' "$schema" "$photos"
info "restore drill passed: $(date -u +%Y-%m-%dT%H:%M:%SZ) ${app_dump##*/} ${kc_dump##*/}"
