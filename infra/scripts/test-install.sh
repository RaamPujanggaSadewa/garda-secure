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
for t in sh dirname basename mktemp openssl make git grep sed awk cut tr cat cp mv rm mkdir chmod \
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
stub curl 'echo "curl $*" >> "$STUB_LOG"; [ "${STUB_HEALTH:-ok}" = ok ] || exit 22
out=; while [ $# -gt 0 ]; do [ "$1" != -o ] || out=$2; shift; done
case $out in ""|/dev/null) ;; *) : > "$out" ;; esac'
# apt-get "installs" docker by dropping the docker stub into the PATH.
stub apt-get 'echo "apt-get $*" >> "$STUB_LOG"
case " $* " in *" docker-ce "*) cp "$STUB_DOCKER" "$STUB_BIN/docker" ;; esac'
stub docker 'case "$*" in
  info*) [ "${STUB_DAEMON:-up}" = up ] ;;
  "compose version --short") echo "${STUB_COMPOSE:-2.39.1}" ;;
  "volume ls "*) [ -z "${STUB_VOLUMES:-}" ] || printf "%s\n" $STUB_VOLUMES ;;
  "ps -a "*) [ -z "${STUB_STACK_DIR:-}" ] || echo "$STUB_STACK_DIR" ;;
  "ps -q "*) [ -z "${STUB_RUNNING:-}" ] || echo abc123 ;;
  *) echo "docker $*" >> "$STUB_LOG" ;;
esac'
# make env/certs are real (they are what must not overwrite); the rest needs a stack.
stub make 'for a in "$@"; do case $a in env|certs|preflight|up|backup-db) target=$a ;; esac; done
echo "make $target" >> "$STUB_LOG"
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
git -C "$src" -c user.name=t -c user.email=t@example.invalid commit -qm src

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
install_ok() { run -- --host patrol.example.co.id --offsite "$case_dir/offsite"; }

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

# ── fresh install ───────────────────────────────────────────────────────────
new_case "fresh install"
install_ok
status 0
called '^make env$'; called '^make certs$'; called '^make preflight$'; called '^make up$'; not_called 'make backup-db'
called 'curl .*https://patrol\.example\.co\.id/ready'
says 'https://patrol\.example\.co\.id'; says 'securepatrol-ca\.crt'
[ -f "$(envfile)" ] || bad ".env missing"
grep -qx "OFFSITE_BACKUP_REPO=$case_dir/offsite" "$(envfile)" || bad "--offsite not written to .env"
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
not_called 'make env'; not_called 'make certs'; called '^make backup-db$'; called '^make up$'
cmp -s "$(envfile)" "$fresh_case/env.before" || bad ".env changed"
cmp -s "$root/infra/nginx/certs/cert.pem" "$fresh_case/cert.before" || bad "certificate changed"
says 'WARN.*--offsite'

name="re-run with a different --host"
: > "$log"
run -- --host other.example.co.id
status 1; says 'FAIL.*patrol\.example\.co\.id'; not_called '^make'
cmp -s "$(envfile)" "$fresh_case/env.before" || bad ".env changed"

name="a failed pre-update dump stops the run"
: > "$log"
run STUB_RUNNING=1 STUB_STACK_DIR="$root/infra" STUB_MAKE_FAIL=backup-db --
status 1; not_called '^make up$'

# ── failures explain themselves ─────────────────────────────────────────────
new_case "make up fails"
run STUB_MAKE_FAIL=up -- --host patrol.example.co.id --offsite "$case_dir/offsite"
status 1; says 'boom from up'; says 'FAILED.*start of the stack'; says 'safe to run again'; says 'docker compose ps'
quiet 'GARDA is running'

new_case "stack starts but does not answer"
run STUB_HEALTH=no -- --host patrol.example.co.id --offsite "$case_dir/offsite"
status 1; says 'FAILED.*health'; quiet 'GARDA is running'

new_case "IP address behind NAT: health checks go through localhost"
run -- --host 203.0.113.7 --offsite "$case_dir/offsite"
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
