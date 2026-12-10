#!/bin/sh
# One-command install of GARDA on an Ubuntu server (TAQ-35, runbook §1).
#   REF=<release tag or commit id>
#   curl -fsSL "https://raw.githubusercontent.com/mikbalt/garda-secure/$REF/install.sh" \
#     | sudo sh -s -- --ref "$REF" --host patrol.example.co.id
# It checks the server, installs what is missing (Docker, make, jq, ...), clones
# the repository and then runs the usual make targets in infra/: env, certs,
# preflight, up. Safe to run again: an existing infra/.env, certificate, signer
# key and data volume are kept; the source tree is never updated (upgrades:
# runbook §7). It prints no secrets.
set -eu

REPO_URL=https://github.com/mikbalt/garda-secure.git
DEFAULT_DIR=/opt/securepatrol
# Host ports of the compose files (checked by infra/scripts/test-install.sh).
PUBLIC_PORTS="80 443 9443"
LOCAL_PORTS="5432 6379 9000 9001 8081 9090 9093 3001"

usage() {
  cat <<EOF
Usage: sudo sh install.sh --host <dns-name-or-ip> --ghcr-token <token> [options]
  --host NAME     address browsers and tablets use to reach this server
                  (needed on the first run; kept in infra/.env afterwards)
  --ghcr-token T  per-customer GHCR read:packages PAT, written to .env mode
                  600 (first run only, required non-interactively; rotation
                  goes through the web UI, D-117)
  --offsite DIR   mounted second disk or NAS share for the off-site backup
                  (first run only; default /mnt/securepatrol-offsite)
  --dir DIR       where to install (default $DEFAULT_DIR)
  --repo URL      repository to clone (default $REPO_URL)
  --ref REF       release tag or commit to install (default: the tip of the
                  default branch; on a re-run it must match what is installed)
  --subnet CIDR   Docker network of the stack, if 172.28.0.0/24 is taken on
                  this network (first run only)
  --check         only check the server; change nothing
EOF
}

info() { echo "==> $*"; }
fail() { echo "FAIL:  $*"; fails=$((fails + 1)); }
warn() { echo "WARN:  $*"; }
ok()   { echo "ok:    $*"; }
die()  { echo "ERROR: $*" >&2; exit 1; }

# step DESCRIPTION COMMAND... — run it, or explain where we stopped
step() {
  what=$1
  shift
  info "$what"
  "$@" || failed "$what"
}

failed() {
  cat >&2 <<EOF

FAILED at step: $1
  The messages above say why. Nothing was deleted. Fix the cause and run the
  same command again; it is safe to run again.
EOF
  if [ -f "$envfile" ] && is_garda "$root"; then
    cat >&2 <<EOF
    state of the stack:  cd $root/infra && sudo docker compose ps -a
    logs of one service: sudo docker compose logs --tail=100 <service>
    known problems:      docs/runbook.md section 11
EOF
  fi
  exit 1
}

# env_value KEY — a plain value from infra/.env ("" if there is none)
env_value() {
  [ -f "$envfile" ] || return 0
  sed -n "s/^$1=//p" "$envfile" | head -n 1 | tr -d '\r'
}

is_ip_like() { case $1 in *[!0-9.]*) return 1 ;; esac; }

# The rules of infra/scripts/lib.sh, needed here before there is a checkout.
is_ipv4() {
  printf '%s' "$1" | grep -Eq '^((25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\.){3}(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])$'
}
is_hostname() {
  printf '%s' "$1" | grep -Eq '^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$' \
    && [ "${#1}" -le 253 ]
}

# Only a GARDA tree is ever run as root; "infra/Makefile" alone is common.
is_garda() {
  [ -f "$1/infra/scripts/gen-env.sh" ] && grep -q '^# GARDA operations shortcuts' "$1/infra/Makefile" 2>/dev/null
}

# A directory holding nothing but a restored infra/.env.
env_only() {
  [ "$(ls -A "$1" 2>/dev/null)" = infra ] && [ "$(ls -A "$1/infra" 2>/dev/null)" = .env ]
}

# ── host checks: report every problem, change nothing ───────────────────────

check_os() {
  [ -r "$os_release" ] || { fail "cannot read $os_release: this installer needs Ubuntu"; return; }
  os_id=$(sed -n 's/^ID=//p' "$os_release" | tr -d '"')
  os_version=$(sed -n 's/^VERSION_ID=//p' "$os_release" | tr -d '"')
  codename=$(sed -n 's/^VERSION_CODENAME=//p' "$os_release" | tr -d '"')
  if [ "$os_id" != ubuntu ]; then
    fail "this installer needs Ubuntu (found: ${os_id:-unknown}). On other Linux follow runbook §1 by hand."
  elif [ "$os_version" != 24.04 ]; then
    warn "Ubuntu $os_version: the installer is only tested on 24.04"
  else
    ok "Ubuntu $os_version"
  fi
  arch=$(uname -m)
  case $arch in
    x86_64) ;;
    aarch64|arm64) warn "CPU $arch: the installer is only tested on x86_64" ;;
    *) fail "unsupported CPU $arch (64-bit x86_64 or arm64 needed)" ;;
  esac
}

check_address() {
  installed_host=$(env_value SERVER_HOST)
  if [ -n "$installed_host" ]; then
    if [ -n "$host" ] && [ "$host" != "$installed_host" ]; then
      fail "this server is installed as $installed_host (SERVER_HOST in $envfile), not $host. Changing the address: runbook §1 \"One address\"."
    fi
    host=$installed_host
  fi
  if [ -z "$host" ]; then
    ip=$(hostname -I 2>/dev/null | awk '{print $1}')
    fail "--host is required: the DNS name or IP address browsers and tablets will use${ip:+ (this server has IP $ip)}"
    return
  fi
  if is_ip_like "$host"; then valid=is_ipv4; else valid=is_hostname; fi
  if ! "$valid" "$host"; then
    fail "--host must be a DNS name or IPv4 address without https://, port, path or trailing dot: $host"
    return
  fi
  if [ "$host" = localhost ] && [ "${PREFLIGHT_ALLOW_LOCALHOST:-0}" != 1 ]; then
    fail "--host localhost: tablets and other PCs cannot reach the server by that name"
    return
  fi
  if ! is_ip_like "$host" && ! getent hosts "$host" >/dev/null 2>&1; then
    warn "$host does not resolve on this server yet: add the DNS record before devices can connect"
  fi
  ok "server address $host"
}

check_resources() {
  mem_kb=$(awk '/^MemTotal:/ {print $2}' "$meminfo" 2>/dev/null || true)
  if [ -z "$mem_kb" ]; then
    warn "cannot read the memory size"
  elif [ "$mem_kb" -lt 3500000 ]; then
    fail "not enough memory: $((mem_kb / 1024)) MB, the stack needs at least 4 GB (8 GB recommended)"
  elif [ "$mem_kb" -lt 7500000 ]; then
    warn "$((mem_kb / 1024)) MB memory: 8 GB is recommended"
  else
    ok "memory $((mem_kb / 1024)) MB"
  fi
  disk_path=/var/lib/docker
  [ -d "$disk_path" ] || disk_path=/
  free_gb=$(df -Pk "$disk_path" | awk 'NR==2 {print int($4 / 1048576)}')
  if [ "$free_gb" -lt 10 ]; then
    fail "not enough free disk space: ${free_gb} GB on $disk_path, building and running the stack needs at least 10 GB"
  elif [ "$free_gb" -lt 40 ]; then
    warn "${free_gb} GB free on $disk_path: photos and backups grow, 40 GB or more is recommended"
  else
    ok "free disk ${free_gb} GB"
  fi
}

# Data volumes without the .env that holds their passwords and keys.
orphaned_data() {
  [ ! -f "$envfile" ] || return 0
  volumes=$(docker volume ls -q --filter "label=com.docker.compose.project=$project" | tr '\n' ' ')
  [ -n "$volumes" ] || return 0
  echo "data of an earlier install exists (volumes: ${volumes% }) but $envfile does not. New secrets would not open that data: restore the old .env (password manager or off-site backup, runbook §5) as $envfile (mode 600; create the directories if needed) and run again. If the volumes belong to another application whose Compose project is also called '$project', GARDA cannot be installed beside it."
}

check_docker() {
  command -v docker >/dev/null 2>&1 || { ok "Docker is not installed yet (will be installed)"; return; }
  if ! docker info >/dev/null 2>&1; then
    fail "Docker is installed but its daemon does not answer: sudo systemctl enable --now docker"
    return
  fi
  case $(docker info --format '{{.DockerRootDir}}' 2>/dev/null) in
    */snap/*) fail "Docker is the snap package, which cannot mount files from $root. Replace it with Docker's apt packages (\"snap remove docker\" deletes its containers and images: save what you need first)." ;;
  esac
  docker buildx version >/dev/null 2>&1 \
    || fail "docker buildx is missing: install docker-buildx-plugin (Docker's apt repository) or docker-buildx (Ubuntu's)"
  compose_version=$(docker compose version --short 2>/dev/null | sed 's/^v//') || compose_version=
  major=${compose_version%%.*}
  minor=${compose_version#*.}
  minor=${minor%%.*}
  if [ -z "$compose_version" ]; then
    fail "Docker Compose v2 is missing: install the docker-compose-plugin package (Docker's apt repository) or docker-compose-v2 (Ubuntu's)"
  elif [ "$major" -lt 2 ] || { [ "$major" -eq 2 ] && [ "$minor" -lt 24 ]; }; then
    fail "Docker Compose $compose_version is too old, 2.24 or newer is needed. The installer does not replace an existing Docker: upgrade it, then run again."
  else
    ok "Docker with Compose $compose_version"
  fi

  stack_dir=$(docker ps -a --filter "label=com.docker.compose.project=$project" \
    --format '{{.Label "com.docker.compose.project.working_dir"}}' | head -n 1)
  have_stack_running=$(docker ps -q --filter "label=com.docker.compose.project=$project" | head -n 1)
  # Containers or the network of an earlier run: our own route, not a clash.
  have_stack=$stack_dir$(docker network ls -q --filter "label=com.docker.compose.project=$project" | head -n 1)
  if [ -n "$stack_dir" ] && [ "$stack_dir" != "$root/infra" ]; then
    if is_garda "${stack_dir%/infra}"; then
      fail "GARDA already runs from $stack_dir: run the installer with --dir ${stack_dir%/infra} instead"
    else
      fail "a Docker Compose project named '$project' that is not GARDA (or whose directory is gone) was started from $stack_dir. The names would collide: remove that project, or install GARDA on another server."
    fi
    return
  fi
  orphans=$(orphaned_data)
  [ -z "$orphans" ] || fail "$orphans"
}

check_subnet() {
  [ -z "$have_stack$have_stack_running" ] && command -v ip >/dev/null 2>&1 || return 0
  wanted=${subnet:-$(env_value SP_DOCKER_SUBNET)}
  wanted=${wanted:-172.28.0.0/24}
  clash=$(ip -4 route show 2>/dev/null | awk -v want="$wanted" '
    function num(a,   o) { split(a, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
    BEGIN { split(want, w, "/") }
    $1 ~ /^[0-9]/ {
      len = split($1, r, "/") > 1 ? r[2] : 32
      size = 2 ^ (32 - (len + 0 < w[2] + 0 ? len : w[2]))
      if (int(num(r[1]) / size) == int(num(w[1]) / size)) { print $1; exit }
    }')
  [ -z "$clash" ] || fail "the stack network $wanted overlaps the route $clash on this server: choose a free private range with --subnet, e.g. --subnet 10.231.0.0/24 (installed server: SP_DOCKER_SUBNET in .env)"
}

# The installer never changes an existing source tree, so say when it would
# have to: --ref and --repo must not be silently ignored.
check_source() {
  if is_garda "$root"; then
    if [ -n "$ref" ]; then
      head_commit=$(git -C "$root" rev-parse HEAD 2>/dev/null || true)
      want_commit=$(git -C "$root" rev-parse -q --verify "$ref^{commit}" 2>/dev/null || true)
      [ -n "$head_commit" ] && [ "$head_commit" = "$want_commit" ] \
        || fail "--ref $ref is not what $root holds (${head_commit:-unknown}), and the installer does not change an existing source tree. Leave --ref out to run what is there; upgrades: runbook §7."
    fi
    if [ "$repo" != "$REPO_URL" ] && [ "$repo" != "$(git -C "$root" remote get-url origin 2>/dev/null || true)" ]; then
      fail "--repo is not where $root was cloned from, and the installer does not change an existing source tree"
    fi
  elif [ -n "$(ls -A "$root" 2>/dev/null)" ] && ! env_only "$root"; then
    fail "$root exists and is not a GARDA checkout: choose another --dir, or move it away"
  elif [ -z "$ref" ]; then
    warn "no --ref: this installs whatever the default branch holds today. For a server in use give a release tag or commit id (runbook §1)."
  fi
}

reachable() { curl -sS -o /dev/null --max-time 10 "$1" >/dev/null 2>&1; }

# Fail for what this script downloads itself; only warn for image registries,
# which may be served by a mirror or already be on the server.
check_network() {
  command -v curl >/dev/null 2>&1 || return 0
  if ! is_garda "$root"; then
    case $repo in
      http://*|https://*) reachable "$repo" || fail "cannot reach $repo: check DNS, the proxy and the outbound firewall" ;;
    esac
  fi
  command -v docker >/dev/null 2>&1 || reachable https://download.docker.com/ \
    || fail "cannot reach https://download.docker.com/: check DNS, the proxy and the outbound firewall"
  [ ! -f "$envfile" ] || return 0
  for url in https://registry-1.docker.io/v2/ https://quay.io/v2/ https://gcr.io/v2/; do
    reachable "$url" || warn "cannot reach $url: pulling the images may fail"
  done
}

check_ports() {
  [ -z "$have_stack_running" ] || return 0
  command -v ss >/dev/null 2>&1 || { warn "ss not found: ports not checked"; return; }
  listening=$(ss -Htlnp 2>/dev/null || true)
  for port in $PUBLIC_PORTS $LOCAL_PORTS; do
    case " $PUBLIC_PORTS " in *" $port "*) any=1 ;; *) any=0 ;; esac
    # A localhost-only port clashes only with a listener on localhost or on all addresses.
    line=$(printf '%s\n' "$listening" | awk -v p="$port" -v any="$any" '{
      n = split($4, a, ":"); if (a[n] != p) next
      ip = substr($4, 1, length($4) - length(p) - 1)
      if (any == 1 || ip == "0.0.0.0" || ip == "127.0.0.1" || ip == "*" || ip == "[::]") { print; exit }
    }')
    [ -n "$line" ] || continue
    who=$(printf '%s' "$line" | sed -n 's/.*users:(("\([^"]*\)".*/\1/p')
    fail "port $port is already in use${who:+ by $who}: stop that service (sudo ss -tlnp | grep :$port), then run again"
  done
}

check_host() {
  fails=0
  info "checking the server"
  if [ "$(id -u)" != 0 ]; then
    fail "run as root: put sudo in front of sh"
  fi
  check_os
  check_address
  check_resources
  if [ -n "$offsite" ]; then
    case $offsite in
      *[!A-Za-z0-9_./-]*) fail "--offsite must be a plain path without spaces or special characters" ;;
      /*) ;;
      *) fail "--offsite must be an absolute path" ;;
    esac
  fi
  if [ -n "$subnet" ] && ! { is_ipv4 "${subnet%/*}" && printf '%s' "$subnet" | grep -Eq '/(1[6-9]|2[0-8])$'; }; then
    fail "--subnet must be an IPv4 range from /16 to /28, e.g. 10.231.0.0/24"
  fi
  check_source
  check_network
  have_stack_running='' have_stack=''
  if [ "$(id -u)" = 0 ]; then
    check_docker
    check_ports
    check_subnet
  fi
  if [ "$fails" -gt 0 ]; then
    echo
    echo "$fails problem(s) above. Nothing was changed. Fix the FAIL lines and run again."
    exit 1
  fi
  info "host checks passed"
}

# ── install steps ───────────────────────────────────────────────────────────

# A fresh cloud server often holds the apt lock for its first updates.
apt_get() { DEBIAN_FRONTEND=noninteractive apt-get -o DPkg::Lock::Timeout=600 -q "$@"; }

install_packages() {
  missing=
  for p in curl git make openssl jq; do
    command -v "$p" >/dev/null 2>&1 || missing="$missing $p"
  done
  [ -n "$missing" ] || return 0
  apt_get update
  # shellcheck disable=SC2086 # the package list is split on purpose
  apt_get install -y ca-certificates $missing
}

# https://docs.docker.com/engine/install/ubuntu/
install_docker() {
  command -v docker >/dev/null 2>&1 && return 0
  mkdir -p "$apt_dir/keyrings" "$apt_dir/sources.list.d" \
    && curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o "$apt_dir/keyrings/docker.asc" \
    && chmod a+r "$apt_dir/keyrings/docker.asc" || return 1
  list=$apt_dir/sources.list.d/docker.list
  added=''
  if [ ! -e "$list" ] && [ ! -e "$apt_dir/sources.list.d/docker.sources" ]; then
    echo "deb [arch=$(dpkg --print-architecture) signed-by=$apt_dir/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $codename stable" \
      > "$list" || return 1
    added=$list
  fi
  if ! { apt_get update && apt_get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin; }; then
    # a source that does not work would break every later apt run
    [ -z "$added" ] || rm -f "$added"
    return 1
  fi
  systemctl enable --now docker
}

# TAQ-37 Part 2 PR 1: install the host-agent (design 2.1.1). Idempotent;
# a second run rebuilds the binary from the current checkout and re-installs
# the units. The toolchain runs in a container so the host needs no Go.
install_host_agent() {
  # In the stubbed test harness (infra/scripts/test-install.sh) there is no
  # useradd on PATH; the real install is exercised by ci-installer.yml.
  if ! command -v useradd >/dev/null 2>&1; then
    info "useradd not available; skipping host-agent install (stubbed harness)"
    return 0
  fi
  mkdir -p "$root/dist" || return 1
  docker run --rm \
    -v "$root:/src" -w /src/backend \
    docker.io/library/golang:1.26-alpine \
    go build -o /src/dist/garda-host-agent ./cmd/garda-host-agent || return 1
  install -m 0755 "$root/dist/garda-host-agent" /usr/local/bin/garda-host-agent || return 1

  getent passwd garda-host-agent >/dev/null 2>&1 || \
    useradd --system --no-create-home --home-dir /var/lib/garda-host-agent \
      --shell /usr/sbin/nologin garda-host-agent || return 1
  usermod -aG docker garda-host-agent || return 1
  # Shared GID 10100 (garda-api) between the Dockerfile's `app` user (uid 10100)
  # and the agent: the API writes request files that the agent must read, and
  # the agent writes result files that the API must read. SGID (2770) on the
  # bind-mounted dirs forces inherited group ownership regardless of writer
  # (D-120). The in-progress dir stays agent-only; the API never sees it.
  getent group garda-api >/dev/null 2>&1 || groupadd -g 10100 -r garda-api || return 1
  usermod -aG garda-api garda-host-agent || return 1
  install -d -o garda-host-agent -g garda-host-agent -m 0750 \
    /srv/garda-agent /var/lib/garda-host-agent || return 1
  install -d -o garda-host-agent -g garda-api -m 2770 \
    /srv/garda-agent/requests /srv/garda-agent/results || return 1
  install -d -o garda-host-agent -g garda-host-agent -m 0750 \
    /srv/garda-agent/in-progress || return 1

  install -m 0644 "$root/infra/systemd/garda-host-agent.service" \
    /etc/systemd/system/garda-host-agent.service || return 1
  install -m 0644 "$root/infra/systemd/garda-host-agent.socket" \
    /etc/systemd/system/garda-host-agent.socket || return 1
  systemctl daemon-reload || return 1
  systemctl enable --now garda-host-agent.socket garda-host-agent.service
}

# Clone next to the target and rename, so a failed clone leaves nothing behind.
fetch_source() {
  is_garda "$root" && return 0
  part=$root.partial.$$
  mkdir -p "$(dirname -- "$root")" \
    && git clone --quiet "$repo" "$part" \
    && { [ -z "$ref" ] || git -C "$part" checkout --quiet "$ref"; } \
    || { rm -rf "$part"; return 1; }
  if env_only "$root"; then
    # keep the restored .env; the old directory goes only once all is in place
    cp -p "$envfile" "$part/infra/.env" && mv "$root" "$root.restored.$$" && mv "$part" "$root" \
      && rm -rf "$root.restored.$$" || { rm -rf "$part"; return 1; }
  else
    { [ ! -d "$root" ] || rmdir "$root"; } && mv "$part" "$root" || { rm -rf "$part"; return 1; }
  fi
}

# set_env KEY VALUE — only used on the .env this run has just created.
set_env() {
  # cp -p first: the new file keeps mode 600 even where umask is ignored.
  cp -p "$envfile" "$envfile.new" \
    && sed "s|^$1=.*|$1=$2|" "$envfile" > "$envfile.new" \
    && mv "$envfile.new" "$envfile"
}

create_env() {
  if [ -f "$envfile" ]; then
    info "keeping the existing $envfile (secrets are not changed)"
    [ -z "$offsite" ] || warn "--offsite is ignored: edit OFFSITE_BACKUP_REPO in $envfile instead"
    [ -z "$subnet" ] || warn "--subnet is ignored: edit SP_DOCKER_SUBNET in $envfile instead"
    [ -z "$ghcr_token" ] || warn "--ghcr-token is ignored: rotate via the web UI (Settings -> System status, D-117)"
    return 0
  fi
  # Again: Docker may only just have been installed over an old data directory.
  orphans=$(orphaned_data)
  [ -z "$orphans" ] || { echo "$orphans" >&2; return 1; }
  # TAQ-37 Part 2 PR 3 (D-117): the GHCR read:packages PAT is required at
  # first install so docker pull can reach the private registry. A missing
  # flag prompts /dev/tty (interactive = controlling terminal writable; a
  # bare `-e /dev/tty` is not enough because CI runners pass that check but
  # the open fails). Non-interactive without the flag is a fail-closed die.
  if [ -z "$ghcr_token" ]; then
    # Parens (subshell) — a failed > /dev/tty inside `{ }` terminates a
    # non-interactive dash under `set -e` (POSIX "redirect error" rule),
    # bypassing the if-condition's -e exemption; a subshell contains it.
    if ( : > /dev/tty ) 2>/dev/null; then
      printf 'GHCR read:packages token (one line, hidden): ' > /dev/tty
      stty -echo < /dev/tty 2>/dev/null || true
      IFS= read -r ghcr_token < /dev/tty || ghcr_token=''
      stty echo < /dev/tty 2>/dev/null || true
      printf '\n' > /dev/tty
    fi
    [ -n "$ghcr_token" ] || die "--ghcr-token is required on a first non-interactive install: the per-customer GHCR read:packages PAT (D-117). Pass it on the command line (installers via curl | sudo sh can also use -s -- --ghcr-token <token>)."
  fi
  make -C "$root/infra" env SERVER_HOST="$host" >/dev/null || return 1
  [ -z "$offsite" ] || set_env OFFSITE_BACKUP_REPO "$offsite" || return 1
  [ -z "$subnet" ] || set_env SP_DOCKER_SUBNET "$subnet" || return 1
  set_env GHCR_TOKEN "$ghcr_token" || return 1
  chmod 600 "$envfile" || return 1
  mkdir -p "$(env_value OFFSITE_BACKUP_REPO)"
}

create_certificates() {
  if [ -f "$root/infra/nginx/certs/cert.pem" ]; then
    info "keeping the existing certificate (renewal: make certs-renew)"
    return 0
  fi
  make -C "$root/infra" certs
}

# A re-run may start newer code (someone updated the checkout), and database
# migrations only go forward: dump first, like scripts/deploy.sh does.
backup_before_update() {
  [ -n "$(docker ps -q --filter "label=com.docker.compose.project=$project" \
    --filter label=com.docker.compose.service=postgres)" ] || return 0
  # this label is never rotated away and never pushes out other dumps
  step "backing up the running databases" sh "$root/infra/scripts/backup-db.sh" install-rerun
}

# Connect to localhost but keep the name for TLS: behind NAT a server often
# cannot reach its own public address, and DNS may not be set up yet.
wait_for() { # URL
  i=0
  until curl -fsS -o /dev/null --max-time 10 --connect-to ::127.0.0.1: --cacert "$root/infra/nginx/certs/ca.pem" "$1"; do
    i=$((i + 1))
    [ "$i" -lt 30 ] || return 1
    sleep "$retry_seconds"
  done
  ok "$1"
}

check_health() {
  realms=$(env_value KEYCLOAK_REALMS)
  wait_for "https://$host/health" && wait_for "https://$host/ready" \
    && wait_for "https://$host/auth/realms/${realms%%,*}/.well-known/openid-configuration"
}

summary() {
  took=$(($(date +%s) - started))
  cat <<EOF

GARDA is running at https://$host  (took $((took / 60)) min $((took % 60)) s)

Next:
  1. Copy $envfile into your password manager.
     Without SETTINGS_ENCRYPTION_KEY and OFFSITE_RESTIC_PASSWORD backups are useless.
  2. Install $root/infra/nginx/certs/securepatrol-ca.crt
     on every admin PC and tablet (runbook §6; public certificate: make acme-issue).
  3. Create users at https://$host/auth/admin/ (private networks only; from
     outside use an SSH tunnel, runbook §2). The first admin is
     KC_BOOTSTRAP_ADMIN_USERNAME / KC_BOOTSTRAP_ADMIN_PASSWORD in .env.
  4. Mount a second disk or NAS at $(env_value OFFSITE_BACKUP_REPO) (and add it to
     /etc/fstab), then take a first copy: sudo make offsite-backup (runbook §5).
  5. Set ALERT_* and SMTP_* in .env, then run: sudo make up
  Run the make commands as root, from $root/infra.
EOF
}

main() {
  umask 022 # the containers must be able to read the cloned files
  host='' offsite='' dir='' repo=$REPO_URL ref='' subnet='' ghcr_token='' check_only=0
  while [ $# -gt 0 ]; do
    case $1 in
      --check) check_only=1; shift; continue ;;
      -h|--help) usage; exit 0 ;;
      --host|--offsite|--dir|--repo|--ref|--subnet|--ghcr-token) [ $# -ge 2 ] || die "$1 needs a value" ;;
      *) usage >&2; die "unknown option $1" ;;
    esac
    case $1 in
      --host) host=$2 ;;
      --offsite) offsite=$2 ;;
      --dir) dir=$2 ;;
      --repo) repo=$2 ;;
      --ref) ref=$2 ;;
      --subnet) subnet=$2 ;;
      --ghcr-token) ghcr_token=$2 ;;
    esac
    shift 2
  done
  # It would end up in .git/config and the process list.
  case $repo in
    http://*@*|https://*@*) die "--repo must not contain credentials: use an SSH deploy key or a git credential helper" ;;
  esac
  # Overridable for the tests only.
  os_release=${GARDA_OS_RELEASE:-/etc/os-release}
  meminfo=${GARDA_MEMINFO:-/proc/meminfo}
  apt_dir=${GARDA_APT_DIR:-/etc/apt}
  retry_seconds=${GARDA_RETRY_SECONDS:-5}

  # Run from a checkout (sudo sh install.sh): install that checkout.
  if [ -z "$dir" ]; then
    dir=$DEFAULT_DIR
    case $0 in
      *install.sh) here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
                   ! is_garda "$here" || dir=$here ;;
    esac
  fi
  case $dir in /*) ;; *) die "--dir must be an absolute path" ;; esac
  root=${dir%/}
  [ ! -d "$root" ] || root=$(CDPATH='' cd -- "$root" && pwd -P)
  envfile=$root/infra/.env
  project=$(env_value COMPOSE_PROJECT_NAME)
  project=${project:-infra}
  started=$(date +%s)

  check_host
  [ "$check_only" = 0 ] || exit 0

  step "installing missing packages" install_packages
  step "installing Docker" install_docker
  step "getting the source into $root" fetch_source
  step "creating infra/.env" create_env
  step "creating the TLS certificate" create_certificates
  step "preflight checks" make -C "$root/infra" preflight
  backup_before_update
  step "installing the host agent" install_host_agent
  step "building and start of the stack (first run: several minutes)" make -C "$root/infra" up
  step "health checks" check_health
  summary
}

# Everything is in functions, stdin is closed and the call is braced: when piped
# from curl, a half downloaded script is a syntax error and runs nothing, and no
# command can swallow the rest of it.
{ main "$@" </dev/null; }
