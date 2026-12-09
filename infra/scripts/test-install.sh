#!/bin/sh
# Tests for ../../install.sh (TAQ-35). Runs anywhere with sh, make, openssl and
# git: docker, apt-get, ss, curl, ... are stubs and PATH holds nothing else, so
# nothing is installed or started. The real run is ci-installer.yml.
#   sh infra/scripts/test-install.sh
set -eu
repo=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
tmp=$(mktemp -d)
tmp=$(CDPATH='' cd -- "$tmp" && pwd -P)
trap 'rm -rf "$tmp"' EXIT

# ── toolbox: the only real programs the installer can see ───────────────────
tools="$tmp/tools"
mkdir -p "$tools"
for t in sh head dirname basename mktemp openssl make git grep sed awk cut tr cat cp mv rm mkdir chmod \
         date head tail wc od sort ln ls stat env sleep touch find printf; do
  p=$(command -v "$t" 2>/dev/null) || continue
  case $p in /*) ln -sf "$p" "$tools/$t" ;; esac
done
real_make=$(command -v make)

stubs="$tmp/stubs-template"
mkdir -p "$stubs"
stub() { # name, body
  printf '#!/bin/sh\n%s\n' "$2" > "$stubs/$1"
  chmod +x "$stubs/$1"
}
stub id 'echo "${STUB_UID:-0}"'
stub uname 'case $1 in -m) echo "${STUB_ARCH:-x86_64}" ;; *) echo Linux ;; esac'
stub df 'printf "Filesystem 1024-blocks Used Available Capacity Mounted\n/dev/stub 0 0 %s 0%% /\n" "$((${STUB_DISK_GB:-100} * 1048576))"'
stub ss '[ -z "${STUB_BUSY:-}" ] || for b in $(echo "$STUB_BUSY" | tr , " "); do printf "LISTEN 0 4096 %s 0.0.0.0:* users:((\"apache2\",pid=7,fd=4))\n" "$b"; done'
stub getent '[ "${STUB_DNS:-ok}" = ok ]'
stub hostname 'echo 192.0.2.10'
stub systemctl 'echo "systemctl $*" >> "$STUB_LOG"'
stub dpkg 'echo amd64'
stub curl 'echo "curl $*" >> "$STUB_LOG"; [ "${STUB_HEALTH:-ok}" = ok ] || case "$*" in *--connect-to*) exit 22 ;; esac
if [ -n "${STUB_UNREACHABLE:-}" ]; then case "$*" in *"$STUB_UNREACHABLE"*) exit 7 ;; esac; fi
out=; while [ $# -gt 0 ]; do [ "$1" != -o ] || out=$2; shift; done
case $out in ""|/dev/null) ;; *) : > "$out" ;; esac'
stub ip 'for r in $(echo "${STUB_ROUTES:-192.0.2.0/24}" | tr , " "); do echo "$r dev eth0 scope link"; done'
# apt-get "installs" docker by dropping the docker stub into the PATH.
stub apt-get 'echo "apt-get $*" >> "$STUB_LOG"
case " $* " in
  *" update "*) [ -z "${STUB_APT_FAIL:-}" ] || [ ! -f "$GARDA_APT_DIR/sources.list.d/docker.list" ] || exit 100 ;;
  *" docker-ce "*) cp "$STUB_DOCKER" "$STUB_BIN/docker" ;;
esac'
stub docker 'case "$*" in
  info) [ "${STUB_DAEMON:-up}" = up ] ;;
  "info --format "*) echo "${STUB_DOCKER_ROOT:-/var/lib/docker}" ;;
  "buildx version") [ "${STUB_BUILDX:-ok}" = ok ] ;;
  "compose version --short") echo "${STUB_COMPOSE:-2.39.1}" ;;
  "compose ps --status running --services") echo postgres ;;
  "compose exec -T postgres pg_dump "*) echo "docker pg_dump" >> "$STUB_LOG"; [ -z "${STUB_DUMP_FAIL:-}" ] || exit 1; echo dump ;;
  "network ls "*) [ -z "${STUB_NETWORK:-}" ] || echo net1 ;;
  "volume ls "*) [ -z "${STUB_VOLUMES:-}" ] || printf "%s\n" $STUB_VOLUMES ;;
  "ps -a "*) [ -z "${STUB_STACK_DIR:-}" ] || echo "$STUB_STACK_DIR" ;;
  "ps -q "*) [ -z "${STUB_RUNNING:-}" ] || echo abc123 ;;
  *) echo "docker $*" >> "$STUB_LOG" ;;
esac'
# make env/certs are real (they are what must not overwrite); the rest needs a stack.
stub make 'for a in "$@"; do case $a in env|certs|preflight|up) target=$a ;; esac; done
echo "make $target" >> "$STUB_LOG"
if read -r leaked; then echo "stdin leaked: $leaked" >> "$STUB_LOG"; fi
[ "${STUB_MAKE_FAIL:-}" != "$target" ] || { echo "boom from $target"; exit 2; }
case $target in env|certs) exec '"$real_make"' "$@" ;; esac'

# ── fixtures ────────────────────────────────────────────────────────────────
printf 'ID=ubuntu\nVERSION_ID="24.04"\nVERSION_CODENAME=noble\n' > "$tmp/ubuntu"
printf 'ID=ubuntu\nVERSION_ID="22.04"\nVERSION_CODENAME=jammy\n' > "$tmp/ubuntu2204"
printf 'ID=debian\nVERSION_ID="12"\n' > "$tmp/debian"
echo 'MemTotal:       16384000 kB' > "$tmp/mem16g"
echo 'MemTotal:        2000000 kB' > "$tmp/mem2g"

# A git repository holding what a clone of the product needs.
src="$tmp/src"
mkdir -p "$src/infra"
cp "$repo/install.sh" "$src/" 2>/dev/null || : > "$src/install.sh"
cp -R "$repo/infra/Makefile" "$repo/infra/.env.example" "$repo/infra/scripts" "$src/infra/"
git -C "$src" init -q
git -C "$src" add -A
commit() { git -C "$src" -c user.name=t -c user.email=t@example.invalid commit -qm "$1"; }
commit src
old_ref=$(git -C "$src" rev-parse HEAD)
echo newer > "$src/NEWER"
git -C "$src" add -A
commit newer

fails=0
n=0
new_case() { # name
  name=$1
  n=$((n + 1))
  case_dir="$tmp/case$n"
  mkdir -p "$case_dir/bin" "$case_dir/offsite"
  cp "$stubs"/* "$case_dir/bin/"
  log="$case_dir/calls"
  out="$case_dir/out"
  : > "$log"
  root="$case_dir/opt"
}
# run [VAR=value ...] -- [installer args]: piped to sh like `curl ... | sudo sh`
run() {
  vars=""
  while [ "$1" != -- ]; do vars="$vars $1"; shift; done
  shift
  rc=0
  # shellcheck disable=SC2086 # the VAR=value list is split on purpose
  env -i PATH="$case_dir/bin:$tools" HOME="$case_dir" TMPDIR="$case_dir" \
    STUB_LOG="$log" STUB_BIN="$case_dir/bin" STUB_DOCKER="$stubs/docker" \
    GARDA_OS_RELEASE="$tmp/ubuntu" GARDA_MEMINFO="$tmp/mem16g" GARDA_RETRY_SECONDS=0 GARDA_APT_DIR="$case_dir/apt" $vars \
    sh -s -- --repo "$src" --dir "$root" "$@" < "$repo/install.sh" > "$out" 2>&1 || rc=$?
}
bad() { echo "FAIL $name: $*"; sed 's/^/     | /' "$out"; fails=$((fails + 1)); }
status() { [ "$rc" = "$1" ] || bad "exit $rc, expected $1"; }
says() { grep -qiE -- "$1" "$out" || bad "output lacks: $1"; }
quiet() { ! grep -qiE -- "$1" "$out" || bad "output must not say: $1"; }
called() { grep -qE -- "$1" "$log" || bad "not called: $1"; }
not_called() { ! grep -qE -- "$1" "$log" || bad "must not call: $1"; }
untouched() { [ ! -e "$root" ] || bad "$root was created"; not_called '^(make|apt-get)'; }

envfile() { echo "$root/infra/.env"; }
install_ok() { run -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite"; }

# ── host checks: explain, change nothing ────────────────────────────────────
new_case "healthy host, --check"
run -- --host patrol.example.co.id --check
status 0; says 'host checks passed'; untouched

new_case "not root"
run STUB_UID=1000 -- --host patrol.example.co.id
status 1; says 'sudo'; untouched

new_case "not Ubuntu"
run GARDA_OS_RELEASE="$tmp/debian" -- --host patrol.example.co.id
status 1; says 'FAIL.*Ubuntu'; untouched

new_case "other Ubuntu release warns only"
run GARDA_OS_RELEASE="$tmp/ubuntu2204" -- --host patrol.example.co.id --check
status 0; says 'WARN.*22\.04'

new_case "unsupported CPU"
run STUB_ARCH=armv7l -- --host patrol.example.co.id
status 1; says 'FAIL.*armv7l'; untouched

new_case "no --host on a fresh server"
run --
status 1; says 'FAIL.*--host'; says '192\.0\.2\.10'; untouched

new_case "--host with a scheme"
run -- --host https://patrol.example.co.id
status 1; says 'FAIL.*without https'; untouched

new_case "--host localhost"
run -- --host localhost
status 1; says 'FAIL.*localhost'; untouched

new_case "unresolvable name warns"
run STUB_DNS=no -- --host patrol.example.co.id --check
status 0; says 'WARN.*does not resolve'

new_case "all failures are listed together"
run GARDA_MEMINFO="$tmp/mem2g" STUB_DISK_GB=3 STUB_BUSY="0.0.0.0:443,127.0.0.1:5432" -- --host patrol.example.co.id
status 1; says 'FAIL.*memory'; says 'FAIL.*disk'; says 'FAIL.*port 443.*apache2'; says 'FAIL.*port 5432'; untouched

new_case "busy ports are ignored when our own stack runs"
run STUB_BUSY="0.0.0.0:443" STUB_RUNNING=1 -- --host patrol.example.co.id --check
status 0; quiet 'port 443'

new_case "another listener address does not clash with a localhost-only port"
run STUB_BUSY="10.1.2.3:9000" -- --host patrol.example.co.id --check
status 0

new_case "old Docker Compose is reported, not replaced"
run STUB_COMPOSE=2.20.0 -- --host patrol.example.co.id
status 1; says 'FAIL.*2\.20\.0.*2\.24'; untouched

new_case "Docker daemon down"
run STUB_DAEMON=down -- --host patrol.example.co.id
status 1; says 'FAIL.*daemon'; untouched

new_case "data volumes without .env: never generate new secrets over them"
run STUB_VOLUMES=infra_pgdata -- --host patrol.example.co.id
status 1; says 'FAIL.*infra_pgdata'; says 'restore'; untouched

new_case "a stack installed from another directory is not taken over"
run STUB_STACK_DIR=/srv/other/infra -- --host patrol.example.co.id
status 1; says 'FAIL.*/srv/other'; untouched

new_case "target directory holds something else"
mkdir -p "$root" && echo keep > "$root/file"
run -- --host patrol.example.co.id
status 1; says 'FAIL.*not a GARDA checkout'; not_called '^(make|apt-get)'
[ "$(cat "$root/file")" = keep ] || bad "file changed"

# ── TAQ-37 Part 2 PR 3 (D-117): GHCR token flow ─────────────────────────────
# Non-interactive without --ghcr-token fails actionably once create_env runs.
# `setsid` detaches the stubbed shell from the harness's controlling terminal
# so install.sh's /dev/tty open fails as it would in curl | sh.
new_case "non-interactive install without --ghcr-token: fail actionable"
if command -v setsid >/dev/null 2>&1; then
  rc=0
  setsid -w env -i PATH="$case_dir/bin:$tools" HOME="$case_dir" TMPDIR="$case_dir" \
    STUB_LOG="$log" STUB_BIN="$case_dir/bin" STUB_DOCKER="$stubs/docker" \
    GARDA_OS_RELEASE="$tmp/ubuntu" GARDA_MEMINFO="$tmp/mem16g" GARDA_RETRY_SECONDS=0 GARDA_APT_DIR="$case_dir/apt" \
    sh -s -- --repo "$src" --dir "$root" --host patrol.example.co.id --offsite "$case_dir/offsite" \
    < "$repo/install.sh" > "$out" 2>&1 || rc=$?
  status 1; says 'ERROR.*--ghcr-token is required'
else
  echo "skip: $name (no setsid)"
fi

# ── fresh install ───────────────────────────────────────────────────────────
new_case "fresh install"
install_ok
status 0
called '^make env$'; called '^make certs$'; called '^make preflight$'; called '^make up$'; not_called 'pg_dump'
called 'curl .*https://patrol\.example\.co\.id/ready'
says 'https://patrol\.example\.co\.id'; says 'securepatrol-ca\.crt'
[ -f "$(envfile)" ] || bad ".env missing"
grep -qx "OFFSITE_BACKUP_REPO=$case_dir/offsite" "$(envfile)" || bad "--offsite not written to .env"
grep -qx 'GHCR_TOKEN=test-pat' "$(envfile)" || bad "--ghcr-token not written to .env"
case $(ls -l "$(envfile)") in -rw-------*) ;; *) bad ".env is not mode 600" ;; esac
grep -E '(PASSWORD|SECRET|_KEY)=.{20,}' "$(envfile)" | cut -d= -f2- > "$case_dir/secrets"
[ "$(wc -l < "$case_dir/secrets")" -ge 10 ] || bad "expected generated secrets in .env"
! grep -qFf "$case_dir/secrets" "$out" || bad "a secret from .env was printed"
fresh_case=$case_dir

# ── re-run: keeps everything ────────────────────────────────────────────────
name="re-run keeps secrets and certificate, dumps the databases first"
root="$fresh_case/opt"; case_dir=$fresh_case; log="$fresh_case/calls"; out="$fresh_case/out"
cp "$(envfile)" "$fresh_case/env.before"
cp "$root/infra/nginx/certs/cert.pem" "$fresh_case/cert.before"
: > "$log"
run STUB_RUNNING=1 STUB_VOLUMES=infra_pgdata STUB_STACK_DIR="$root/infra" -- --offsite /srv/elsewhere
status 0
not_called 'make env'; not_called 'make certs'; called 'pg_dump'; called '^make up$'
ls "$root"/infra/backups/*-install-rerun/securepatrol.dump >/dev/null 2>&1 || bad "no install-rerun dump"
cmp -s "$(envfile)" "$fresh_case/env.before" || bad ".env changed"
cmp -s "$root/infra/nginx/certs/cert.pem" "$fresh_case/cert.before" || bad "certificate changed"
says 'WARN.*--offsite'

name="re-run with a different --host"
: > "$log"
run -- --host other.example.co.id
status 1; says 'FAIL.*patrol\.example\.co\.id'; not_called '^make'
cmp -s "$(envfile)" "$fresh_case/env.before" || bad ".env changed"

name="re-run with --ghcr-token is warned and ignored (D-117)"
: > "$log"
run STUB_RUNNING=1 STUB_STACK_DIR="$root/infra" -- --ghcr-token rotated-pat-should-not-stick
status 0; says 'WARN.*--ghcr-token'
grep -qx 'GHCR_TOKEN=test-pat' "$(envfile)" || bad "re-run with --ghcr-token rewrote the token (must go through the web UI)"

name="a failed pre-update dump stops the run"
: > "$log"
run STUB_RUNNING=1 STUB_STACK_DIR="$root/infra" STUB_DUMP_FAIL=1 --
status 1; not_called '^make up$'

# ── failures explain themselves ─────────────────────────────────────────────
new_case "make up fails"
run STUB_MAKE_FAIL=up -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite"
status 1; says 'boom from up'; says 'FAILED.*start of the stack'; says 'safe to run again'; says 'docker compose ps'
quiet 'GARDA is running'

new_case "stack starts but does not answer"
run STUB_HEALTH=no -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite"
status 1; says 'FAILED.*health'; quiet 'GARDA is running'

new_case "IP address behind NAT: health checks go through localhost"
run -- --host 203.0.113.7 --ghcr-token test-pat --offsite "$case_dir/offsite"
status 0
called 'curl .*--connect-to ::127\.0\.0\.1: .*https://203\.0\.113\.7/ready'

# A default ACL on a parent directory makes the kernel ignore umask (the CI
# runner's /opt has one): new files holding secrets must still end up 600.
new_case ".env stays 600 under a default ACL"
if command -v setfacl >/dev/null 2>&1; then
  setfacl -d -m u::rwx,g::rwx,o::rwx "$case_dir"
  install_ok
  status 0
  case $(ls -l "$(envfile)") in -rw-------*) ;; *) bad ".env is not mode 600" ;; esac
else
  echo "skip: $name (no setfacl)"
fi

# ── bare server ─────────────────────────────────────────────────────────────
new_case "no Docker: installed from Docker's apt repository"
rm "$case_dir/bin/docker"
install_ok
status 0
called '^apt-get .*install .*docker-ce docker-ce-cli containerd\.io docker-buildx-plugin docker-compose-plugin'
called 'curl .*download\.docker\.com/linux/ubuntu/gpg'
called '^systemctl enable --now docker'

new_case "Docker removed but its volumes remain: still no new secrets"
rm "$case_dir/bin/docker"
run STUB_VOLUMES=infra_pgdata -- --host patrol.example.co.id
status 1; says 'infra_pgdata'; says 'restore'; not_called '^make'

# ── review of PR #107 ───────────────────────────────────────────────────────
for h in patrol.example.co.id. a..b -bad 999.1.1.1 'under_score'; do
  new_case "bad --host $h is refused before anything changes"
  run -- --host "$h"
  status 1; says 'FAIL.*--host'; untouched
done
for h in 10.1.2.3 patrol server-1.lan; do
  new_case "good --host $h"
  run -- --host "$h" --check
  status 0
done

new_case "lost .env without a checkout: the advice works"
run STUB_VOLUMES=infra_pgdata -- --host patrol.example.co.id
status 1; says "restore .*$root/infra/.env"
mkdir -p "$root/infra"
cp "$fresh_case/env.before" "$root/infra/.env"
run STUB_VOLUMES=infra_pgdata -- --offsite "$case_dir/offsite"
status 0; not_called 'make env'; called '^make up$'
cmp -s "$(envfile)" "$fresh_case/env.before" || bad "restored .env changed"
[ -f "$root/infra/Makefile" ] || bad "source not cloned around the restored .env"

foreign() { mkdir -p "$1/infra" && printf 'env up:\n\t@echo FOREIGN\n' > "$1/infra/Makefile"; }
new_case "another project's infra/Makefile is not run"
foreign "$root"
run -- --host patrol.example.co.id
status 1; says 'FAIL.*not a GARDA checkout'; not_called '^make'

new_case "an unrelated compose project named infra"
foreign "$case_dir/other"
run STUB_STACK_DIR="$case_dir/other/infra" -- --host patrol.example.co.id
status 1; says 'FAIL.*not GARDA'; quiet 'with --dir'; untouched

new_case "a GARDA stack from another directory: told to use it"
run STUB_STACK_DIR="$fresh_case/opt/infra" -- --host patrol.example.co.id
status 1; says "with --dir $fresh_case/opt"

leftovers() { for f in "$root" "$root".partial.*; do [ ! -e "$f" ] || bad "left behind: $f"; done; }
new_case "--ref installs that commit; re-running the same command is fine"
install_ok_ref() { run -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite" --ref "$old_ref"; }
install_ok_ref
status 0; quiet 'WARN.*--ref'
[ "$(git -C "$root" rev-parse HEAD)" = "$old_ref" ] || bad "wrong commit checked out"
install_ok_ref
status 0
: > "$log"
run -- --ref "$(git -C "$src" rev-parse HEAD)"
status 1; says 'FAIL.*--ref'; not_called '^make'
run -- --repo /nowhere
status 1; says 'FAIL.*--repo'; not_called '^make'

new_case "no --ref: says the tip of the branch is installed"
install_ok
status 0; says 'WARN.*--ref'

new_case "unknown --ref leaves nothing behind"
run -- --host patrol.example.co.id --ref does-not-exist
status 1; says 'FAILED.*source'; leftovers; not_called '^make'

new_case "failed clone leaves nothing behind"
run -- --host patrol.example.co.id --repo /nowhere
status 1; says 'FAILED.*source'; leftovers
quiet 'docker compose ps'

new_case "credentials in --repo are refused and not repeated"
run -- --host patrol.example.co.id --repo https://me:s3cr3t-token@example.com/r.git
status 1; says 'credentials'; quiet 's3cr3t'; untouched

new_case "snap Docker"
run STUB_DOCKER_ROOT=/var/snap/docker/common/var-lib-docker -- --host patrol.example.co.id
status 1; says 'FAIL.*snap'; untouched

new_case "no buildx"
run STUB_BUILDX=no -- --host patrol.example.co.id
status 1; says 'FAIL.*buildx'; untouched

new_case "stack subnet clashes with a route"
run STUB_ROUTES=default,172.28.0.0/16 -- --host patrol.example.co.id
status 1; says 'FAIL.*172\.28\.0\.0/24.*--subnet'; untouched
run STUB_ROUTES=default,172.28.0.0/16 -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite" --subnet 10.231.7.0/24
status 0
grep -qx 'SP_DOCKER_SUBNET=10.231.7.0/24' "$(envfile)" || bad "--subnet not written to .env"

new_case "our own bridge is not a clash"
run STUB_ROUTES=172.28.0.0/24 STUB_RUNNING=1 -- --host patrol.example.co.id --check
status 0

new_case "a network left by a half-failed run is not a clash"
run STUB_ROUTES=172.28.0.0/24 STUB_NETWORK=1 -- --host patrol.example.co.id --check
status 0

new_case "download.docker.com unreachable on a bare server"
rm "$case_dir/bin/docker"
run STUB_UNREACHABLE=download.docker.com -- --host patrol.example.co.id
status 1; says 'FAIL.*download\.docker\.com'; untouched

new_case "repository unreachable"
run STUB_UNREACHABLE=github.com -- --host patrol.example.co.id --repo https://github.com/x/y.git
status 1; says 'FAIL.*github\.com'; untouched

new_case "an unreachable image registry only warns"
run STUB_UNREACHABLE=quay.io -- --host patrol.example.co.id --check
status 0; says 'WARN.*quay\.io'

new_case "failed apt step removes the apt source it added"
rm "$case_dir/bin/docker"
run STUB_APT_FAIL=1 -- --host patrol.example.co.id
status 1; says 'FAILED.*Docker'; quiet 'docker compose ps'
[ ! -e "$case_dir/apt/sources.list.d/docker.list" ] || bad "docker.list left behind"

new_case "re-run after a half-failed first run"
run STUB_MAKE_FAIL=certs -- --host patrol.example.co.id --ghcr-token test-pat --offsite "$case_dir/offsite"
status 1
cp "$(envfile)" "$case_dir/env.first"
: > "$log"
run --
status 0; not_called 'make env'; called '^make certs$'; called '^make up$'
cmp -s "$(envfile)" "$case_dir/env.first" || bad ".env changed"

new_case "no command can read the rest of a piped script"
install_ok
: > "$log"
echo LEFTOVER | env -i PATH="$case_dir/bin:$tools" HOME="$case_dir" TMPDIR="$case_dir" STUB_LOG="$log" \
  GARDA_OS_RELEASE="$tmp/ubuntu" GARDA_MEMINFO="$tmp/mem16g" GARDA_RETRY_SECONDS=0 \
  sh "$root/install.sh" > "$out" 2>&1 || bad "run from the checkout failed"
called '^make up$'; not_called 'stdin leaked'

new_case "a restrictive umask does not make the source unreadable"
saved=$(umask); umask 077
install_ok
umask "$saved"
status 0
case $(ls -l "$root/infra/Makefile") in -rw-r--r--*) ;; *) bad "cloned files are not world-readable" ;; esac

new_case "a truncated download runs nothing"
size=$(wc -c < "$repo/install.sh")
cut=2
while [ "$cut" -le 60 ]; do
  head -c "$((size - cut))" "$repo/install.sh" \
    | env -i PATH="$case_dir/bin:$tools" STUB_LOG="$log" GARDA_OS_RELEASE="$tmp/ubuntu" GARDA_MEMINFO="$tmp/mem16g" \
      sh -s -- --check --host patrol.example.co.id --dir "$root" > "$out" 2>&1 || true
  ! grep -q 'checking the server' "$out" || { bad "ran with the last $cut bytes missing"; break; }
  cut=$((cut + 1))
done

new_case "re-run dumps never push out other database dumps"
mkdir -p "$case_dir/infra/backups"
cp -R "$repo/infra/scripts" "$case_dir/infra/"
cp "$fresh_case/env.before" "$case_dir/infra/.env"
i=10
while [ "$i" -le 19 ]; do mkdir "$case_dir/infra/backups/202601${i}T000000Z-pre-v1.0.$i"; i=$((i + 1)); done
dump() { env -i PATH="$case_dir/bin:$tools" STUB_LOG="$log" sh "$case_dir/infra/scripts/backup-db.sh" "$1" > "$out" 2>&1 || bad "backup-db $1 failed"; }
count() { ls -d "$case_dir"/infra/backups/*"$1"* 2>/dev/null | wc -l | tr -d ' '; }
dump install-rerun
[ "$(count -pre-v)" = 10 ] || bad "a re-run dump removed a pre-deploy dump"
dump manual
[ "$(count -install-rerun)" = 1 ] || bad "another dump removed the re-run dump"
[ "$(count Z-)" = 11 ] || bad "other labels are no longer limited to 10: $(count Z-)"

# ── drift: the port list follows the compose files ──────────────────────────
new_case "every published port is checked"
: > "$out"
published=$(sed -n 's/^ *- "\([0-9.]*:\)\{0,1\}\([0-9][0-9]*\):[0-9][0-9]*".*/\2/p' \
  "$repo/infra/docker-compose.yml" "$repo/infra/docker-compose.app.yml" "$repo/infra/docker-compose.ops.yml" | sort -u)
[ -n "$published" ] || bad "no ports found in the compose files"
listed=" $(grep -E '^(PUBLIC|LOCAL)_PORTS=' "$repo/install.sh" 2>/dev/null | cut -d'"' -f2 | tr '\n' ' ') "
for p in $published; do
  case $listed in *" $p "*) ;; *) bad "port $p is published but not in install.sh" ;; esac
done

echo
[ "$fails" = 0 ] || { echo "test-install: $fails failure(s)"; exit 1; }
echo "test-install: all $n cases passed"
