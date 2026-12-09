# GARDA — Operations Runbook

For the single operator running the on-premise stack (PRD NFR-01, NFR-07, NFR-09).
The product was renamed from SecurePatrol to GARDA; internal identifiers (Go module,
binary `securepatrol`, Docker network/images, database and MinIO names, Keycloak
realm and client IDs such as `securepatrol-web`, metric prefix `sp_`) still use
`securepatrol` on purpose and are not renamed.
All commands run on the server from `infra/` unless noted. Audit IDs (INF-…, BE-…)
refer to [docs/audit-2026-10.md](audit-2026-10.md).

> `infra/.env` is a Docker Compose env file, **not** a shell script (values contain
> spaces and `<`). Never `source` it; the scripts in `infra/scripts/` read it safely.

## 1. First install

### One command (Ubuntu server)

On a new Ubuntu 24.04 server (x86_64, 4 GB memory minimum and 8 GB recommended,
10 GB free disk minimum and 40 GB recommended), with the DNS record for the server
already pointing at it (or use its IP address):

```bash
REF=<release tag, or full commit id>   # what to install; see below
curl -fsSL "https://raw.githubusercontent.com/mikbalt/garda-secure/$REF/install.sh" \
  | sudo sh -s -- --ref "$REF" --host patrol.example.co.id --offsite /mnt/securepatrol-offsite
```

`REF` pins the script and the source it installs to the same version. Use a release
tag; while there is none, the commit id from
`git ls-remote https://github.com/mikbalt/garda-secure.git init`. Without `--ref`
the installer warns and takes whatever the default branch holds.

[`install.sh`](../install.sh) checks the server and lists every problem before it
changes anything, installs what is missing (git, make, openssl, jq, Docker from
Docker's apt repository), clones the repository to `/opt/securepatrol`, then runs
`make env`, `make certs`, `make preflight` and `make up`, and waits until the app,
the API and Keycloak answer. The images are built on the server, so it needs
internet access (GitHub, Docker Hub, quay.io, gcr.io, the Go and npm registries).
When it finishes it prints what is left to do by hand: save `.env`, trust the CA on
devices, create users, mount the backup disk.

* **Check only:** add `--check`. Nothing is changed.
* **Run again** after a failure or at any time: `sudo sh /opt/securepatrol/install.sh`.
  It keeps `infra/.env`, the certificate, the signer key and all data volumes. If
  the database is running it first dumps to `infra/backups/*-install-rerun/`; these
  sets are never rotated away, so delete old ones by hand.
* **It does not upgrade:** the source tree is never updated (§7). A `--ref` or
  `--repo` that does not match the installed tree stops the run.
* **It refuses** to continue if data volumes exist without their `.env` (restore the
  file, §5; before a clone it may be the only file in the install directory), if
  another stack or project uses the Compose name, if `--host` differs from the
  installed address, if a needed port or the stack's subnet is taken (`--subnet`),
  or with snap Docker. It does not replace an existing Docker and does not touch
  the firewall.
* **Firewall:** open TCP 80, 443 and 9443 to the devices. Ports published by Docker
  bypass `ufw`, so restrict them at the network or cloud firewall.
* **Files belong to root.** Run `make` commands with `sudo` from
  `/opt/securepatrol/infra`.
* CI runs this on `ubuntu-24.04` (`ci-installer.yml`). It does not prove a bare
  cloud image, real DNS, Let's Encrypt (§6), a firewall or NAT, a physical second
  disk or NAS, arm64, or a small server.

### By hand

The same steps one by one, for other Linux distributions or when you want to review
`.env` before the first start.

Requirements: Linux server, Docker 24+ with Compose **v2.24+** (the app overlay uses
`!override`), `make`, `openssl`, `jq`, `git`. A **second disk or NAS share** for the
off-site backup (§5).

```bash
git clone <repo> /opt/securepatrol && cd /opt/securepatrol/infra
make env SERVER_HOST=patrol.example.co.id   # or the server's LAN IP, e.g. 192.168.10.5
#   -> infra/.env with random secrets (chmod 600), incl. SETTINGS_ENCRYPTION_KEY.
#      Review it: SMTP_*, ALERT_*, OFFSITE_BACKUP_REPO, KEYCLOAK_REALMS /
#      WEB_KEYCLOAK_REALMS, PLATFORM_ADMIN_REALMS.
#   Copy the whole file into your password manager (it is also in the off-site backup).
sudo mkdir -p /mnt/securepatrol-offsite      # mount the backup disk/NAS here (fstab)
make certs                                   # private CA + server certificate for SERVER_HOST
make up                                      # preflight, build/start everything, configure Keycloak
make ps                                      # every service "healthy" (minio-init "exited (0)")
```

* **One address:** `SERVER_HOST` (DNS name or IPv4) is the only place the server's
  address is configured. `PUBLIC_URL`, `KEYCLOAK_PUBLIC_URL` (token issuer),
  `MINIO_PUBLIC_ENDPOINT` (photo links), the certificate SAN and the Keycloak redirect
  URIs all derive from it. Changing it later: edit `SERVER_HOST`, `make certs`
  (a new CA if the name changes — devices must trust it again), `make up`.
* **`make preflight`** (run by `make up` and every deploy) refuses to start with
  `change_me` values, secrets shorter than 32 characters or not URL-safe
  (`openssl rand -hex 32`), reused secrets, URLs that do not match `SERVER_HOST`,
  a certificate whose SAN/key/CA does not match, an expired certificate or a
  world-readable `.env`.
* `COMPOSE_FILE` in `.env` lists `docker-compose.yml` (infrastructure),
  `docker-compose.app.yml` (api, worker, web, TLS nginx) and `docker-compose.ops.yml`
  (monitoring, off-site backup), so plain `docker compose …` commands act on the
  whole stack.
* With `VERSION=dev` (default) `make up` builds the api/worker, web and
  backup-offsite images locally; with a release version it only pulls (§7).
* Install the **CA certificate** on every tablet and admin PC (§6) — otherwise the
  browser blocks the login page and photo links (`:9443`).

Local development (no TLS, Keycloak on :8081): `make env SERVER_HOST=localhost`,
set `KEYCLOAK_PUBLIC_URL=http://localhost:8081/auth` and `KEYCLOAK_DEV_REDIRECTS=true`
in `.env`, then `make up-infra` and `make keycloak-config` (allows the Vite dev server
`http://localhost:5173` as redirect URI). Never set `KEYCLOAK_DEV_REDIRECTS` on a server.

The **full** stack on one machine (`make up`) also works with `SERVER_HOST=localhost`, but
`make preflight` refuses that name unless you run `PREFLIGHT_ALLOW_LOCALHOST=1 make up`
(tablets and other PCs cannot reach `localhost`). On macOS Docker Desktop add
`docker-compose.local.yml` to `COMPOSE_FILE` (no `/` bind mount for node-exporter, MinIO S3
on :9002) and point `OFFSITE_BACKUP_REPO` at an existing local directory.

### Database roles (INF-S4)

The Postgres init script creates, on the **first start of an empty volume**:
`securepatrol_app` (`APP_DB_USER`; owns only the app DB; used by api/worker),
`keycloak` (`KC_DB_USER`; owns only the Keycloak DB) and `sp_monitor` (`pg_monitor`,
for the exporter). `POSTGRES_USER` (default `postgres`) is the superuser — admin and
restore only.

* The app role owns the app database and (PostgreSQL 15+) its `public` schema, so the
  API runs all migrations as that role on start: extensions (`pgcrypto`, `uuid-ossp`),
  tables, functions and triggers.
* The `audit_log` append-only trigger (migration 005) rejects UPDATE, DELETE and
  TRUNCATE for **every** role, the app role included (§10).
* The worker dumps the Keycloak database with the `KC_DB_USER` credentials
  (`BACKUP_KEYCLOAK_DATABASE_URL`, set in `docker-compose.app.yml`; §5).

**Owner / runtime split (D-071).** The migrations run as the owner `securepatrol_app`
(`MIGRATION_DATABASE_URL`, API only). api and worker run as `sp_runtime`
(`SP_RUNTIME_DB_PASSWORD`): table DML, no ownership, no DDL, no write to the chain tables
and cannot disable their triggers. `sp_signer` (`SP_SIGNER_DB_PASSWORD`) is the signer's
role (§10 "Signer service"). A volume that has the app role but not these two (created
before TAQ-56): `make db-roles` (creates both from `.env`, applies the grants; idempotent),
**then** deploy. Migration 013 grants to the roles at startup; tables added by later
migrations are granted to `sp_runtime` through default privileges. Restores run as the
superuser; run `make db-roles` after restoring into a fresh volume.

A volume created before this change still has the old single superuser. Migrate it
once: with the **old** `.env`, `make backup-db`; then `docker compose down`, remove the
volume (`docker volume rm infra_pgdata`), switch to the new `.env`, `docker compose up -d
postgres`, and restore both dumps with `scripts/restore-db.sh app …/securepatrol.dump`
and `scripts/restore-db.sh keycloak …/keycloak.dump`; finally `make up`.

## 2. Keycloak: users, roles, MFA

Admin console: `https://<SERVER_HOST>/auth/admin/` (bootstrap user
`KC_BOOTSTRAP_ADMIN_USERNAME`, later your personal admin — see *Master realm
hardening*) — reachable
only from `ADMIN_ALLOW_CIDRS` (default: private LAN ranges + localhost; INF-N2). From
elsewhere use an SSH tunnel: `ssh -L 8081:127.0.0.1:8081 server`, then
`http://localhost:8081/auth/admin/` (the console redirects to the public URL for login;
add your VPN range to `ADMIN_ALLOW_CIDRS` if needed, then `docker compose up -d nginx`).

Each client company is a realm (`securepatrol-client1`, …). Routine user work is
done **in the web app** (*Administration → Users*, *Tablet accounts*; NFR-09, see
"User management from the web" below); the console is only needed for the
operator (`platform-admin`) and exceptional cases. By hand, in each realm:

1. **Users → Add user** for every person; set a temporary password under *Credentials*.
2. **Role mapping → Assign role**: `admin`, `supervisor`, `hr` or `client-readonly`.
3. **Platform admins** (the operator / security-company staff): role `platform-admin`,
   see below.
4. Guards do **not** need Keycloak accounts — they are created in the web app
   (*Guards*) and unlock tablets with a PIN.

Roles only count in tokens of the matching client: web roles (`admin`, `supervisor`,
`hr`, `client-readonly`, `platform-admin`) in tokens of `securepatrol-web`
(`KEYCLOAK_WEB_CLIENT`), the `device` role in tokens of `securepatrol-tablet`
(`KEYCLOAK_TABLET_CLIENT`) — §10.

### The operator: role `platform-admin`

Notification channels (SMTP/WhatsApp credentials), ops alerts and backups are
install-wide, so a client company's `admin` cannot change them. Only users with the
realm role **`platform-admin`** can open *Settings → Channels* and *Settings → Backups*
and manage ops-alert recipients (API: `/settings/*`, `/backups/*`,
`/notifications/ops-rules`).

1. Pick the realm the operator logs in to (ideally a dedicated operator realm
   listed in `KEYCLOAK_REALMS`, otherwise the first client realm).
2. If the realm was imported before this role existed, create it:
   *Realm roles → Create role* → name `platform-admin`, then run
   `make keycloak-config` (adds it to `mfa-required`). Realm files are only imported
   when a realm is created; `infra/keycloak/realms/*.json` and the realm template
   contain the role for new installs.
3. *Users → <operator> → Role mapping → Assign role* → `platform-admin` (plus
   `admin` if the operator also manages that realm's sites). OTP is enforced
   automatically (below).
4. Set `PLATFORM_ADMIN_REALMS=<that realm>` in `.env` so a `platform-admin`
   role created by mistake in a client realm has no effect, then `make up`.
   Empty means "any trusted realm".

Never give `platform-admin` to client staff.

### MFA is enforced (INF-S2, PRD FR-AUTH-02)

`make keycloak-config` makes `admin`, `platform-admin`, `hr`, `supervisor` and
`client-readonly` composites of the role `mfa-required` and binds the browser flow `browser-mfa`
(cookie, or username + password → OTP when the user has `mfa-required`). Such users
must set up an authenticator app at their next login. Lost phone: *Users → user →
Credentials → delete the OTP credential*; the user enrols again at the next login.
`device` accounts are not asked for OTP.

**Client users (`client-readonly`) need OTP too** (TAQ-25). At the first deploy of this
rule **every existing client user, in every realm**, must set up an authenticator app at
their next sign-in: tell them before you deploy. Browsers already signed in keep working
until the session ends (30 minutes idle, 10 hours at most); to force the new rule at once,
end their sessions (*Users → Sign out*, or the Keycloak console).

### Keeping realms in sync — `make keycloak-config`

Realm JSON files are imported **only when the realm does not exist yet**. Everything
that must also reach existing realms is applied by `scripts/keycloak-config.sh`
(idempotent; `make up` and every deploy run it): web-client redirect URIs from
`PUBLIC_URL`, the MFA flow/roles, brute-force protection (client realms + master),
the `sites` user-profile attribute + mapper, the `securepatrol-admin-api` client, and
the **token role scope**: *Full scope allowed* is off on `securepatrol-web`,
`securepatrol-tablet` and `securepatrol-admin-api` (the switch is deprecated since
Keycloak 26.8, which logs a warning for every token of a client that still has it), so
web tokens carry only `admin`, `supervisor`, `hr`, `client-readonly`,
`platform-admin`, tablet tokens only `device` (+ `offline_access`), and the admin
client only its four `realm-management` roles. A realm role the app should see in
tokens must be added to the client's *Client scopes → Dedicated scope → Scope* tab
(the script does it for the roles above once they exist — re-run it after creating
`platform-admin`). The tablet client also keeps the default client scope `basic`
(claim `sub`, required by the API).
Run it by hand after changing `SERVER_HOST`, `KEYCLOAK_DEV_REDIRECTS` or a realm list:
`make keycloak-config` (or `sh scripts/keycloak-config.sh <realm>`). Other realm
changes (token lifetimes, password policy, new realm roles) are made in the console or
with `docker compose exec keycloak /opt/keycloak/bin/kcadm.sh …`.

### User management from the web (F1)

The API manages users through the Keycloak Admin REST API with one confidential
client per realm, **`securepatrol-admin-api`** (`KEYCLOAK_ADMIN_CLIENT_ID`), whose
service account holds only the `realm-management` roles `view-users`,
`query-users`, `manage-users` and `view-realm`. `make keycloak-config` creates or
repairs it in every realm and writes the client secrets to
**`infra/secrets/keycloak-admin-clients`** (`realm=secret` lines; directory 0700,
file 0644 so the API container user can read its bind-mounted copy; never
printed, git-ignored). The API reads it as the compose secret
`/run/secrets/keycloak_admin_clients` (`KEYCLOAK_ADMIN_CLIENT_SECRETS_FILE`; or
`KEYCLOAK_ADMIN_CLIENT_SECRETS=realm=secret,...`) via `KEYCLOAK_INTERNAL_URL`
(`http://keycloak:8080/auth`) and re-reads the file when a realm's secret is
missing or rejected — no restart needed after `make keycloak-config`.
`make preflight` creates the file empty on first use; until it is filled the
user pages answer 503 `kc_unavailable`.

* **Rotate a secret:** console → realm → *Clients → securepatrol-admin-api →
  Credentials → Regenerate*, then `make keycloak-config` (rewrites the file).
* **Backups:** the file is derived from Keycloak (regenerated by
  `make keycloak-config`); it need not be in the config bundle.
* Admins can create people with roles `admin`, `supervisor`, `hr`,
  `client-readonly` (never `device`; `platform-admin` only by a platform admin),
  limit them to sites, reset passwords (temporary password shown once, or an
  e-mail link — needs the realm's SMTP settings under *Realm settings → Email*),
  remove a lost authenticator (*Reset OTP*) and end sessions. Nobody can remove
  their own admin role or disable themselves.
* **Tablet accounts** (*Tablet accounts* page): `device-<name>` users with only
  the `device` role and a random 24-character password shown once — type it on
  the tablet's first login. Their e-mail is `<username>@device.invalid`
  (Keycloak's VERIFY_PROFILE refuses the password grant while a profile is
  incomplete).
  Disable the account *and* revoke the device in *Devices* when a tablet is lost.

### Site scoping (F4, D-035)

A user limited to sites gets the multi-valued user attribute **`sites`** (site
UUIDs), mapped into the access token as claim `sites` by the `securepatrol-web`
mapper *allowed sites*. `make keycloak-config` declares the attribute in the
realm's user profile (admin-only view/edit, so users cannot change it in the
account console) and creates the mapper. Set it from the web user page; empty =
the whole realm. Changes apply at the user's next token refresh (≤ 15 min).

### Master realm hardening

The master realm is the Keycloak super-admin; it is never used by the app.

1. Brute-force protection is switched on by `make keycloak-config`.
2. **Automation client first** (so the script keeps working once the admin has OTP):
   master realm → *Clients → Create* `securepatrol-automation`, *Client authentication*
   ON, *Service accounts* ON, standard flow and direct access OFF → *Service account
   roles → Assign role* `admin` → *Credentials*: copy the secret into `.env`
   (`KEYCLOAK_AUTOMATION_CLIENT_ID=securepatrol-automation`,
   `KEYCLOAK_AUTOMATION_CLIENT_SECRET=…`), run `make keycloak-config` to verify.
3. **Personal admin with OTP:** Keycloak 26 creates the bootstrap user
   (`KC_BOOTSTRAP_ADMIN_USERNAME`) as a *temporary* admin (console banner) and only on
   the very first start. Create a personal admin in the master realm (*Users → Add
   user*, role `admin`, *Required user actions → Configure OTP*), log in with it, scan
   the QR code, keep a second, sealed break-glass admin with OTP, then delete the
   temporary bootstrap admin. Installations upgraded from Keycloak 24 keep their old
   `admin` user (not marked temporary): give it OTP or replace it the same way. The
   `KC_BOOTSTRAP_ADMIN_*` values in `.env` are then no longer valid logins; that is
   fine once the automation client (step 2) is configured.
4. **Lost all admin access:** stop Keycloak and create a new temporary admin with the
   same configuration as the service:
   `docker compose stop keycloak && docker compose run --rm keycloak bootstrap-admin user --username tmp-admin --password:env KC_BOOTSTRAP_ADMIN_PASSWORD --no-prompt && docker compose up -d keycloak`
   (or `bootstrap-admin service --client-id tmp-automation --client-secret:env …`), log
   in, repair, delete it again.

### Adding a client company (new realm)

```bash
cd infra/keycloak && ./new-realm.sh securepatrol-client3 "PT Contoh"
```
The file gets the redirect URI `https://<SERVER_HOST>/*` (JSON-safe, via jq). Add the
realm to `KEYCLOAK_REALMS` and `WEB_KEYCLOAK_REALMS` in `.env`, then `make up`
(Keycloak imports new realm files on start, existing realms are untouched;
`keycloak-config` then sets redirect URIs and enforces MFA).

### Client companies inside one vendor (TAQ-25)

`VENDOR_REALM` in `.env` names the security company's own realm. Empty = off (the
`/clients` API answers `clients_disabled`). To set it: the realm must be in
`KEYCLOAK_REALMS`, `PLATFORM_ADMIN_REALMS` must be exactly that realm (create a
`platform-admin` account there first), then `make preflight && make up`. The API does
not start on either mistake.

**Before setting it on a realm that has client users:** every `client-readonly` user of
the vendor realm without a `sites` attribute sees **nothing** once it is set; users with
site IDs keep exactly those. Bind each one to its client (below), and check that no list
spans two customers.

#### Client users

A client user is a vendor-realm account whose **only** role is `client-readonly`, bound to
one client company by the attribute `client_org`. Until the web screens ship, create and
change them with the API (`POST /users`, `PUT /users/:id`, see `docs/api.md`) as a vendor admin
with access to every site:

* `"client_org": "<client uuid>"` without `sites` = every site of that client, new ones
  included (stored as `by-client`). With `sites` = only those, all of the same client.
* `"client_org": ""` unbinds the account. A vendor-realm `client-readonly` account cannot
  be saved without a client (`client_org_required`); disabling it always works.
* Create these accounts through the API, not in the Keycloak console: the API checks that
  the sites belong to the client.
* Client users do not see employee ID numbers (screens, CSV / Excel exports). The monthly
  recap e-mail and WhatsApp text have none for any site, whoever receives it; staff take
  IDs from the *Reports* export.
* A client company is a third party. Check that giving it guard names, attendance and
  patrol records is lawful under UU PDP (contract, notice to guards) **before** creating
  its first login. This check is the owner's; the software does not make it.

**Vendor staff see every client** (D-104): `admin`, `supervisor` and `hr` of the vendor realm
see the sites, guards, tablets, records, exports and (admins) the audit log of **every**
realm, and get their pushes. This starts as soon as the release with D-104 runs with
`VENDOR_REALM` set, so check who holds those roles there first. To narrow one person, set
their `sites` attribute (*Users* in the web). A tablet is still only assigned to a site of
its own realm, and users and tablet accounts are still managed inside each realm: keep a
vendor `admin` account in every client's own realm (choice A).

**When a vendor staff member leaves or loses a role**, change the account in *Users* in the
web: that also logs them out and updates who gets pushes. A change made only in the Keycloak
console does not reach the API: their browser or phone keeps getting the pushes of **every**
client (SOS and incidents included) until the stored snapshot is 30 days old. After a console
change, delete it:
`docker compose exec postgres psql -U <POSTGRES_USER> -d <POSTGRES_DB> -c "DELETE FROM push_users WHERE keycloak_realm = '<vendor realm>' AND username = '<user>';"`
The API does not ask Keycloak when it sends: an SOS push must not depend on that answer, and
a shorter age limit would silently stop pushes to staff who rarely open the dashboard.

* **New clients live inside the vendor realm** (choice H): create them without `home_realm`.
  Do not add a realm per new client; existing client realms stay as they are.
* `GET /clients/preview?home_realm=<realm>` first, then `POST /clients`: a client with its
  own realm takes **all** of that realm's sites. Do not do this for a realm that holds two
  customers (the preview lists the distinct `client_id` texts).
* A site's client cannot be changed once anything references the site. A **wrong
  assignment on a used site** is corrected by the operator in the database (record why and
  who in your change log; the audit log does not see it):
  `docker compose exec postgres psql -U <POSTGRES_USER> -d <POSTGRES_DB> -c "UPDATE sites SET client_org_id = '<client uuid>' WHERE id = '<site uuid>'"`
* A client created with the **wrong `home_realm`** cannot be edited or deleted through the
  API. The operator removes it in the database and creates it again (record why and who;
  client users bound to the old ID see nothing until rebound):
  `docker compose exec postgres psql -U <POSTGRES_USER> -d <POSTGRES_DB> -c "BEGIN; UPDATE sites SET client_org_id = NULL WHERE client_org_id = '<client uuid>'; DELETE FROM client_orgs WHERE id = '<client uuid>'; COMMIT;"`
* Alert `TenancyDataInconsistent` / API log "client company data is inconsistent":
  `VENDOR_REALM` or `KEYCLOAK_REALMS` was changed after sites were grouped. If
  `VENDOR_REALM` is some client's own realm, client companies are off until it is fixed.
* Never set `VENDOR_REALM` back to empty, or roll images back, without §7 step 0.
* **A client's contract ends:** hand over proof packs and bundles; revoke or move its
  tablets after they have synced and delete future shifts; deactivate its sites, then the
  client (`PATCH /clients/:id/deactivate`). If it has its own realm, also **disable every
  client-held login there** (any role) in Keycloak: an older release knows nothing about
  inactive clients, and this survives a rollback. Disable the whole realm only once vendor
  staff can see its sites from the vendor realm (not yet), after the tablets are revoked.
  If it lives in the vendor realm, **disable its logins there too**: a `client-readonly` user
  limited by site IDs and without `client_org` keeps reading the history of those sites,
  deactivated or not. Delete the `push_users` rows of users disabled in the console.

### Keycloak 26 settings (INF-D8, D-034)

Keycloak (`quay.io/keycloak/keycloak:26.x`, pinned by tag and digest) runs `start`
(production mode) on plain HTTP behind nginx under `/auth`:

| Setting | Value | Why |
|---|---|---|
| `KC_HOSTNAME` | `KEYCLOAK_PUBLIC_URL` (`https://<SERVER_HOST>/auth`) | Hostname v2, full URL. It is the token issuer for **every** request — also for the API's back-channel calls to `http://keycloak:8080/auth` (JWKS, admin client). `KC_HOSTNAME_BACKCHANNEL_DYNAMIC` stays off; the admin console uses the same URL. |
| `KC_HTTP_ENABLED` / `KC_HTTP_RELATIVE_PATH` | `true` / `/auth` | TLS ends at nginx; nginx proxies `/auth/` unchanged. |
| `KC_PROXY_HEADERS` | `xforwarded` | nginx overwrites `X-Forwarded-For/Proto/Host/Port` and drops a client-supplied `X-Forwarded-Prefix`. |
| `KC_PROXY_TRUSTED_ADDRESSES` | `SP_DOCKER_SUBNET`, `127.0.0.1` | Forwarded headers count only from the stack network (nginx). |
| `KC_HEALTH_ENABLED` / `KC_METRICS_ENABLED` | `true` | Served on the **management port 9000**, path `/auth/health/ready`, `/auth/metrics` (the management port inherits `/auth`). Port 9000 is neither published nor proxied; the container healthcheck and Prometheus (`keycloak:9000`) use it. Port 8080 answers 404 for both. |
| `KC_BOOTSTRAP_ADMIN_USERNAME` / `_PASSWORD` | `.env` | Temporary master admin, created only on the very first start (Keycloak 24: `KEYCLOAK_ADMIN*`; preflight rejects the old names). |

Keycloak opens its ports while it is still migrating or importing; only
`/health/ready` says it serves requests (the healthcheck uses it, `start_period` 3 min).
The stock image re-augments itself for the build options (`KC_DB`, health, metrics)
on every start (~30 s); no custom image is built.

Token contract the API, web app and tablets rely on (checked by
`scripts/keycloak-smoke.sh` in CI): access tokens with `typ: Bearer`, `azp` = the
client, `sub` (client scope `basic`), realm roles in the flat claim `roles` (client
mapper *realm roles (flat)*, limited by the client's role scope — §2 above), the web
claim `sites`, issuer `KEYCLOAK_PUBLIC_URL/realms/<realm>`. Tablets use the password
grant with `scope=openid offline_access` (direct access grants only on
`securepatrol-tablet`); Keycloak 26 answers wrong credentials with HTTP 400 (24: 401)
— the tablet app treats both as "bad credentials". Offline refresh tokens now carry an
`exp` (= offline session idle, 30 days).

### Upgrading Keycloak (24 → 26, and every later 26.x release)

Every Keycloak release migrates its database schema **automatically and one way** on
its first start; an older Keycloak cannot open a migrated database. Test on a copy
first (§5 restore drill on a spare machine with a production dump), then:

1. **Announce a short logins freeze** (5–10 min). Tablet offline tokens survive
   (offline sessions live in the database); from 24, web users have to log in again
   (Keycloak 24 kept online sessions in memory — from 26 on they are persisted and
   survive later upgrades). Tablets keep working offline anyway.
2. **Back up:** `make backup-db` (the deploy script does it too: `pre-<version>-…`).
   Note the folder — it holds `keycloak.dump`, the rollback point.
3. **`.env` (24 → 26 only):** rename the bootstrap admin variables —
   `sed -i 's/^KEYCLOAK_ADMIN=/KC_BOOTSTRAP_ADMIN_USERNAME=/; s/^KEYCLOAK_ADMIN_PASSWORD=/KC_BOOTSTRAP_ADMIN_PASSWORD=/' .env`
   (`make preflight` fails until this is done). Nothing else in `.env` changes.
4. **Deploy** the release that contains the new image (`scripts/deploy.sh vX.Y.Z` or
   `make up`). The first start takes longer (schema migration; with very large
   session tables Keycloak may log `CREATE INDEX` statements and create them in the
   background). `docker compose logs -f keycloak` shows the progress; the deploy
   waits until the healthcheck is green and then runs `make keycloak-config`, which
   switches *Full scope allowed* off, adds the role scope mappings and the tablet's
   `basic` scope.
5. **Check:**
   * `sh scripts/keycloak-smoke.sh <realm>` for every realm — discovery issuer, the
     API's admin client, a tablet password grant + offline refresh, a web login with
     PKCE incl. the `sites` and `client_org` claims, and the OTP prompt for staff and
     client users (it creates temporary users and deletes them again);
   * a real web login with OTP, *Administration → Users* lists users, one tablet
     syncs (no re-login needed);
   * Grafana / Prometheus: target `keycloak` up (`keycloak:9000`);
   * `docker compose logs keycloak | grep -i -E 'warn|error'` — no warnings about
     unknown options or *Full scope allowed*.
6. **Rollback** (only if the checks fail and cannot be fixed forward) — the old image
   plus the pre-upgrade dump, never the old image on the migrated database:
   1. `git checkout --detach refs/tags/<previous>` (its compose file has the old image);
      for 24 rename the two `.env` variables back to `KEYCLOAK_ADMIN*`;
   2. `RESTORE_FRESH=1 RESTORE_CONFIRM=keycloak sh scripts/restore-db.sh keycloak backups/<time>-pre-…/keycloak.dump`
      (stops Keycloak, empties the schema so no table of the newer version survives,
      restores in one transaction, starts the old image);
   3. `scripts/deploy.sh <previous>` (or `make up`), then `make keycloak-config`.

   Password changes, OTP enrolments, new users and sessions since the upgrade are lost.

#### Rehearsal on a copy (24 → 26) — done 2026-11-23 (TAQ-11)

Never rehearse on the production stack. Use a scratch copy of `infra/` with its own
Compose project, subnet and no fixed host ports, so it cannot touch the running stack:

```bash
cp -R infra /tmp/kc-rehearsal && cd /tmp/kc-rehearsal && rm -rf .env backups secrets nginx/certs
sh scripts/gen-env.sh kc-rehearsal.test         # fresh secrets: never reuse production's
# .env: COMPOSE_PROJECT_NAME=kcrehearse  SP_DOCKER_SUBNET=172.29.77.0/24
#       COMPOSE_FILE=docker-compose.yml:docker-compose.rehearsal.yml
# docker-compose.rehearsal.yml: postgres/nginx `ports: !override []`, keycloak `127.0.0.1:18081:8080`
docker compose up -d postgres keycloak   # (phase 1: image quay.io/keycloak/keycloak:24.0.5 + the 24 env, see git show 3eef4ac^:infra/docker-compose.yml)
# restore the production keycloak dump into it:  RESTORE_FRESH=1 RESTORE_CONFIRM=keycloak sh scripts/restore-db.sh keycloak <dump>
sh scripts/backup-db.sh pre-kc26                # the rollback point
# switch to the pinned 26 image, `docker compose up -d keycloak`, then `sh scripts/keycloak-config.sh`
docker compose down -v                          # tear down: no scratch container or volume may remain
```

A dump of the real installation is the best input; it only exists as a 24 database
before the upgrade (the production stack was already moved to 26.8, so the rehearsal
used the two realm files in `infra/keycloak/realms` imported into a real Keycloak 24.0.5,
plus users with password and OTP, an offline tablet session; 7 users in 3 realms).
Compare before/after with SQL on `realm`, `user_entity`, `credential`, `offline_user_session`.

Result: the 24.0.5 database booted on 26.8.0 (Compose healthy 17 s after start; tiny database
— expect longer with many sessions); the log shows the model migrations 25.0.0, 26.0.0, 26.1.0 … for all
realms and no errors. Unchanged: 3 realms, 24 clients, users per realm, 9 credentials (the
`password` and `otp` rows are byte-identical: same md5 over id/user/type/secret/credential data),
the offline session; an offline refresh token issued **before** the upgrade still refreshed
on 26.8; an OTP code validated for the migrated TOTP user (and again on 24.0.5 after the
rollback). Changed, as expected: `keycloak_role` 142 → 157 (new built-in roles of 26) and
`migration_model` 24.0.5 → 26.8.0. `scripts/keycloak-config.sh` ran clean on the migrated copy.
**Rollback** (step 6) was exercised: `RESTORE_FRESH=1 … restore-db.sh keycloak
<pre-upgrade dump>` produced a database whose snapshot was identical to the pre-upgrade one and
Keycloak 24.0.5 started on it and accepted the OTP user again. Notes from the run:
`restore-db.sh` restarts Keycloak only if it was running when you started it — after a
rollback always run `scripts/deploy.sh <previous>` / `docker compose up -d keycloak` (step 3).
The OTP check is the weakest part of the rehearsal: the secret was imported through the
admin API, not enrolled in the browser, and my first code computation (secret decoded as
Base32) was accepted by 24.0.5 but not by 26.8, while the raw secret string as HMAC key was
accepted by 26.8 and again by 24.0.5 after the rollback. The stored row did not change, so treat
it as a test-harness effect, but **verify OTP with a real authenticator on production** (the web
login with OTP in step 5) before announcing the upgrade done. **Not covered:** the rehearsal used no
nginx/API (so `keycloak-smoke.sh` was not run — it needs the full stack: run it on the
production host after the real upgrade) and no production-sized session tables.

PostgreSQL majors (16 → 17) likewise need a planned dump/restore migration, and the
API image's `pg_dump` (`postgresql16-client`) must be upgraded with the server.

## 3. Tablets (shared per site — D-001)

1. In the site's realm create a user like `tablet-gudang-a-1`, set a strong password,
   assign realm role **`device`** (nothing else).
2. Install the app (APK from the CI release, signed with the release key; with a
   private CA it must be a build that bundles `securepatrol-ca.crt`, see *Kiosk/MDM*
   below), then log in once with that account; it registers itself and shows
   "waiting for approval". The server address must be `https://`.
3. Web app → *Settings → Devices*: approve the tablet and pick its site.
4. Web app → *Guards*: make sure each guard is assigned to the site and has a PIN.
   The tablet syncs the roster and guards unlock it with their PIN (works offline).
5. Lost/stolen tablet: *Settings → Devices → Revoke* (takes effect immediately), and
   disable the Keycloak user. On its next contact the tablet deletes the guard list
   (PIN hashes), routes and guard tokens; unsent records stay until they are sent or
   discarded. A tablet that has not synced its guard list for **7 days** refuses PIN
   unlocks by itself (SOS still works).

**Verified guards (D-035).** When the tablet is online, unlocking also checks the
PIN on the server (`POST /device/guard-sessions`) and the tablet sends the returned
guard token with every request. Records made without a valid token (offline unlock)
are flagged `guard_unverified`; unverified clock-ins land in the attendance review
queue. Five wrong PINs in a row lock that guard's server PIN check for 15 minutes
(on every tablet); setting a new PIN in *Guards* unlocks immediately. Failed and
locked attempts are in the audit log (`resource_type=device.guard-sessions`).

**Checkpoint QR codes (D-035).** New checkpoints get signed codes
(`SP2:<checkpoint>:<from>:<to>:<signature>`, time-bound, D-072); the server verifies every scan and tablets never
receive the codes, so a code cannot be scanned without the printed sticker. Old
plain codes keep working but their scans are flagged `qr_unsigned`. To switch a
route to signed codes — or after a sticker was copied or lost — use *Regenerate QR
codes* on the route (`POST /patrol/routes/:id/regenerate-qr`) and **reprint the
whole sheet**: every previously printed code of that route is then flagged
`qr_invalid`. Changing `QR_SIGNING_SECRET` (or `SETTINGS_ENCRYPTION_KEY` while it
is unset) invalidates all signed stickers of all routes — regenerate and reprint.
A printed code is also valid for `QR_WINDOW` (default 30 days) from the moment the sheet was
opened for printing; scans outside it, or of an older windowless `SP1` sticker, are accepted but
flagged `qr_stale`: reprint the sheet (printing always issues a fresh window).

**Patrol schedules (D-035).** Give a route schedule windows (e.g. day 08:00–16:00
every 60 min, night 22:00–06:00 every 120 min, grace 15 min). The worker plans the
patrols 48 h ahead; a patrol not started within its grace period raises
`patrol_not_started` (add a notification rule for it) — also when the tablet is
offline, because nobody may be patrolling. A session synced later still counts
(late starts are marked `late_start`). *Reports → Patrol compliance* shows
expected / on time / late / missed per route and day.

**On the tablet (app behaviour an operator should know).**
* *Protected actions:* *Sign out device*, *Change server* and *Remove from outbox*
  need a supervisor PIN (a roster guard with role `supervisor`) or the tablet
  account's password. Sign-out and server change are refused while records are still
  queued — send them first (or have a supervisor remove them one by one).
* *SOS without PIN:* on the lock screen a guard taps their name and holds **SOS**;
  the alert is sent at once (flagged `guard_unverified`).
* *Outbox:* items the server rejects are shown as "need attention" on the home
  screen with the reason; items failing with server errors are parked after 50
  attempts / 3 days so they cannot block the queue; a pending/revoked device pauses
  sending without losing anything.
* *Clock:* event times use the server's clock (offset from every response); the
  home screen warns when the tablet clock is more than 2 minutes off. Times are
  shown in the site's time zone.
* *Local data* (guard list, routes, queued records) is encrypted with a key held in
  the Android Keystore-backed secure storage; the app is excluded from Android
  backups and device transfer, and blocks screenshots/recent-apps previews.
* *Health beacon:* every 15 min the tablet posts app version, queue depth, failed
  items, last sync, clock offset, repeated PIN failures and its last errors to
  `POST /api/v1/device/telemetry` (the endpoint must exist on the server; until then
  the tablet retries every 6 h).
* *Push notifications (optional):* an APK built with the Firebase values
  (`SP_FCM_*` secrets, mobile/README.md) registers its FCM token with the server and
  reacts at once to an SOS from another post, approval/revocation/move and roster
  changes; without them, or while push is unhealthy, it polls as before (SOS every
  15 s, 30 s on the lock screen; with healthy push every 60 s — SOS never depends on
  push alone). Android 13+ asks for the notification permission right after the
  tablet registers — allow it. *About this tablet* shows the push status (Active /
  Not configured / Permission denied / Token not sent yet) with *Ask for permission
  again*; the health beacon reports it as `push`. Server side (Firebase service
  account, sending): see runbook: *Push notifications*.

### Kiosk / MDM setup (dedicated device)

A post tablet should run GARDA and nothing else. Preferred: **Android
Enterprise dedicated device** (a.k.a. COSU) through an EMM — e.g. Google Android
Management API, Microsoft Intune "Android Enterprise dedicated devices", Samsung
Knox Manage, Scalefusion, Hexnode, ManageEngine MDM. Steps:

1. **Factory-reset and enrol** the tablet as *fully managed / dedicated* (QR code
   or `afw#<emm>` at the welcome screen). Do not add a personal Google account.
2. **Install the app** as a private/managed app: upload the release APK
   (`securepatrol-tablet-<version>+<build>.apk` from the CI release, package
   `id.co.securepatrol.tablet`) to the EMM; set it to install automatically and
   **auto-update** (managed Google Play private app, or the EMM's own app
   repository for APK updates). Updates keep the local data as long as the signing
   key stays the same — keep the release keystore safe (CI secrets).
   *Upgrading from the pre-hardening build (package `id.co.securepatrol.securepatrol`):
   it is a different app; let its outbox empty first, then uninstall it.*
3. **Lock-task (kiosk) mode:** single-app kiosk with GARDA as the only
   allowed app (Android Management API: `kioskCustomLauncherEnabled` off,
   `applications[].installType: KIOSK`; Intune: *Single app, full screen*). Allow the
   status bar only for system notifications if your EMM offers it; keep the camera
   and location permissions **granted by policy** (`permissionGrants` /
   *Auto grant*) so no dialog interrupts a guard.
4. **Disable Settings access:** block *Settings*, the notification shade quick
   settings, factory reset from the UI, USB debugging/developer options, installing
   unknown apps, adding users/accounts, and safe-mode boot. Leave Wi-Fi configured
   by policy (or a managed APN for SIM tablets) and screen timeout long.
5. **Managed configuration / pre-set server:** the app does not read EMM managed
   configurations (yet). Build the APK with the installation's defaults instead —
   `flutter build apk --release --dart-define=SP_SERVER=https://patrol.example.co.id
   --dart-define=SP_REALM=securepatrol-client1` (the first-run screen then only
   needs *Continue*). One build per installation is normal anyway because of the CA.
6. **Private CA:** copy `infra/nginx/certs/securepatrol-ca.crt` to
   `mobile/assets/certs/securepatrol-ca.crt` before the build (git-ignored; in CI
   write it from a secret). The app's HTTPS (Dart) ignores CAs installed in Android
   settings, and release builds trust only system CAs at the Android level. Without
   the file only public certificates (e.g. Let's Encrypt) work.
7. **Time:** enable automatic date/time and time zone by policy.

**No EMM (small sites): screen pinning fallback.** *Settings → Security → App
pinning* (or *Pin windows*) → on, "Ask for PIN before unpinning" → on with a device
PIN only the supervisor knows; open GARDA → Overview → app icon → *Pin*.
Also: remove other apps or hide them, disable developer options, set a device PIN
(the app stays usable while pinned), and turn on auto date/time. This prevents
casual use but is weaker than lock-task mode (anyone with the device PIN can unpin).

## 4. Notifications

*Settings → Channels* (`platform-admin` only): SMTP and WhatsApp credentials
(stored encrypted with `SETTINGS_ENCRYPTION_KEY`). Use **Send test** after saving; a
failure shows a short reason (`auth_failed`, `timeout`, `destination_not_allowed`, …)
— the full error is in the API log (`make logs`, message "test notification failed").

Guard rails (protect the stored secrets from being sent elsewhere):
- Changing the SMTP host, port or user, or the WhatsApp API URL or phone
  number ID, requires typing the password/token again.
- SMTP ports: 25, 465, 587 or 2525. A host entered in the UI must resolve to a
  public address; an on-prem relay on a private network must be allow-listed
  with `SMTP_ALLOWED_PRIVATE_NETS=10.0.5.20` (IPs or CIDRs, comma-separated).
  The relay configured in `.env` (`SMTP_HOST`) is always trusted. The check is
  repeated when connecting, so DNS changes cannot bypass it.
- The WhatsApp API URL must start with `https://graph.facebook.com/`; for an
  on-prem gateway set `WHATSAPP_API_URL_ALLOWLIST=https://wa-gw.example.local/`.

WhatsApp Business Cloud API only delivers business-initiated messages through an
**approved template**. Create one in Meta Business Manager with a single body
variable, e.g. `GARDA: {{1}}`, and set its name/language in Settings.

### Live delivery test checklist (TAQ-7)

The code paths are proven by a dry run: `go test ./internal/notification -run DryRun`
(no Docker, no credentials) drives the real e-mail and WhatsApp channels, all
templates in both languages, SMTP/WhatsApp failure answers and the worker's
retry/give-up schedule against an in-process SMTP catcher and a fake WhatsApp
Cloud API. What it cannot prove is that *your* accounts accept the messages.
Before go-live, an operator supplies the following and runs the test once.

**E-mail**
- [ ] SMTP relay host, port (25, 465, 587 or 2525), user and password, and a
      `From` address the relay allows (SPF/DKIM set up for its domain).
- [ ] Set in `.env` (`SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`,
      `SMTP_FROM`) or in *Settings → Channels*. A relay on a private network also
      needs `SMTP_ALLOWED_PRIVATE_NETS`.
- [ ] A real mailbox to receive the test.

**WhatsApp Business Cloud API**
- [ ] Meta Business account with a verified WhatsApp Business number: its
      **phone number ID** and a permanent system-user **access token**.
- [ ] An **approved** message template with exactly one body variable (e.g.
      `GARDA: {{1}}`), its name and language code (`WHATSAPP_TEMPLATE_NAME`,
      `WHATSAPP_TEMPLATE_LANG`). Without a template only free-text messages
      are sent, which Meta delivers only inside a 24 h customer-service window.
- [ ] `WHATSAPP_API_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID` (and `WHATSAPP_API_URL`
      if not `https://graph.facebook.com/v18.0`) in `.env`, or *Settings → Channels*.
      A non-Meta gateway needs `WHATSAPP_API_URL_ALLOWLIST`.
- [ ] A test recipient phone that is allowed to receive (in Meta's sandbox it
      must be on the allowed-recipient list).

**Run**
1. *Settings → Channels → Send test* for e-mail and WhatsApp. Expected: message
   arrives with the GARDA subject and text. A failure shows `reason`
   (`auth_failed`, `rejected`, `destination_not_allowed`, …); details are in the API log.
2. Fire a test SOS from a tablet at a site that has an e-mail **and** a WhatsApp
   rule; both must arrive and the *Notification log* rows must turn `sent`.
3. Break one channel on purpose (wrong password) and confirm the row retries
   (SOS: 10 s, 20 s, 30 s, then every minute) and that an `ops_sos_undelivered`
   alert reaches the ops recipients when it gives up.
4. Check the e-mail renders in the target clients (Indonesian characters in the
   subject) and the WhatsApp text is not truncated.

Never paste real tokens or passwords into tickets, PRs or chat.

*Settings → Notification rules*: per site, which events go to which e-mail/phone.
*Settings → Notification log*: failed deliveries show the error and can be retried
(one more attempt).

How delivery works: every notification is written to `notification_log` in the
same database transaction as the SOS/incident/... that caused it. The worker
claims due rows straight from Postgres (several sender goroutines,
`NOTIFY_WORKERS`, default 4); one sender serves only SOS so an SOS never waits
behind a slow mail server. Redis only wakes the senders up faster — with Redis
down, notifications still go out within ~2 s. Every send has a 30 s timeout.
SOS deliveries retry 10 s, 20 s, 30 s, then every minute for 30 minutes before
they are marked `failed`; other events retry after 30 s, 2, 10 and 30 minutes.

Operator alerts come from two independent paths — configure both before go-live:

* **Ops alerts from the app** (install-wide, not per site, sent through the channels
  above): a `platform-admin` configures recipients via
  `/api/v1/notifications/ops-rules` (web UI to follow) for
  `ops_backup_failed`, `ops_backup_stale` (no successful backup for 26 h),
  `ops_sos_undelivered` (an SOS delivery gave up, or an SOS fired at a site with
  no SOS rule) and `ops_job_failing` (a scheduled job failed 5 times in a row).
  Configure at least one e-mail **and** one WhatsApp recipient for
  `ops_sos_undelivered` and the backup alerts.
* **Alertmanager** (§8) for the platform itself — worker down, SOS unacknowledged,
  notifications failing, backups, disk, certificates — e-mailed via `ALERT_*` in
  `.env`; it also works when the app's own channels are broken.

### Push notifications

GARDA can push alerts to **browsers** of dashboard users (Web Push with VAPID
keys — Chrome, Edge, Firefox, Safari incl. iPhone/iPad when GARDA is added to
the Home Screen) and to the **tablet app** (Firebase Cloud Messaging). Both
are optional and independent; `GET /api/v1/push/config` shows what is on. Push
is best effort and comes **on top of** the e-mail/WhatsApp rules — keep SOS
rules configured (an SOS without them still raises `ops_sos_undelivered`).
Users turn push on per browser and choose events in their profile menu →
*Notifications*; the event list and defaults are in `docs/api.md`
(*Push notifications*).

**Browser push (VAPID).** `make env` (`scripts/gen-env.sh`) generates the key
pair and sets `WEBPUSH_SUBJECT=https://<SERVER_HOST>`. For an existing `.env`:

```bash
docker compose run --rm --no-deps api vapid-keys   # prints both lines
# add them to infra/.env, plus a contact the push services may use:
#   WEBPUSH_SUBJECT=mailto:ops@your-company.co.id   (or https://<SERVER_HOST>)
make preflight && make up                          # api + worker restart
```

`make preflight` checks that the public key belongs to the private key and
that the subject is `mailto:` or `https://`. Keep the pair forever: a new pair
silently ends every browser subscription (users must turn push on again).
Browser endpoints must be on a known push service (FCM, Mozilla, Apple,
Windows); a corporate push proxy can be added with `WEBPUSH_ALLOWED_HOSTS`.
The server needs outbound HTTPS to the push services (`fcm.googleapis.com`,
`*.push.services.mozilla.com`, `*.push.apple.com`, `*.notify.windows.com`,
`android.googleapis.com`); they are public hosts, the SSRF guard only blocks
private addresses. The web app must be served over HTTPS (it is) for browsers
to allow push.

**Tablet push (Firebase).** One-time, by the operator:

1. In the [Firebase console](https://console.firebase.google.com) create a
   project (e.g. `garda-prod`) and add the Android app with the tablet app's
   package name (the mobile team's `google-services.json` comes from here).
2. *Project settings → Service accounts → Generate new private key* — a JSON
   file for an account with the role *Firebase Cloud Messaging API Admin*
   (the default Firebase Admin SDK account works). Make sure the *Firebase
   Cloud Messaging API (V1)* is enabled in Google Cloud.
3. Copy it to the server: `install -m 644 key.json infra/secrets/fcm-service-account.json`
   (the directory is 0700; the container user needs read access). Never commit it.
4. `make preflight && make up` (api + worker read the file at start). The API
   log line `push notifications ... fcm=true` confirms it.

An empty file (created by preflight) means FCM is off; an invalid file is
reported by preflight and logged by the API ("FCM disabled"). To rotate the
key: generate a new one, replace the file, restart, then delete the old key
in Firebase. Tablets register their token themselves (`PUT /device/push-token`)
and lose it when revoked; *Settings → Tablets* shows "Push on" per tablet.

**SOS reminders.** `sos_unacknowledged` fires `SOS_ESCALATE_AFTER` (3 min)
after an SOS that nobody acknowledged, then every `SOS_ESCALATE_EVERY` (5 min),
3 times at most — by push and to any e-mail/WhatsApp rule for that event
(Settings → Notification rules, card "SOS not acknowledged").

**Privacy (UU PDP).** Web push payloads are encrypted end to end (RFC 8291):
the push service (Google, Mozilla, Apple, Microsoft) only sees metadata — the
endpoint, size, time, TTL and urgency, not the text. **FCM messages to tablets
pass Google's servers in readable form** (title/body with guard and site
names); mention Google as a processor in the privacy notice, or keep tablet
push off. Subscriptions store only the endpoint, keys and a device label;
push deliveries are deleted 30 days after they finished. Users who have not
signed in for `PUSH_AUDIENCE_MAX_AGE` (30 days) stop receiving pushes; an
admin disabling a user in *Users* removes their subscriptions at once.

**Troubleshooting.** No browser notification: the user's *Notifications* page
shows the state (blocked by the browser, not supported, iOS needs Home Screen)
and *Send test*; each device shows its last delivery and last error. A push
service answering 404/410 deletes the subscription (the browser unsubscribed
or the user cleared site data) — the user turns it on again. Metrics:
`sp_push_sent_total{kind,event,result}` on the worker (and the API for test
pushes); push failures never trigger the e-mail/WhatsApp alert rules.

## 5. Backups and restore (NFR-07, INF-B1–B6)

**Targets:** RPO **24 h** (at most one day of data lost), RTO **4 h** (service back on
replacement hardware within four hours, given the off-site disk and the secrets).

| Layer | What | Where | Kept | Alert |
|---|---|---|---|---|
| Daily dump (worker, `BACKUP_HOUR` in `BACKUP_TZ`, also *Settings → Backups → Back up now*) | app DB + Keycloak DB (`pg_dump -Fc`) | MinIO bucket `MINIO_BUCKET_BACKUPS` (versioned): `postgres/securepatrol-<UTC time>.dump`, `keycloak/keycloak-<UTC time>.dump` | `BACKUP_RETENTION_DAYS` (35 d), old versions +7 d | `BackupStale` > 26 h; ops alerts `ops_backup_failed`, `ops_backup_stale` |
| Off-site (`backup-offsite`, `OFFSITE_SCHEDULE`, default 03:30) | backups bucket, **photos** bucket, config bundle (`.env`, `nginx/certs` incl. CA key, realm files) | restic repo on `OFFSITE_BACKUP_REPO` (encrypted with `OFFSITE_RESTIC_PASSWORD`) | 30 daily + 12 monthly; `restic check` monthly | `OffsiteBackupStale`, `OffsiteBackupFailed`, `OffsiteCheckFailed` |
| Pre-deploy (`scripts/deploy.sh`, `make backup-db`) | app DB + Keycloak DB | `infra/backups/<time>-<label>/` | newest 10 | — |

Daily dump details:
* `BACKUP_TZ` (default `Asia/Jakarta`) is independent of the container `TZ`.
* The Keycloak database is included because `docker-compose.app.yml` sets
  `BACKUP_KEYCLOAK_DATABASE_URL` for the worker (`KC_DB_USER`, the Keycloak DB owner).
  The dump is listed as `keycloak_object_key` in *Settings → Backups*. Outside this
  Compose stack, set it yourself (`postgres://<user>:<password>@postgres:5432/keycloak?sslmode=disable`)
  or run `make backup-db` after user changes.
* Each dump is limited by `BACKUP_TIMEOUT` (default `1h`). The database password is
  passed to `pg_dump` via `PGPASSWORD`, never on the command line. The image's
  `pg_dump` matches the PostgreSQL 16 server.
* A failed backup raises the ops alert `ops_backup_failed`; no successful backup for
  26 h raises `ops_backup_stale` (once a day) and the `BackupStale` alert. Backups left
  "running" by a crashed worker are marked failed automatically when the worker
  restarts.
* *Back up now* and the backup list need role `platform-admin`.

Off-site and secrets:
* `OFFSITE_BACKUP_REPO` must be a different physical disk or a NAS (preflight warns if
  it is on the Docker data disk). For a copy outside the building, rotate two USB disks
  weekly (each its own restic repo) or sync the repo to a second site.
* Without `OFFSITE_RESTIC_PASSWORD` the off-site copy is unreadable, and without
  `SETTINGS_ENCRYPTION_KEY` saved SMTP/WhatsApp secrets are — keep `.env` in the
  password manager.
* Manual runs: `make offsite-backup`, `make offsite-check`, `make offsite-snapshots`.
* The job copies the buckets with `rclone sync` (D-107). If a bucket or the config bundle cannot be
  copied, the run still snapshots the rest, reports failure and prunes nothing; for a failed bucket,
  staging keeps what it had. Read `docker compose logs backup-offsite` and fix the cause. Licences and the source notice of what the
  image contains: `docker compose exec backup-offsite cat /usr/share/licenses/NOTICE`.
* A disk or share mounted on that path while the stack runs (or late at boot) is
  seen by the job without a restart. It then starts a new repository there; copies
  taken before are still under the mount point on the system disk.

**Encryption at rest (INF-B6):** put `/var/lib/docker` (database, photos, dumps) and
the backup disk on LUKS-encrypted volumes (`cryptsetup luksFormat`, unlock at boot
with a key file on the root disk or a passphrase via console/Clevis-Tang). restic
encrypts its repository itself; `.env` and `nginx/certs/*-key.pem` are mode 600.

### Status in the web app (*Settings → System status*)

For the operator (`platform-admin`, limited by `PLATFORM_ADMIN_REALMS`); a client
company's `admin` cannot open it. It only reads, it starts nothing. Set
`PLATFORM_ADMIN_REALMS` to the operator's realm (§2): while it is empty, a
`platform-admin` role granted in any realm opens it.

| Item | Comes from | "Unknown" or "none" means |
|---|---|---|
| Running version | `VERSION`, the image tag Compose runs (`deploy.sh` sets it) | `dev`: the images were built on this server (installer, `make up`), so there is no release number. `git -C /opt/securepatrol log -1` shows the source |
| Newest release | the highest `vX.Y.Z` tag of the repository, asked from `api.github.com` when the page is opened (cached 6 h) | no tag yet, no way out to the internet, or `UPDATE_CHECK_URL=off`. A tag is not proof that its release build passed: check the *CD* run before deploying (§7) |
| Database backup | the `backups` table (daily dump and *Back up now*; not the pre-deploy dumps) | no run has succeeded yet |
| Off-site copy | the result file of `backup-offsite` | no run recorded (job not started, or the stack runs without `docker-compose.ops.yml`). "Up to date" means restic wrote to `OFFSITE_BACKUP_REPO`, not that this path is a separate disk |
| Off-site integrity check | the monthly `restic check` | not run yet, or no check has ever succeeded. "Overdue": the last pass is more than 35 days old |

For the two backups "overdue" is more than 26 h without a success, as in the alerts. None of this
shows that a backup can be restored: that is what the drills below are for.

### Monthly restore drill (nothing live is touched)

```bash
cd /opt/securepatrol/infra && make restore-drill
```
[`scripts/restore-drill.sh`](../infra/scripts/restore-drill.sh) reads the newest
off-site snapshot, restores its newest application and Keycloak dumps into a
throwaway PostgreSQL container (no network, removed afterwards) and prints row
counts next to the live ones. It needs the running stack and, on the Docker disk,
free space of twice the size of both databases plus 1 GiB (it stops before restoring
otherwise: the live database is on the same disk). Do not run it around the off-site
job (`OFFSITE_SCHEDULE`, 03:30): its lock on the repository can make the prune fail.

* **Pass:** exit status 0 and `restore drill passed`: both dumps are at most 36 h
  old, they restore, and the login database has users. Also look at the counts:
  restored ones are at or a little below the live ones (the difference is what
  arrived since the dump). A large gap is a failure even though the script passed.
* **Fail:** treat it like a failed backup. `docker compose logs backup-offsite
  notification-worker`, `make offsite-check`, then `make offsite-backup` and repeat.
* Record the date, the printed dump names and the result in the operations log.

It does not restore photos, `.env`, certificates or the signer key, and it does not
start the app on the restored data. The full drill does.

### Restore one database (e.g. bad data, failed migration)

```bash
cd infra
# newest dump from the backups bucket (or infra/backups/<time>-pre-…/):
docker compose run --rm --no-deps --entrypoint sh minio-init \
  -c 'mc ls sp/$MINIO_BUCKET_BACKUPS/postgres/ | tail -3'      # Keycloak: …/keycloak/
docker compose run --rm --no-deps --entrypoint sh -v "$PWD/backups:/out" minio-init \
  -c 'mc cp sp/$MINIO_BUCKET_BACKUPS/postgres/<file>.dump /out/restore.dump'
sh scripts/restore-db.sh app backups/restore.dump        # asks for confirmation
# Keycloak: sh scripts/restore-db.sh keycloak <keycloak dump>
```
`restore-db.sh` stops the services using that database (api + worker, or Keycloak),
restores it as the owning role (`--clean --single-transaction`) and starts them again.
A dump taken **before an upgrade** (Keycloak 26 → 24, or an app version with newer
migrations) goes back with `RESTORE_FRESH=1`: the schema is emptied in the same
transaction, so no table of the newer version survives — and start the matching older
image (§2 *Upgrading Keycloak*, §7). A Keycloak dump is always opened by the same or a
newer Keycloak (newer ones migrate it again on start), never by an older one.
Practise the restore on a spare machine at least once before go-live (drill below).

### Full restore drill (disaster recovery, ≤ 4 h)

Practise this on a spare machine before go-live and then **every quarter** (record the
date, duration and problems in the operations log). You need, from outside the server:
the off-site disk, `OFFSITE_RESTIC_PASSWORD`, and the offline copy of the **signer
key** and `signed-heads.jsonl` (§10 *Signer service*; they are not in the off-site
copy on purpose).

1. **Server:** install Docker, `make`, `jq`, `openssl`, `git`; clone the repo and check
   out the deployed tag (`git checkout --detach refs/tags/vX.Y.Z`).
2. **Off-site disk:** mount it, e.g. at `/mnt/securepatrol-offsite`.
3. **Config bundle** (needs `OFFSITE_RESTIC_PASSWORD` from the password manager):
   ```bash
   export RESTIC_PASSWORD='…'   # typed, not saved in history: use `read -rs RESTIC_PASSWORD`
   docker run --rm -e RESTIC_PASSWORD -v /mnt/securepatrol-offsite:/repo:ro -v /tmp/sp-restore:/restore \
     restic/restic:0.19.1 -r /repo --no-lock restore latest --target /restore
   cd /opt/securepatrol/infra
   install -m 600 /tmp/sp-restore/cache/staging/config/infra.env .env
   mkdir -p nginx/certs && cp -a /tmp/sp-restore/cache/staging/config/certs/. nginx/certs/
   ```
   If the server gets a new address, change `SERVER_HOST` and run `make certs`
   (devices must then trust the new CA).
4. **Databases:** `docker compose up -d postgres`, wait until healthy, then
   ```bash
   B=/tmp/sp-restore/cache/staging/$(grep ^MINIO_BUCKET_BACKUPS= .env | cut -d= -f2)
   ls -t $B/postgres/ | head -3            # newest app dump
   ls -t $B/keycloak/ | head -3            # newest Keycloak dump (same run)
   RESTORE_CONFIRM=securepatrol sh scripts/restore-db.sh app $B/postgres/<newest>.dump
   RESTORE_CONFIRM=keycloak sh scripts/restore-db.sh keycloak $B/keycloak/<newest>.dump
   ```
   (If no Keycloak dump exists, use the newest pre-deploy dump or re-create users from
   the realm files.)
5. **Photos and dump history:**
   ```bash
   docker compose up -d minio minio-init
   P=$(grep ^MINIO_BUCKET_PHOTOS= .env | cut -d= -f2)
   docker compose run --rm --no-deps --entrypoint sh -v /tmp/sp-restore/cache/staging:/restore:ro \
     minio-init -c 'mc mirror --overwrite /restore/$MINIO_BUCKET_PHOTOS sp/$MINIO_BUCKET_PHOTOS && mc mirror --overwrite /restore/$MINIO_BUCKET_BACKUPS sp/$MINIO_BUCKET_BACKUPS'
   ```
6. **Signer key**, before anything starts the signer: it only runs with the key the
   restored database knows, and `make up` would create a new one if the volume is empty.
   Put the offline copy on its volume (`VERSION=dev`: `docker compose build api` first):
   ```bash
   docker compose run --rm --no-deps -T --entrypoint sh signer \
     -c 'umask 277 && cat > /keys/signer.key' < /path/to/signer.key
   docker compose run --rm --no-deps -T signer pubkey      # must be the recorded fingerprint
   # signed-heads.jsonl, if you have a copy:
   docker compose run --rm --no-deps -T --entrypoint sh signer \
     -c 'umask 077 && cat > /keys/signed-heads.jsonl' < /path/to/signed-heads.jsonl
   ```
   If the key is lost, start the stack and follow *Loss or compromise* in §10 (new
   epoch; every client must pin the new fingerprint).
7. **Start.**
   * **Real disaster:** `make up` (or `infra/scripts/deploy.sh vX.Y.Z` for registry images).
   * **Rehearsal:** never `make up`. The restored copy has the real recipients and
     secrets: the worker would send queued alerts and reports to real people, and
     `backup-offsite` would write to the real repository. Leave both out
     (`VERSION=dev`: `docker compose build api web` first). `make preflight` creates the
     files in `infra/secrets/`, which the off-site copy does not hold and the API needs:
     ```bash
     make preflight
     docker compose up -d --wait postgres redis minio keycloak api web nginx signer
     sh scripts/keycloak-config.sh
     ```
8. **Check:** web login with OTP, photos of last week open, *Settings → Backups* shows
   history, `docker compose ps signer` is healthy. After a real disaster also: a tablet
   syncs, *Settings → System status* turns green after the next backup and off-site run,
   Grafana shows all targets up.
9. `shred -u` / `rm -rf /tmp/sp-restore` when done — it contains secrets. After a
   rehearsal also `docker compose down -v` on the spare machine.

**Comparing a rehearsal with production:** count rows of a few tables
(`docker compose exec postgres psql -U postgres -d securepatrol -c 'select count(*) from incidents'`).
`make offsite-check` on the production server verifies 10 % of the stored data.

## 6. Certificates (INF-D3, INF-N5)

`make certs` creates a **private CA** (`nginx/certs/ca.pem`, 10 years, name-constrained
to `SERVER_HOST` + localhost, so it cannot be used to impersonate other websites) and a
server certificate (`cert.pem`/`key.pem`, 825 days, SAN = `SERVER_HOST` + localhost).

Install the CA once per device (file `nginx/certs/securepatrol-ca.crt`):
* **Android tablets:** the GARDA app does **not** trust user-installed CAs
  (Dart's TLS ignores the Android store, and user CAs would allow interception). Bundle
  the CA into the APK instead: GitHub secret `SECUREPATROL_CA_PEM` = contents of
  `securepatrol-ca.crt` (the release job writes it to `mobile/assets/certs/`), or copy it
  there before a local build — see §3. Installing it in Android settings is only needed
  for the tablet's browser.
* **Windows:** double-click → *Install certificate → Local machine → Trusted Root
  Certification Authorities*.
* **macOS:** Keychain Access → System → import → *Always trust*.
* Firefox uses its own store: *Settings → Certificates → Import*.

**Renewal:** the `CertificateExpiresSoon` alert fires 21 days before expiry. Run
`make certs-renew` (new server certificate from the same CA — devices need no change);
it reloads nginx. The CA itself lasts 10 years.

### Public certificate (Let's Encrypt) — production TLS

Use this instead of the private CA when the server has a **public DNS name** (e.g.
`patrol.example.co.id`, `SERVER_HOST` in `.env`) and port 80 is reachable from the
internet. Browsers then need no CA installation and tablets need no bundled CA. nginx
serves the same `nginx/certs/cert.pem` + `key.pem` on 443 and 9443 (photo links), so one
certificate covers both. Let's Encrypt does not issue for IP addresses or `localhost`.

**First issue** (the stack is running; nginx answers `/.well-known/acme-challenge/` from
`infra/acme/webroot` on port 80 — `docker-compose.app.yml` mounts it):

```bash
cd /opt/securepatrol/infra
# 1. Dry run against Let's Encrypt staging (untrusted test CA; no rate limits to worry about):
ACME_EMAIL=ops@example.co.id ACME_SERVER=https://acme-staging-v02.api.letsencrypt.org/directory \
  sh scripts/acme.sh issue    # the staging root is not trusted: it stops at "chain does not verify" - expected
# 2. Real certificate. Download the issuing root once (https://letsencrypt.org/certificates/,
#    "ISRG Root X1", PEM) and pass it: it becomes nginx/certs/ca.pem for the probes.
rm -rf acme/config           # forget the staging account/cert
ACME_EMAIL=ops@example.co.id ACME_ROOT_PEM=/path/to/isrgrootx1.pem make acme-issue
make preflight               # SAN, key match, chain against ca.pem, expiry
```

`scripts/acme.sh` runs certbot in a container, checks the result with the same rules
as `make preflight` (name, key, chain, ≥ 7 days left) **before** it replaces anything,
installs `cert.pem`/`key.pem` (key stays `0600`) and does `nginx -t && nginx -s reload`
(no downtime). If any check fails the previous certificate stays in place. Skip step 1 if
you are confident; staging only proves DNS, port 80 and the webroot.

Prerequisites that cannot be scripted: the DNS `A`/`AAAA` record points at the server;
port 80 (and 443/9443) are open in the firewall/NAT from the internet; `ADMIN_ALLOW_CIDRS`
does not matter for the challenge path. If port 80 cannot be opened, use a DNS-01
certbot plugin instead (not covered here).

**Renewal.** Let's Encrypt certificates last 90 days; certbot renews from 30 days
before expiry. Add a cron job on the host (twice a day is the Let's Encrypt
recommendation; `renew` does nothing while the certificate is not due):

```cron
17 3,15 * * *  cd /opt/securepatrol/infra && make acme-renew >> /var/log/garda-acme.log 2>&1
```

The `CertificateExpiresSoon` alert (21 days before expiry, blackbox probe of 443 and
9443) is the safety net when cron or the challenge silently fails. Test the renewal
path any time without waiting for the deadline: `sh scripts/acme.sh renew -f` forces a
new certificate now (Let's Encrypt allows 5 duplicate certificates per week — do not
loop it) and prints the new expiry; check with
`echo | openssl s_client -connect $SERVER_HOST:443 -servername $SERVER_HOST 2>/dev/null | openssl x509 -noout -serial -enddate`.

**Backup:** `infra/acme/config` holds the ACME account key and renewal config; it is
git-ignored. Copy it with the rest of `infra/` (the certificate itself can always be
re-issued). Rotating to a different `SERVER_HOST` means a new `.env`, a new realm
redirect set (`make keycloak-config`) and a new `acme.sh issue`.

**Tablets.** The APK embeds a CA (`SECUREPATROL_CA_PEM`, §3). With a Let's Encrypt
certificate leave that secret empty so the app trusts the system store, or put ISRG Root X1
in it. Switching an installed fleet from the private CA to Let's Encrypt: ship an APK that
trusts both first, then switch the server certificate.

**Verified how (2026-11-23, TAQ-10).** `scripts/acme.sh` was run against a local
[Pebble](https://github.com/letsencrypt/pebble) ACME test server on a scratch Docker network with
the real nginx TLS snippet and the same webroot mount: issue (HTTP-01 through nginx on port 80), chain verified
against the root, nginx reloaded, forced renewal replaced the served certificate (serial changed,
no downtime), `renew` without `-f` left a not-yet-due certificate alone, a certificate with < 7
days left was refused. **Not done here (needs a real public hostname and port 80 from the
internet):** one issue against Let's Encrypt itself (staging, then production). Do that
on the production server after DNS is in place and record the date here.

## 7. Releases, deploys and rollback (INF-C1/C2/C5, INF-M4)

Flow: merge to `init` → CI green (backend, web, infra, **e2e stack**) → tag
`vX.Y.Z` → workflow *CD — Release & Deploy* verifies the tag is on `init` and that all
required CI runs succeeded for that commit → builds and pushes
`ghcr.io/<owner>/securepatrol/{api,web,backup-offsite}:vX.Y.Z` (SBOM + provenance,
Trivy) → waits for approval in the **production** environment → SSH to the server →
`infra/scripts/deploy.sh vX.Y.Z`.

`deploy.sh` refuses a dirty work tree, preflights, pulls the images by tag and checks
their digests, **dumps both databases** (`infra/backups/<time>-pre-vX.Y.Z-from-vA.B.C/`),
runs `docker compose up -d --wait`, `keycloak-config`, writes `VERSION`/`IMAGE_REPO`
into `.env`, and keeps the images of the 3 newest versions (never the previous one).
Images are never built on the server. The API applies pending DB migrations on start
(as `APP_DB_USER`, §1); the worker starts only once the API is healthy.

Without the registry (`VERSION=dev`, e.g. a test server): `git pull && make up`
rebuilds the images locally — take `make backup-db` first.

### One-time GitHub setup

* **Settings → Environments → production:** *Required reviewers* = you (or a second
  person); *Deployment branches and tags* → *Selected* → tag rule `v*`.
* **Settings → Rules → Rulesets:** a tag ruleset for `v*` (restrict creation/update/
  deletion to maintainers, block force-push) and a branch ruleset for `init` (PR + CI
  checks required, code-owner review, no force-push).
* **Environment secrets (production):**

| Secret | Required | Meaning |
|---|---|---|
| `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_KEY` | yes | SSH target and private key (deploy user in the `docker` group) |
| `DEPLOY_HOST_FINGERPRINT` | yes | SSH host key fingerprint: `ssh-keyscan -t ed25519 <host> \| ssh-keygen -lf - \| awk '{print $2}'` (`SHA256:…`) |
| `DEPLOY_PORT` | no | SSH port (default 22) |
| `DEPLOY_PATH` | no | repo path on the server (default `/opt/securepatrol`) |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`, `DEPLOY_NOTIFY_EMAIL` | no | deploy result e-mail; skipped when unset |

Registry access needs nothing extra: the job passes its short-lived `GITHUB_TOKEN`
(`packages: read`) to the server for the pull and logs out afterwards.

* **Repository secrets for the Android release** (ci-mobile, optional):
  `ANDROID_KEYSTORE_BASE64` (`base64 -w0 upload-keystore.jks`), `ANDROID_KEYSTORE_PASSWORD`,
  `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`. Without them the release job is skipped
  with a notice; a debug-signed APK is never published.

### Server preparation

Clone to `/opt/securepatrol` with a read-only deploy key (the deploy user must be able
to run `docker` and `git fetch`), create `infra/.env` (`make env`), set
`IMAGE_REPO=ghcr.io/<owner>/securepatrol` in it, `make certs`, mount the off-site disk.
Do not edit tracked files on the server — the deploy refuses a dirty work tree;
machine-specific settings belong in `.env`.

### Release / rollback

* Release: `git tag v1.2.3 && git push origin v1.2.3` (or *Run workflow* with an
  existing tag).
* **Before every image rollback, and before emptying `VENDOR_REALM`:** step 0 below, while
  the new code still runs.
* **Rollback without schema change** (both releases have the same migrations): step 0, then
  run the workflow with the previous tag (`cat infra/.deploy/previous` on the server) — its
  images are still on the server.
* **Turning off only `VENDOR_REALM`:** step 0, empty it in `.env`, `docker compose up -d`.
* **Rollback across a migration: do not restore the pre-deploy dump.** It drops every record
  written since the deploy, and the signer then refuses to sign (`SIGNED HEADS LOST FROM THE
  DATABASE`, D-071). Undo the schema instead:
  1. Step 0.
  2. `docker compose stop api notification-worker`
  3. **Before** checking out the old tag (it does not contain them), copy the newer releases'
     down scripts out: `cp ../backend/migrations/01[789]_*.down.sql ../backend/migrations/02[01]_*.down.sql /tmp/` (those the old release lacks). Read each one first:
     if it drops records you must keep (not just structure), do not run it — fix forward
     with a new release instead.
  4. Run them as the owner role, newest first, and set the version to the last migration the
     old release has (golang-migrate otherwise stops the old image with `no migration found
     for version 17`). 018 only drops the scorecard targets (to undo just 018, run its down
     script and set version 17). For 018 and 017, `<APP_DB_USER>` and `<POSTGRES_DB>` from `.env`:
     ```bash
     { cat /tmp/018_*.down.sql /tmp/017_*.down.sql; echo 'UPDATE schema_migrations SET version = 16, dirty = false;'; } |
       docker compose exec -T postgres psql -U <APP_DB_USER> -d <POSTGRES_DB> -v ON_ERROR_STOP=1 --single-transaction
     ```
     Only the grouping of sites under client companies and the scorecard targets are lost.
  5. Deploy the old tag.

  The dump restore (§5) stays what it is for: lost or damaged data, with the loss accepted.

**Upgrading to migration 019 (shifts never overlap).** Take a backup first (`deploy.sh` does;
`make up` does not).

* It removes the future shifts without attendance, and switches off the templates, that guards moved
  earlier still had at their old location. Each is kept in `roster_cleanup`:
  ```sql
  SELECT id, kind, data->>'guard_id' AS guard, data->>'site_id' AS site, data->>'start_time' AS start FROM roster_cleanup;
  ```
  Moved by mistake, or about to move back? Move the guard back first, then put them back
  (add `AND data->>'guard_id' = '<guard>'`):
  ```sql
  INSERT INTO shifts SELECT (jsonb_populate_record(NULL::shifts, data)).* FROM roster_cleanup WHERE kind = 'shift';
  UPDATE shift_templates SET active = true WHERE id IN (SELECT (data->>'id')::uuid FROM roster_cleanup WHERE kind = 'template');
  ```
* **Overlapping shifts** that already exist stay until someone edits them:
  ```sql
  SELECT a.guard_id, a.id, a.site_id, a.start_time, b.id AS other, b.site_id AS other_site, b.start_time AS other_start
  FROM shifts a JOIN shifts b ON b.guard_id = a.guard_id AND b.id > a.id
    AND b.start_time < a.end_time AND a.start_time < b.end_time
  WHERE a.end_time > now();
  ```
* **Overlapping templates** (also two at one location, such as a handover hour or a double entry)
  stop getting shifts on the days they collide: the template created first wins. Check every guard
  with more than one, then look at *Schedules > patterns* (a warning lists the skipped days) or at
  `template days without a shift` in the API worker log:
  ```sql
  SELECT t.guard_id, t.site_id, t.id, t.start_time, t.end_time, t.weekdays, t.valid_from, t.valid_until
  FROM shift_templates t WHERE t.active AND t.guard_id IN
    (SELECT guard_id FROM shift_templates WHERE active GROUP BY guard_id HAVING count(*) > 1)
  ORDER BY t.guard_id, t.created_at;
  ```
* Rolling back: with 020 applied, run **020 down first**, then 019 (newest first, as above); never
  set version 18 while `guard_sites` exists. Down script 019 drops only the rule; `roster_cleanup`
  stays.

**Rolling back across 020 (guards on several sites).** Older releases refuse a placed guard at the
extra site's tablet and then flag their shifts there absent. Before the rollback, remove the
placements in the web (that also removes those future shifts). Down script 020 drops only the
placements; note them first if you will roll forward again: `SELECT * FROM guard_sites WHERE ended_at IS NULL;`

**Rolling back across 021 (deactivation times).** Older releases refuse every SOS of a deactivated
guard. Down script 021 drops only the deactivation times; run it before 020 down.

**Deactivating a guard who is on shift.** One status covers all locations, so check the schedule of
the other locations too, if you can see them.

* SOS still goes out for shifts that start no later than **24 hours after the deactivation**
  (running, back-to-back, split, later the same day at any location), and while the guard is clocked
  in (24 hours at most after the clock-in). During such a shift their name stays on that tablet's
  lock screen without a PIN, so anyone at the tablet can raise an SOS in their name; it is flagged
  unverified. For a guard who must not return, also delete those shifts.
* **Once the guard has left the post, an admin of that location must close the open attendance**
  (web, *Correct attendance*, with the clock-out time). Never before: closing it can take away the
  SOS of someone still there. An online tablet signs the guard out within about a minute and gives
  no way back in; only a clock-out made before that, or while offline, still arrives.
* Not covered:
  * Shifts starting more than 24 hours after the deactivation: no name on the lock screen, SOS
    refused. Reactivate the guard if they will still work them.
  * A tablet offline since before a shift's clock window opened (and synced after the deactivation)
    has no name to press. A tablet offline since before the deactivation still lets the guard sign
    in, but its SOS is accepted only under the rules above when it arrives.
  * A clock-in still waiting on the tablet at the deactivation is refused. SOS then works only until
    the shift's end plus the clock window; an overstay is not covered.
  * Removing the guard from a location, or moving or deleting a shift, removes what it covered.
* Templates generate no shifts while the guard is inactive (they resume within an hour of
  reactivation). Editing or deleting their template keeps the shifts inside the 24 hours as one-off
  shifts and removes the later ones. Give the post to someone else.

**Step 0 — who would see more on older code.** Older releases ignore `client_org`, and a
user without a `sites` attribute sees the whole realm. From `infra/`, with the new code
still running (needs jq on the host):

```bash
sh scripts/client-rollback-check.sh                              # target predates client logins
sh scripts/client-rollback-check.sh --target-has-client-logins   # target already has them
```

It changes nothing and exits 1 while there is an account to disable:

* (a) `client-readonly` users of the vendor realm **without** `sites`;
* (b) users with `client_org` whose `sites` is missing, or holds a site ID that is not that
  client's (`by-client` is safe: old code reads it as "no site");
* (c) every user with `client_org`, because a release before client logins does not limit
  what they see (left out with `--target-has-client-logins`);
* (d) every enabled account in the realm of an inactive client. Disable the ones the client
  holds; keep your own vendor admin and the revoked-tablet accounts as they are.

Disable them in the web *Users* page (it also logs them out and removes their push
subscriptions). A vendor admin reaches only the vendor realm there; for a dedicated realm
use that realm's admin or the Keycloak console. If you disable in the console, also remove
their push snapshot, or pushes go on until it ages out (30 days):
`DELETE FROM push_users WHERE keycloak_realm = '<realm>' AND username = '<user>';`
Run it again until it says `no account to disable`.

* Never run `docker image prune -a` on the server: it would delete the rollback images.

## 8. Monitoring (INF-M1/M2, BE-O1)

Grafana `http://127.0.0.1:3001`, Prometheus `:9090`, Alertmanager `:9093` — bound to
localhost; use `ssh -L 3001:127.0.0.1:3001 -L 9090:127.0.0.1:9090 server`.
Dashboards (folder *GARDA*, provisioned from `infra/grafana/dashboards`, edit
by exporting JSON and committing): **Overview** (SOS, worker heartbeat, notifications,
API), **Jobs, backups, certificates**, **Host & containers**.

Health and metrics endpoints of the app:

| Endpoint | Where | Meaning |
|---|---|---|
| `GET /health` | API `:8080` (also via nginx) | DB + Redis reachable |
| `GET /ready` | API `:8080` (also via nginx, status only) | DB, Redis and MinIO reachable (503 otherwise) |
| `GET /metrics` | API `:8080`, internal only | Prometheus: HTTP metrics + Go/process |
| `GET /health` | worker `WORKER_HTTP_ADDR` (`:9091`), internal only | 200 only if the notification dispatcher and the scheduler ticked within 60 s (container healthcheck) |
| `GET /metrics` | worker `:9091`, internal only | Prometheus: notification, job and backup metrics |
| `GET /auth/health/ready` (`/live`, `/started`) | Keycloak management port `:9000`, internal only | Keycloak serves requests (database reachable, start-up/migration done); container healthcheck |
| `GET /auth/metrics` | Keycloak `:9000`, internal only | Prometheus: JVM, HTTP, database pool, cache metrics |

Keycloak 26 serves health and metrics only on its management port 9000, which is not
published on the host and not proxied; its main port 8080 answers 404 for both. nginx
answers 404 for `/metrics`, `/api/metrics`, `/auth/metrics` and `/auth/health` anyway,
so metrics are never reachable from outside. By hand:
`docker compose exec keycloak sh -c 'exec 3<>/dev/tcp/127.0.0.1/9000 && printf "GET /auth/health/ready HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n" >&3 && cat <&3'`.

Scraped: api `:8080/metrics`, worker `:9091/metrics`, Keycloak `:9000/auth/metrics`, MinIO, node-exporter
(host, incl. the off-site textfile metrics), cAdvisor (containers), postgres/redis
exporters, blackbox probes of `https://SERVER_HOST` and `:9443` (TLS chain + expiry).
Alert rules: `infra/prometheus/alerts.yml`; e-mail via `ALERT_EMAIL_TO` + `ALERT_SMTP_*`
(empty = alerts only in the UI). Critical alerts repeat hourly until resolved.

Metric contract with the backend (alert rules and dashboards depend on it):

- API: `sp_http_requests_total{method,route,status}`,
  `sp_http_request_duration_seconds{method,route}` (route = route pattern),
  `sp_tenancy_errors` (client company data that does not fit the realm settings, §2).
- Worker: `sp_notifications_total{channel,event,result=sent|retry|failed}`,
  `sp_notification_queue_depth{lane=sos|normal}`, `sp_notifications_failed_total{event}`,
  `sp_sos_unacknowledged`, `sp_worker_heartbeat_timestamp_seconds`,
  `sp_job_runs_total{job,result=success|error|skipped}`,
  `sp_job_last_success_timestamp_seconds{job}`,
  `sp_backup_last_success_timestamp_seconds` (0 = no successful backup yet),
  `sp_push_sent_total{kind=webpush|fcm,event,result=sent|retry|failed|gone}`
  (push is not counted in `sp_notifications_total`; the API exports it for test pushes).
- Off-site job (node-exporter textfile): `sp_offsite_backup_last_result`,
  `sp_offsite_backup_last_success_timestamp_seconds`, `sp_offsite_check_last_result`,
  `sp_offsite_check_last_success_timestamp_seconds`.
- Both app processes: Go and process collectors (`go_*`, `process_*`).

Failure results are matched as `result=~"error|fail.*"`. The backend label `job`
collides with Prometheus' target label and appears as **`exported_job`** in queries.

Worker and API tuning (`.env`; defaults in brackets): `DB_MAX_CONNS` [20, per process],
`DB_STATEMENT_TIMEOUT` [30s], `NOTIFY_WORKERS` [4, min 2], `BACKUP_HOUR` [2],
`BACKUP_TZ` [Asia/Jakarta], `BACKUP_TIMEOUT` [1h]. Fixed in `docker-compose.app.yml`:
`WORKER_HTTP_ADDR` [:9091 — healthcheck and Prometheus use it],
`WORKER_SHUTDOWN_TIMEOUT` [40s; the worker container has `stop_grace_period: 60s`],
`BACKUP_KEYCLOAK_DATABASE_URL` (§5).

Logs: every 5xx is logged with its `request_id` (also returned to the client);
notification deliveries log the `request_id` of the API call that caused them.
Docker logs are capped at 5 × 10 MB per container (`x-logging`), so they cannot fill
the disk; `DiskAlmostFull` fires at 85 %.

## 9. Component notes

* **Object storage (INF-D2):** MinIO Inc. stopped publishing community images
  (`minio/minio` no longer exists on Docker Hub). The stack uses **Silo**
  (`pgsty/silo`, the Pigsty-maintained fork of the last open-source MinIO; same
  `MINIO_*` variables, `/minio/*` routes, metrics and on-disk format) and `pgsty/mc`,
  pinned by tag **and digest**. Before each upgrade read the fork's release notes.
  Alternatives if the fork stalls: build MinIO/Silo from source in CI from a pinned
  tag (we already push images to GHCR), or migrate to another S3 server (Garage,
  SeaweedFS, Ceph RGW) — the API only needs S3 GET/PUT, presigned GET and versioning;
  migrate data with `mc mirror`.
* **Images** are pinned to minor/patch tags (Silo, mc and Keycloak also by digest);
  Dependabot proposes updates (Keycloak and Postgres majors are ignored — they need a
  planned migration, §2). Keycloak minor/patch updates migrate its database too: deploy
  them with the §2 *Upgrading Keycloak* steps (backup, smoke test).
* **Container hardening:** `no-new-privileges` everywhere; api/worker/web read-only
  with tmpfs and no capabilities (api/worker run as a non-root user); edge nginx
  read-only; exporters read-only without capabilities; memory limits on Keycloak,
  MinIO, Prometheus, Grafana (`*_MEM_LIMIT` in `.env`). cAdvisor runs privileged
  (host metrics).
* **Least-privilege object storage (INF-S5):** with `MINIO_APP_ACCESS_KEY/SECRET_KEY`
  set (default for `make env`), `minio-init` creates a user limited to the photos and
  backups buckets (no delete) for the API/worker, and with `MINIO_OFFSITE_*` a
  read-only user for the off-site job. Empty = root credentials (old behaviour).
  Uploaded photos cannot be replaced (the API refuses overwrites, the photos bucket
  is versioned); EXIF/GPS metadata is removed before storage.
* **nginx:** upstreams re-resolve via Docker DNS (no 502 after redeploys); every
  location sends the full proxy header set (`snippets/proxy-common.conf`):
  `X-Real-IP $remote_addr`, and `X-Forwarded-For` is the client address only (a
  client-supplied value is never appended). Rate limits for the API (30 r/s, burst
  200, SOS never limited), the token endpoint (1 r/s, burst 30) and `/auth`; the API
  adds its own per-user/per-tablet limits (§10).

## 10. Security settings, audit log and limits (BE-S*)

| Variable | Default | Meaning |
|---|---|---|
| `KEYCLOAK_WEB_CLIENT` | `securepatrol-web` | Web roles (admin, supervisor, hr, client-readonly, platform-admin) only count in tokens of this client (fixed in `docker-compose.app.yml`) |
| `KEYCLOAK_TABLET_CLIENT` | `securepatrol-tablet` | The `device` role only counts in tokens of this client (fixed in `docker-compose.app.yml`) |
| `PLATFORM_ADMIN_REALMS` | *(empty = any)* | Realms whose `platform-admin` users manage channels, ops alerts and backups (§2) |
| `TRUSTED_PROXIES` | `.env`: `${SP_DOCKER_SUBNET}` (172.28.0.0/24); backend default without it: `10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,127.0.0.1/32,::1/128` | Peers whose `X-Real-IP` header is believed (nginx); `X-Forwarded-For` is ignored |
| `WHATSAPP_API_URL_ALLOWLIST` | `https://graph.facebook.com/` | Allowed WhatsApp API URL prefixes (comma-separated) |
| `SMTP_ALLOWED_PRIVATE_NETS` | *(empty)* | Private IPs/CIDRs an SMTP host entered in the UI may resolve to |
| `RATE_LIMIT_USER_WRITES_PER_MIN` | `120` | Writes per web user per minute (0 = off) |
| `RATE_LIMIT_DEVICE_WRITES_PER_MIN` | `600` | Writes per tablet per minute — high enough for an offline backlog |
| `RATE_LIMIT_SOS_PER_MIN` | `5` | New SOS alerts per tablet per minute (retries are never limited) |
| `RATE_LIMIT_AUTH_FAILURES_PER_MIN` | `30` | Failed logins/invalid tokens per client IP before 429 |
| `RATE_LIMIT_GUARD_SESSIONS_PER_MIN` | `20` | Server PIN checks (`POST /device/guard-sessions`) per tablet per minute |
| `GUARD_TOKEN_SECRET` | *(derived)* | HS256 key of guard tokens, ≥ 32 bytes. Unset = derived from `SETTINGS_ENCRYPTION_KEY` (HKDF). Changing it ends all guard sessions (guards unlock again online) |
| `GUARD_SESSION_TTL` | `12h` | Lifetime of a guard token (5m–168h); the tablet re-verifies the PIN after it |
| `GUARD_TOKEN_GRACE` | `168h` | How long after expiry a token still proves records made before its expiry (offline queue; = the 7-day sync window) |
| `QR_SIGNING_SECRET` | *(derived)* | HMAC key of checkpoint QR codes, ≥ 32 bytes. Unset = derived from `SETTINGS_ENCRYPTION_KEY`. **Changing it invalidates every printed signed QR code** (regenerate + reprint) |

nginx must pass the client address as `X-Real-IP $remote_addr` (it does in
`infra/nginx`, §9); otherwise audit IPs and per-IP limits see nginx's address.
Rate limits are kept in Redis and are skipped (logged) while Redis is down.

**Audit log.** Every write request is recorded in `audit_log` (who, realm,
roles, route, resource, client IP, status; a redacted copy of the body for
admin/supervisor/HR changes; before/after for attendance overrides and guard,
site, route, device, shift and template changes). Admins read their realm's
entries in the web app or via `GET /api/v1/audit`. The table is append-only — a
database trigger rejects UPDATE, DELETE and TRUNCATE for every role (§1). Retention:
keep it; if it must be pruned, do it as a DBA (`POSTGRES_USER`) with the trigger
temporarily disabled and record that in the change log.

**Uploads.** Photo metadata (EXIF/GPS) is removed before storage and photos
cannot be replaced once uploaded (the photos bucket is also versioned).

### Data retention and personal data (BE-S9, UU PDP 27/2022)

The worker's `retention` job runs hourly (in batches; a backlog drains over
several runs) and applies these periods (days; `0` = keep), set in `.env`:

| Data | Variable | Default | What happens |
|---|---|---|---|
| Visitor logs + visitor photos | `RETENTION_VISITOR_DAYS` | 365 | row and photo deleted |
| Clock-in selfies | `RETENTION_SELFIE_DAYS` | 365 | photo deleted, reference cleared (attendance kept) |
| Attendance and checkpoint-scan GPS | `RETENTION_GPS_DAYS` | 365 | coordinates cleared |
| Notification contents | `RETENTION_NOTIFICATION_DAYS` | 180 | subject, body, recipient, dedupe key cleared (the row stays for statistics) |
| Incident / defect / checkpoint photos | `RETENTION_EVIDENCE_PHOTO_DAYS` | 0 (keep) | photo deleted, reference cleared — evidence: set only on legal advice |

Photos are deleted **with every version** (the photos bucket is versioned), so
the app's MinIO user needs `s3:DeleteObject`, `s3:DeleteObjectVersion` and
`s3:ListBucketVersions` on the photos bucket only (`minio-init.sh`; re-run with
`docker compose up -d minio-init` after upgrading). Failures are retried next
run; watch `sp_retention_items_total{result="failed"}` and the `retention` job
in `sp_job_runs_total`. Off-site restic snapshots keep deleted data until they
expire (30 daily + 12 monthly). `audit_log` is append-only and not purged in v1.
Backups (`BACKUP_RETENTION_DAYS`) are handled by the bucket lifecycle.

Visitor ID card numbers are encrypted at rest (AES-256-GCM, key derived from
`SETTINGS_ENCRYPTION_KEY` with HKDF, info `securepatrol pii v1`) and shown masked
(`3201********0001`) except on the visitor detail for admins/supervisors. Rows
stored before this change are encrypted by the retention job. **Changing
`SETTINGS_ENCRYPTION_KEY` makes stored ID numbers unreadable** (shown as
`[unreadable]`) — keep the key in the config backup.

### Tablet health

Tablets send a health beacon (`POST /device/telemetry`, ≤ 1/min) — app version,
outbox backlog, SOS pending, clock offset, recent errors. The web *Devices* page
shows the latest one; Prometheus gets `sp_device_outbox_pending{device}` from the
API. A tablet whose beacon is old or whose outbox keeps growing is offline or
stuck (see §3).

### Signer service (chain-head anchoring, TAQ-56, D-071)

The `signer` container signs the head of every site's record chain (migration 011) with an
Ed25519 key that only it can read, and stores the result in `signed_heads`. After a head is
signed, the past cannot be rewritten *and re-chained* without the signature check
(`repository.VerifyChain`) noticing. It does **not** stop the application role from
appending a false change: that appears as a new chain entry with its origin. The claim is
"tamper-evident history anchored outside the app".

* **What runs.** Own uid (10010), key file `0400` on its own volume `signer_keys` (`/keys`),
  DB role `sp_signer` (read chain tables, append to `signed_heads` and `keyring`, nothing
  else). Signs due heads every minute: *hourly*, *day_end* (first signature after the
  site's local midnight) and *on_demand*: `POST http://signer:9092/sign?site_id=<uuid>`
  from inside the compose network (for a proof-pack export). Refuses a lower seq, a different
  hash at a signed seq, a changed entry at the last signed seq and broken links since then
  (logged as errors; the signer stays up). `GET /health`, `GET /pubkey`.
* **Key generation (install time).** `make signer-key` (`make up` and `deploy.sh` run it):
  creates `/keys/signer.key` if missing, prints the **fingerprint**. Record the fingerprint
  somewhere that is not this server (owner's safe, the client contract): verifiers pin it.
  The key is never in an image, `.env`, a log or the repo. Without a key the signer exits.
* **Pin for the web's per-record check (D-086).** Set `CHAIN_KEY_PINS=<fingerprint>` in `.env` (the one `make signer-key` printed,
  from your own record of it, never read back from the database) and recreate the API (`docker compose up -d`). Several are
  comma-separated; Every pin must be a key in the keyring, else every record reads "Not checked": a typo, a fingerprint added before its key is there, or a removed keyring row. A value that is not 64 hex characters does the same and is logged as an error at start; the API and the worker (SOS delivery) still start. Without it the record drawer says "signed (key not
  pinned)": a database owner who swaps the keyring and heads would look the same. With it, heads under any other key read "Not checked".
  A rotation needs no change (the handover is followed from the pinned key). **After a new epoch for a lost key add the new fingerprint and keep the
  old one** (`CHAIN_KEY_PINS=<old>,<new>`): until the new one is pinned every signed record reads "Not checked", also with no pin at all.
  **After a key compromise, remove the old key** (`CHAIN_KEY_PINS=<new>`): while it stays pinned its holder can backdate a signature and
  the record still reads as signed (D-086); records signed only by the old key then read "Not checked".
  Host root can change this setting, so it is still not independent proof.
* **Backup.** Copy the key once, offline, to the owner's safe:
  `docker compose run --rm --no-deps -T --entrypoint cat signer /keys/signer.key`
  (prints the seed to the terminal: do it on the server console, not over a logged session).
  It is deliberately **not** part of `make backup-db` or the off-site backup: the vendor
  who holds database backups must not hold the key. The `keyring` and `signed_heads` rows
  are in the database dump.
* **Rotation (planned, e.g. yearly or staff change).** Generate the new key on a scratch
  volume/path, then, with both key files readable by the command:
  `signer rotate --old-key OLD --new-key NEW` (needs `SIGNER_DATABASE_URL`). Both keys sign
  the keyring entry (new key = possession, old key = handover). Put NEW at
  `/keys/signer.key` (remove OLD from the volume, keep it offline), restart the signer. Old
  heads stay valid; clients that pinned the old fingerprint follow the chain of handovers
  and need no new pin. Heads signed with the old key *after* the rotation are refused.
* **Loss or compromise.** The old key cannot vouch for a successor. Start a new epoch:
  `signer new-epoch --new-key NEW --reason "key leaked"` , install NEW, restart. Epoch n+1
  keys are **not** trusted until each client re-pins the new fingerprint out of band, **and the old key is not treated as retired by a client until it has pinned the new key**: until then the
  old (leaked) key still verifies heads signed after the new epoch began. Tell every client to pin the new fingerprint first; `signer verify` shows `WARNING: untrusted new_epoch present` while a client has not (`garda-verify` and the online check warn too, D-087);
  heads signed in epoch n stay verifiable under the old pin but a compromise means nothing
  signed by that key after the leak is evidence: note the date in the incident log. If the
  key is merely lost the same procedure applies (there is no recovery of a lost key).
* **The signer's own record.** `/keys/signed-heads.jsonl` (same volume, 0600) lists every head it signed, written
  before the database insert. If `signed_heads` loses rows (wiped, restored from an old dump) the signer logs `SIGNED
  HEADS LOST FROM THE DATABASE`, refuses to sign the affected sites and goes unhealthy: look at who changed the
  database, then `docker compose exec signer /app/signer restore-heads`. Each line links to the previous one (hash) and carries a signature.
  * **A line that is not a head this signer wrote** (unknown key, bad signature) is set aside and logged at start (`high-water file: line set aside`); it does
    not stop signing. If such a line shows up *while the signer runs*, or lines of a real site are signed by a key the keyring lacks (the keyring was wiped), the
    signer's health (`/health`, `docker compose ps`) turns red and says so: someone wrote to the signer volume or to the database. Find out who, keep the file as
    evidence, then restart the signer (that acknowledges the lines found at start). Lines of a real site signed by a key the keyring lacks keep the health red even after a restart: once the cause is understood, move the file aside as in the hard-error steps below.
  * **A hard error** (a line removed, changed or reordered, links stripped, text that is not JSON) stops the signer from starting, and `restore-heads` and `export` read the
    same file and stop too. Recovery: stop the signer; move the file aside (`mv /keys/signed-heads.jsonl /keys/signed-heads.jsonl.damaged`, keep it, it is evidence);
    put the newest offline backup of the file in its place (or leave it absent: the signer then starts with an empty record); start the signer; run
    `restore-heads` if the database lacks heads the backup has. What is lost without a backup is only the signer's memory beyond the database: the database still
    refuses a lower or a different head. Compare the moved-aside file with `signer export` copies taken off the box to see what was changed.
  * A crash in the middle of a write leaves a torn last line; only `signer run` cuts it at start (nothing was signed from it; `verify`, `export` and `restore-heads`
    never write the file).
  * **Limits of the file, plainly.** The link and the signatures do not detect: deleting the newest lines, replacing the file with an older valid copy, or any
    change by someone who also has the key or can write `signed_heads` and `keyring`. Host root plus the signer volume can wedge the signer (a hard error at start),
    replay an old file or rewrite the tail. Heads already copied off the box (`signer export`) cannot be changed by them; that is what the offline copy is for.
  Back this file up with the key (offline); it is small. Losing it removes the signer's memory, not the evidence already in the database.
* **Export for offline anchoring.** `docker compose exec -T signer /app/signer export > heads.json` (all sites, or
  `--site`): heads from the signer's own record plus the keyring, JSON, verifiable with the public key and the
  `garda-head:v1|site|seq|entry_hash|signed_at|key_id` payload. Copy it off the box (daily delivery is TAQ-22).
* **Check.** `docker compose exec signer /app/signer verify --site <uuid> --pin <fingerprint> --max-age 26h`: exit 1 with
  `BROKEN`, `UNSIGNED` (entries, no signed head) or `STALE` (entries after a head older than the limit).
* **Verify.** `repository.VerifyChain(site, pins, opts)` = chain break check + signature check
  (`pins` = fingerprints held by the client; none = trust the first key).
* **Verification for clients (TAQ-18, D-073).** `GET /api/v1/sites/<id>/chain/verify?from=&to=&pin=` answers valid or the first
  broken record; `GET .../chain/export?from=&to=` gives the bundle that the client checks on their own machine with
  `garda-verify --pin <fingerprint> --expect-from <day> --expect-to <day> bundle.zip` (no database, no network; static binary, also at `/app/garda-verify` in the
  image; build: `CGO_ENABLED=0 GOOS=linux|darwin|windows GOARCH=amd64|arm64 go build -trimpath -o garda-verify ./cmd/garda-verify`).
  Hand the client the fingerprint printed by `make signer-key` in person or on paper, not in the same mail as the bundle.
  Guide and bundle format: [chain-verification.md](chain-verification.md) / [chain-verification.id.md](chain-verification.id.md).
  An UNSIGNED, UNSIGNED TAIL or STALE result is an operations problem (since D-075 an export asks the signer first: the bundle's `manifest.json` names why it did not sign, and `SIGNER_URL` must reach the signer from the API and worker) (the signer is not running or cannot sign: see "Check" above), not tampering.
* **Monitoring.** `docker compose ps signer` (healthy), `docker compose logs signer` (`sign
  due heads` errors = a site's chain does not verify: treat as an incident).
* **Upgrade path.** A TPM/HSM-sealed key can replace the file behind `LoadKeyFile` without
  changing the data model.

## 11. Troubleshooting

| Symptom | Check |
|---|---|
| `install.sh` stops with `FAIL` lines | Nothing was changed yet: fix each line, run again (§1). |
| `install.sh` stops with `FAILED at step` | The output above the line says why (often network access while pulling or building images). Run it again. |
| `make up` stops in preflight | Fix the FAIL lines; `make preflight` re-checks. |
| Browser that used the app before can't reach the start page (endless loading, error after login, wrong organisation) | Open `https://SERVER_HOST/?reset`: clears this browser's sign-in state and the Keycloak session, then sign in again. `/?org` only re-opens the organisation picker. After 20 s of loading the app offers *Reset sign-in* itself. |
| Web login loops / "invalid token" | `KEYCLOAK_PUBLIC_URL` = `https://SERVER_HOST/auth` (the URL in the browser + `/auth`) and the realm in `KEYCLOAK_REALMS`; `make keycloak-config`. |
| "Invalid redirect uri" on login | `make keycloak-config` (redirect URIs follow `PUBLIC_URL`). |
| Keycloak stays "starting"/unhealthy after an upgrade | `docker compose logs keycloak`: schema migration still running (large session tables), an unknown/removed option, or the database is from a **newer** Keycloak (restore the matching dump, §2). The healthcheck allows 3 min + 10 × 20 s. |
| preflight: `KEYCLOAK_ADMIN … Keycloak 24 names` | Rename to `KC_BOOTSTRAP_ADMIN_USERNAME` / `KC_BOOTSTRAP_ADMIN_PASSWORD` (sed command in the message, §2). |
| `make keycloak-config` fails at "logging in" | The bootstrap admin was replaced or got OTP: set `KEYCLOAK_AUTOMATION_CLIENT_ID/SECRET` (§2 *Master realm hardening*). |
| Tablet login "bad credentials" although the password is right | Device account profile incomplete (needs first/last name and e-mail — accounts created in the web app have them) or a required action is pending: *Users → user → Details*. |
| Web roles missing in the token / 403 after a new realm role | The client's role scope: `make keycloak-config`, or add the role under *Clients → securepatrol-web → Client scopes → Dedicated scope → Scope* (§2). |
| Browser warns about the certificate | CA not installed on that device (§6), or `SERVER_HOST` differs from the address typed. |
| Photos don't load | `MINIO_PUBLIC_ENDPOINT` = `SERVER_HOST:9443`, port 9443 reachable, CA trusted. |
| 403 on `/auth/admin` | Your address is not in `ADMIN_ALLOW_CIDRS`; use the SSH tunnel (§2). |
| 429 Too Many Requests from nginx | nginx rate limit; check for a misbehaving client in `docker compose logs nginx`. |
| 429 `rate_limited` from the API | Wait `Retry-After` seconds; raise the `RATE_LIMIT_*` values (§10) if legitimate traffic hits them. |
| No notifications | *Settings → Notification log* errors; `make logs` (worker); rules exist for the site; worker `/health` (`:9091`) is 200; Grafana *Overview* (heartbeat, `sp_notification_queue_depth` not growing). |
| Worker "unhealthy" (503 on `:9091/health`) | Dispatcher or scheduler stalled for > 60 s: check the worker log and Postgres reachability; restart the worker. Redis being down does **not** stop notifications. |
| `ops_backup_failed` / `ops_backup_stale` / `BackupStale` | `make logs` (worker) for the `pg_dump` error; MinIO disk space; `BACKUP_TIMEOUT` too short for the database size. |
| Off-site backup alert | `docker compose logs backup-offsite`; is the disk mounted? `make offsite-backup`. |
| Tablet "device_pending" | Approve it in *Settings → Devices*. |
| Tablet "guard_not_allowed" | Guard inactive or assigned to another site. A guard deactivated during a shift can still send SOS: see *Deactivating a guard who is on shift*. After a removal from the site, clock-ins, clock-outs and SOS still send; other queued records wait until the guard is placed there again (7 days at most). |
| Tablet "pin_locked" | Five wrong PINs: wait 15 min, or set a new PIN for the guard in *Guards*. |
| Many `guard_unverified` records | Tablets unlock offline or the guard token is rejected: check the tablet's connectivity; after changing `GUARD_TOKEN_SECRET` guards must unlock online once. |
| Scans flagged `qr_invalid` | Sticker printed before *Regenerate QR codes* (or a copied/forged code); reprint the route's QR sheet. `qr_unsigned` = route still uses old plain codes. `qr_stale` = sticker older than `QR_WINDOW` (or printed before time windows existed, or a photo of one): reprint. |
| `patrol_not_started` while patrols happen | The route's schedule window/grace does not match practice, or the tablet is offline (the alert is real until the session syncs). Check *Patrol compliance*. |
| Admin gets 403 `platform_admin_required` on Settings → Channels/Backups | Assign the `platform-admin` role (§2) and check `PLATFORM_ADMIN_REALMS`. |
| Everyone sees 403 after login | Token issued to an unexpected client: check `KEYCLOAK_WEB_CLIENT`/`KEYCLOAK_TABLET_CLIENT` match the Keycloak client IDs. |
| Saving channels: `secret_required` | Re-enter the password/token when changing host/port/user or API URL/phone number ID. |
