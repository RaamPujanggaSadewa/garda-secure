#!/bin/sh
# Run before deploying an OLDER version over client logins (TAQ-25, see
# docs/design-taq-25-multi-client.md section 4): list every account that older
# code would show more to than it may see. Disable them first. Changes nothing.
#   sh infra/scripts/client-rollback-check.sh [--target-has-client-logins]
#   (a) vendor-realm client-readonly accounts without `sites`: older code reads
#       that as every site.
#   (b) client accounts whose `sites` are not "by-client" or their own client's.
#   (c) every client account; skipped with --target-has-client-logins, for a
#       target version that already knows `client_org`.
#   (d) every account in the realm of an inactive client.
# Exits 1 when an account is listed or a query fails, 0 when there is none.
# Needs docker compose (keycloak and postgres running) and jq on the host.
set -eu
. "$(dirname -- "$0")/lib.sh"

knows_clients=false
case "$#:${1:-}" in
  0:) ;;
  1:--target-has-client-logins) knows_clients=true ;;
  *) die "usage: client-rollback-check.sh [--target-has-client-logins]" ;;
esac
load_env "$INFRA_DIR/.env"
command -v jq >/dev/null || die "jq is required (apt install jq)"
[ -n "${KEYCLOAK_REALMS:-}" ] || die "KEYCLOAK_REALMS is empty"

CFG=/tmp/kcadm-rollback-check.config
LIMIT=10000
kc() { compose exec -T keycloak /opt/keycloak/bin/kcadm.sh "$@" --config "$CFG"; }

# users REALM PATH — every user of the list, or die: a cut list would hide accounts.
users() {
  _u=$(kc get "$2" -r "$1" -q "max=$LIMIT") || die "cannot list $2 of realm $1"
  _n=$(printf '%s' "$_u" | jq 'length') || die "unexpected answer for $2 of realm $1"
  [ "$_n" -lt "$LIMIT" ] || die "realm $1 has $LIMIT users or more; check it by hand"
  printf '%s' "$_u"
}

clients=$(compose exec -T postgres psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -At -c \
  "SELECT coalesce(json_agg(t), '[]') FROM (
     SELECT c.id, c.home_realm, c.active,
            coalesce(json_agg(s.id) FILTER (WHERE s.id IS NOT NULL), '[]') AS sites
     FROM client_orgs c LEFT JOIN sites s ON s.client_org_id = c.id GROUP BY c.id) t") \
  || die "cannot read the clients from the database"
printf '%s' "$clients" | jq -e 'type == "array"' >/dev/null || die "cannot read the clients from the database"

kc_login "$CFG" || die "cannot log in to Keycloak"
trap 'compose exec -T keycloak rm -f "$CFG" >/dev/null 2>&1 || true' EXIT

found=
for realm in $(printf '%s' "$KEYCLOAK_REALMS" | tr ',' ' '); do
  all=$(users "$realm" users)
  readers=$(users "$realm" roles/client-readonly/users)
  lines=$(printf '%s' "$all" | jq -r --arg realm "$realm" --arg vendor "${VENDOR_REALM:-}" \
    --argjson knows "$knows_clients" --argjson clients "$clients" --argjson readers "$readers" '
    ($readers | map(.id)) as $ro
    | any($clients[]; .home_realm == $realm and (.active | not)) as $inactive
    | .[] | select(.enabled)
    | . as $u
    | (.attributes.client_org // []) as $org
    | (.attributes.sites // []) as $sites
    | (first($clients[] | select(.id == $org[0]) | .sites) // []) as $own
    | [ (select($realm == $vendor and $org == [] and $sites == [] and any($ro[]; . == $u.id))
          | "(a)", "client-readonly in the vendor realm without sites"),
        (select($org != [] and ($sites == [] or ($sites - $own - ["by-client"]) != []))
          | "(b)", "client account with wrong sites"),
        (select($org != [] and ($knows | not))
          | "(c)", "client account"),
        (select($inactive) | "(d)", "realm of an inactive client")
      ] as $why
    | range(0; $why | length; 2)
    | "\($why[.]) \($realm)/\($u.username)  \($why[. + 1])"
  ') || die "cannot check realm $realm"
  [ -z "$lines" ] || found="$found$lines
"
done

[ -n "${VENDOR_REALM:-}" ] || info "VENDOR_REALM is empty: no vendor-realm accounts to check under (a)"
if [ -n "$found" ]; then
  printf '%s' "$found"
  echo "Disable these accounts before deploying the older version."
  exit 1
fi
info "no account to disable"
