# TAQ-25 enable-rollout rehearsal

Walk the vendor → client → site → guard enable path on a live stack. Confirm each
of the four TAQ-25 invariants that the server already enforces.

Procedure to be executed by the operator on a Docker-capable host (owner's
Macbook). The **Outcome** column is filled during that rehearsal; do NOT claim
rehearsal results in this PR.

Design note (full file path, read before running):
`C:/Users/admin/.orca/bots/architect/memory/garda-multi-client.md` (§3 realm
scheme H(2), §4 access control, §5 migration 017, §6 API surface, §9 open
items).

Scope locked by: D-092, D-094, D-097, D-098, D-104, D-108, D-109. See
[DECISIONS.md](../DECISIONS.md) for each.

## Prerequisites

Set up one Macbook before step 0.

1. Install Docker Desktop (Compose v2.24+), `make`, `openssl`, `jq`, `git`.
2. Clone `garda-secure` and `cd infra/`.
3. Run `make env SERVER_HOST=localhost`.
4. Edit `infra/.env`:
   - Set `COMPOSE_FILE` to include `docker-compose.local.yml` (macOS recipe,
     runbook §1).
   - Set `KEYCLOAK_REALMS=vendor,ded` (vendor plus at least one dedicated
     client realm).
   - Set `VENDOR_REALM=vendor`.
   - Set `PLATFORM_ADMIN_REALMS=vendor`.
   - Set `OFFSITE_BACKUP_REPO` to a local directory.
5. Run `make certs`.
6. Keep `infra/nginx/certs/ca.pem` for every curl call below.

Record the following before step 0, so each later step can refer to them.

| Symbol | Meaning | How to capture |
|---|---|---|
| `$BASE` | `https://localhost` (nginx) | from `PUBLIC_URL` in `infra/.env` |
| `$CA` | `infra/nginx/certs/ca.pem` | made by `make certs` |
| `$VTOKEN` | bearer token of a vendor-realm admin, no `sites` restriction | step 1 |
| `$DTOKEN` | bearer token of an admin in the dedicated realm `ded` | step 1 |
| `$CTOKEN` | bearer token of the `client-readonly` user bound to the new client | step 3 |
| `$CLIENT_ID` | UUID of the new client company | step 1 |
| `$VSITE` | UUID of a site in realm `vendor` with no client yet | prerequisites |
| `$DSITE` | UUID of a site in realm `ded` | prerequisites |
| `$VTABLET` | UUID of a tablet registered in realm `vendor` | step 4 |

Create `$VSITE` and `$DSITE` through the Settings → Sites UI as each realm's
admin after step 0, or with `POST /api/v1/sites` from each admin's token.

Keep a shell variable `H="Authorization: Bearer $VTOKEN"` and repeat per token.

## Steps

### Step 0 — Boot the stack

| # | Action |
|---|---|
| Command | `cd infra && PREFLIGHT_ALLOW_LOCALHOST=1 make up` |
| Expected | `preflight` reports no error. Compose build, start and wait finish without a timeout. `make ps` prints every service `healthy` and `minio-init exited (0)`. `make up` ends on `keycloak-config.sh` and prints no FAIL line. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `sh scripts/keycloak-smoke.sh vendor` |
| Expected | Each check prints `ok:`. The script ends without `FAIL:` and deletes the temporary users it made. |
| Outcome | _to be captured during Macbook rehearsal_ |

Gotcha for the operator: `make preflight` refuses `SERVER_HOST=localhost`
without `PREFLIGHT_ALLOW_LOCALHOST=1`. The flag stays only for the rehearsal.

### Step 1 — Create a client_org

Pick a dedicated realm already in `KEYCLOAK_REALMS` so the client groups its
own realm's sites in one transaction (`AssignRealmSites`, `clients.go:269`).

| # | Action |
|---|---|
| Command | Log in to `$BASE` as a vendor-realm admin without `sites`. Copy the bearer token from the browser devtools Network tab into `$VTOKEN`. |
| Expected | `GET /api/v1/me` returns `realm: "vendor"`, `roles` contains `admin`, `sites_restricted: false`. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" "$BASE/api/v1/clients/preview?home_realm=ded"` |
| Expected | 200 with `{site_count: <N>, client_ids: [...]}`. 409 `client_realm_taken` means the realm already belongs to a client; pick a different unassigned realm. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X POST "$BASE/api/v1/clients" -d '{"name":"Acme PT","home_realm":"ded"}'` |
| Expected | 201 with `{id, name:"Acme PT", home_realm:"ded", active:true, created_at, site_count:<N>}`. Record `id` as `$CLIENT_ID`. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" "$BASE/api/v1/clients"` |
| Expected | Body contains the new client. `site_count` matches the preview from the same step. |
| Outcome | _to be captured during Macbook rehearsal_ |

Gotcha: `POST /clients` refuses `home_realm=vendor` with 400
`client_realm_vendor`. A client that lives in the vendor realm omits
`home_realm` and groups sites only through step 2.

### Step 2 — Assign a vendor-realm site to a client

Pick `$VSITE` as a site in realm `vendor` with no client. Create a second
vendor-realm client (`{"name":"Beta PT"}`, no `home_realm`) first; the owner
will assign `$VSITE` to this one, not to the `ded` client from step 1.

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X POST "$BASE/api/v1/clients" -d '{"name":"Beta PT"}'` then record `$CLIENT_ID` from the response. |
| Expected | 201 with `home_realm: null`. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X PUT "$BASE/api/v1/sites/$VSITE/client" -d "{\"client_org_id\":\"$CLIENT_ID\"}"` |
| Expected | 200 with the site JSON, `client_org_id` equal to `$CLIENT_ID`. `GET /api/v1/sites/$VSITE` returns the same value. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X PUT "$BASE/api/v1/sites/$VSITE/client" -d '{}'` |
| Expected | 400 `client_org_id_required`. Confirms the empty body cannot silently clear the client (`clients.go:104`). |
| Outcome | _to be captured during Macbook rehearsal_ |

Gotcha: `PUT /sites/:id/client` refuses with 409 `client_realm_mismatch` if the
chosen client has `home_realm` and that realm is not the site's. The `ded`
client's sites must stay in realm `ded`.

### Step 3 — Scope filtering end-to-end

Create a `client-readonly` user bound to `$CLIENT_ID` (the Beta PT client in
the vendor realm) and confirm that user sees only its client's sites.

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X POST "$BASE/api/v1/users" -d "{\"username\":\"beta-viewer\",\"roles\":[\"client-readonly\"],\"sites\":[],\"client_org\":\"$CLIENT_ID\",\"send_invite\":false,\"temporary_password\":\"P@ssw0rd-rehearsal\"}"` |
| Expected | 201 with `{user: {username:"beta-viewer", roles:["client-readonly"], client_org:"$CLIENT_ID", sites:[], required_actions:["UPDATE_PASSWORD","CONFIGURE_TOTP"], ...}, temporary_password:"P@ssw0rd-rehearsal"}`. `sites:[]` means every site of the client (stored `by-client`, `clients.go:` design §4 I5). |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | Open an incognito window, log in at `$BASE` as `beta-viewer`. Change the password and configure the TOTP. Copy the bearer token into `$CTOKEN`. |
| Expected | Login finishes; the dashboard loads with only Beta PT's sites in the site picker. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "Authorization: Bearer $CTOKEN" "$BASE/api/v1/me"` |
| Expected | 200 with `realm:"vendor"`, `roles:["client-readonly"]`, `client_org:"$CLIENT_ID"`, `sites_restricted:true`, `sites: [<only sites of Beta PT>]`. No other role is present (vendor roles are stripped, `middleware/auth.go:84`). |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "Authorization: Bearer $CTOKEN" "$BASE/api/v1/sites"` |
| Expected | 200 with only sites whose `client_org_id` equals `$CLIENT_ID`. `$VSITE` is present. No site of the `ded` client or of a vendor site under a different client appears. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "Authorization: Bearer $CTOKEN" "$BASE/api/v1/sites/$DSITE"` |
| Expected | 404 (the design chooses "not found" over 403 to hide cross-tenant existence, `handler.go:360-378`). |
| Outcome | _to be captured during Macbook rehearsal_ |

Gotcha: deactivate the client (`PATCH /clients/$CLIENT_ID/deactivate`) and the
same `GET /sites` returns `[]`; `clientAccess` fails closed on an inactive
client (`scope.go:73-95`). Reactivate before step 4 if deactivation is tried.

### Step 4 — Cross-realm tablet rejection

Register a tablet in realm `vendor`, then try to approve it onto `$DSITE` in
realm `ded`. The server must answer 409 `device_realm_mismatch` (D-104,
`admin.go:462`).

| # | Action |
|---|---|
| Command | Register a tablet through the mobile app pointed at `$BASE` with a `device` account of realm `vendor`. Record its UUID from `GET /api/v1/devices` as `$VTABLET`. |
| Expected | The device appears with `status:"pending"`, `keycloak_realm:"vendor"`, no `site_id`. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X PUT "$BASE/api/v1/devices/$VTABLET" -d "{\"site_id\":\"$DSITE\",\"status\":\"active\"}"` |
| Expected | 409 `{"error":"this tablet belongs to another organisation (realm) than the location","code":"device_realm_mismatch"}`. |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X PUT "$BASE/api/v1/devices/$VTABLET" -d "{\"site_id\":\"$DSITE\",\"status\":\"pending\"}"` |
| Expected | 409 `device_realm_mismatch` (I3 refuses `pending` with another realm's site too, `vendor_staff_test.go:141`). |
| Outcome | _to be captured during Macbook rehearsal_ |

| # | Action |
|---|---|
| Command | `curl -sS --cacert $CA -H "$H" -H 'Content-Type: application/json' -X PUT "$BASE/api/v1/devices/$VTABLET" -d "{\"site_id\":\"$VSITE\",\"status\":\"active\"}"` |
| Expected | 200 with the device JSON, `site_id:"$VSITE"`, `status:"active"` (positive control: the realm match passes, `vendor_staff_test.go:143`). |
| Outcome | _to be captured during Macbook rehearsal_ |

Gotcha: a site-limited vendor admin cannot see other realms' tablets at all;
step 4 needs the same unrestricted `$VTOKEN` as step 2.

## After the rehearsal

1. Fill every Outcome cell with `pass`, `fail` or `skipped` and a short note.
2. Dump the four returned JSON bodies that evidence step 1.3, step 2.2,
   step 3.4 and step 4.2 under `docs/rehearsal-taq-25.evidence/` for the
   record.
3. Run `sh infra/scripts/client-rollback-check.sh` before any image rollback
   that predates migration 017 (runbook §2, planned).
4. Run `cd infra && make down` to leave the host clean.

Record any new gotcha in this doc and open a follow-up PR.
