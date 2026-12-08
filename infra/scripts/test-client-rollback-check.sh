#!/bin/sh
# Tests for client-rollback-check.sh with a stubbed docker: it names every
# account older code would show more to, and never says "none" after an error.
#   sh infra/scripts/test-client-rollback-check.sh
set -eu
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
shell=$(command -v dash || command -v sh)

mkdir -p "$tmp/infra/scripts" "$tmp/bin" "$tmp/data"
cp "$here/lib.sh" "$here/client-rollback-check.sh" "$tmp/infra/scripts/"
printf '%s\n' KEYCLOAK_REALMS=vendor,ded,gone VENDOR_REALM=vendor POSTGRES_USER=postgres POSTGRES_DB=securepatrol \
  KC_BOOTSTRAP_ADMIN_USERNAME=a KC_BOOTSTRAP_ADMIN_PASSWORD=b > "$tmp/infra/.env"

# Client A lives in the vendor realm with site a1; client G had its own realm and is inactive.
cat > "$tmp/data/clients.json" <<'J'
[{"id":"A","home_realm":null,"active":true,"sites":["a1","a2"]},{"id":"G","home_realm":"gone","active":false,"sites":["g1"]}]
J
u() { # name enabled attributes-json
  printf '{"id":"%s","username":"%s","enabled":%s,"attributes":%s}' "$1" "$1" "$2" "$3"
}
{
  printf '['
  u unbound true '{}'; printf ,
  u listed true '{"sites":["a1"]}'; printf ,
  u off false '{}'; printf ,
  u staff true '{}'; printf ,
  u bound true '{"client_org":["A"],"sites":["by-client"]}'; printf ,
  u narrowed true '{"client_org":["A"],"sites":["a1","a2"]}'; printf ,
  u bare true '{"client_org":["A"]}'; printf ,
  u foreign true '{"client_org":["A"],"sites":["a1","b1"]}'; printf ,
  u offbare false '{"client_org":["A"]}'
  printf ']'
} > "$tmp/data/vendor.users.json"
printf '[{"id":"unbound"},{"id":"listed"},{"id":"off"}]' > "$tmp/data/vendor.readonly.json"
printf '[%s]' "$(u dedreader true '{}')" > "$tmp/data/ded.users.json"
printf '[{"id":"dedreader"}]' > "$tmp/data/ded.readonly.json"
printf '[%s,%s]' "$(u goneuser true '{}')" "$(u goneoff false '{}')" > "$tmp/data/gone.users.json"
printf '[]' > "$tmp/data/gone.readonly.json"

cat > "$tmp/bin/docker" <<'STUB'
#!/bin/sh
case "$*" in
  *psql*) [ -z "${STUB_DB_FAIL:-}" ] || exit 1; cat "$STUB_DATA/clients.json" ;;
  *"config credentials"*) ;;
  *" get "*)
    realm=; prev=
    for a in "$@"; do [ "$prev" = -r ] && realm=$a; prev=$a; done
    [ "$realm" != "${STUB_KC_FAIL:-}" ] || exit 1
    case "$*" in
      *"roles/client-readonly/users"*) cat "$STUB_DATA/$realm.readonly.json" ;;
      *" get users "*) cat "$STUB_DATA/$realm.users.json" ;;
    esac ;;
esac
STUB
chmod +x "$tmp/bin/docker"
export STUB_DATA="$tmp/data" PATH="$tmp/bin:$PATH"

fails=0
bad() { echo "FAIL: $*" >&2; sed 's/^/    /' "$tmp/out" >&2; fails=$((fails + 1)); }
run() { "$shell" "$tmp/infra/scripts/client-rollback-check.sh" "$@" > "$tmp/out" 2>&1; }
listed() { # expected lines of accounts
  got=$(grep '^(' "$tmp/out" | awk '{print $1, $2}' | sort)
  want=$(printf '%s\n' "$@" | sort)
  [ "$got" = "$want" ] || bad "listed:
$got
want:
$want"
}

run && bad "accounts to disable, but exit 0"
listed "(a) vendor/unbound" "(b) vendor/bare" "(b) vendor/foreign" \
  "(c) vendor/bound" "(c) vendor/narrowed" "(c) vendor/bare" "(c) vendor/foreign" "(d) gone/goneuser"

run --target-has-client-logins && bad "exit 0 with (a), (b), (d)"
listed "(a) vendor/unbound" "(b) vendor/bare" "(b) vendor/foreign" "(d) gone/goneuser"

printf '[]' > "$tmp/data/vendor.users.json"
printf '[]' > "$tmp/data/gone.users.json"
run || bad "nothing to disable, but exit $?"
grep -q 'no account to disable' "$tmp/out" || bad "does not say there is none"

if run STUB; then bad "unknown argument accepted"; fi
for f in STUB_DB_FAIL=1 STUB_KC_FAIL=ded; do
  if env "$f" "$shell" "$tmp/infra/scripts/client-rollback-check.sh" > "$tmp/out" 2>&1; then bad "$f: exit 0"; fi
  grep -q 'no account to disable' "$tmp/out" && bad "$f: says there is none"
done

[ "$fails" = 0 ] || { echo "test-client-rollback-check: $fails failure(s)"; exit 1; }
echo "test-client-rollback-check: all passed"
