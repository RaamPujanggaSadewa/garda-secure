# TAQ-25 design: client companies inside one vendor

Status: **accepted**; owner choices answered 2026-12-08 (section 8). Written against `init` at `f5c5b55`; steps 0-5 are
built (D-092, D-094, D-097, D-098, D-104, D-106); 6 and 7 are not. Paths are under `backend/internal/` unless they start with another top folder.

Goal (TAQ-25): sites are grouped under client companies; a client user sees only its own sites; vendor staff see all; the
existing Keycloak realms keep working; existing data migrates. Words used here: **vendor** = the security company (one
install), **client** = a customer company (not an OAuth client), **V** = the vendor's Keycloak realm, **dedicated realm**
= a realm that belongs to one client.

## 1. Today

- The tenant boundary is the realm: `sites.keycloak_realm`, checked by `h.siteFor` (`handler/handler.go`) and
  `h.visibleSites` (`handler/scope.go`). Tablets are bound to one site (`h.deviceSite`).
- A user can be narrowed to some sites by the token claim `sites` (D-042). **No claim means the whole realm**
  (`middleware/auth.go` `extractSites`). A vendor that keeps several clients in one realm is one forgotten attribute away
  from showing a client everything.
- A vendor with one realm per client (PRD OQ-6, `infra/keycloak/new-realm.sh`) has no account that sees all of them.
- `sites.client_id` is free text (migration 001), used for display only. It grants nothing.

## 2. Model

Migration 017 (PR 2 reserves the number), additive only:

```sql
CREATE TABLE client_orgs (id uuid PRIMARY KEY, name text NOT NULL,
    home_realm text UNIQUE,                -- NULL = this client lives in V
    active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now());
CREATE UNIQUE INDEX ON client_orgs (lower(name));
ALTER TABLE sites      ADD COLUMN client_org_id uuid REFERENCES client_orgs(id);
ALTER TABLE push_users ADD COLUMN client_org_id uuid,
                       ADD COLUMN all_client_sites boolean NOT NULL DEFAULT false;
```

New setting `VENDOR_REALM`, read by the API **and the worker** (it targets pushes). **Empty = today's behaviour**, and
the client management API answers `clients_disabled`. When set, it must be listed in `KEYCLOAK_REALMS` (a typo would
leave the real vendor realm treated as "any other realm") and `PLATFORM_ADMIN_REALMS` must equal it (empty means any
realm, and backups are whole-install dumps). The API checks both at startup and `infra/scripts/preflight.sh` mirrors them,
so `deploy.sh` fails before it touches anything.

`sites.keycloak_realm` keeps its meaning, "where this site's tablets and local users live", and never changes. So no
tablet re-registers and no user moves. `home_realm` never changes either.

Invariants, enforced on every write (disabling a user is always allowed):

| # | Rule | Why |
|---|---|---|
| I1 | A site of client C is in `C.home_realm`, or in V when that is NULL | client users and tablets can reach it |
| I2 | A dedicated realm holds no other client's site; `home_realm` is not V and, for an **active** client, is listed in `KEYCLOAK_REALMS` | its users see the whole realm |
| I3 | A tablet is assigned only to a site of its own realm | `updateDevice` (`handler/admin.go`) checks only `siteFor`; once vendor staff see across realms, a tablet of client A could be put on a site of client B and download its roster and PIN hashes |
| I4 | `client_org` is set only on a V user whose single web role is `client-readonly` | a client never holds a staff role |
| I5 | A user with `client_org` always has a non-empty `sites`: `["by-client"]`, or site IDs of that client | rollback safety, below |

I1 and I2 are checked when a client is created as well as on site writes. Stored data that breaks them (someone changed
`VENDOR_REALM` or `KEYCLOAK_REALMS`) is logged as an error at startup and **never stops the API**, which would stop SOS
for every client; the access table below fails closed for the affected users.

One case the table cannot cover: `VENDOR_REALM` set to a client's own realm would give that client's staff every site of
every client. So **if `VENDOR_REALM` equals any client's `home_realm`, active or not, the API and the worker treat it as
unset** for access, push and `/clients` (there is no "Realm V" row), and log the error.

### Who may write the binding

Only an **unrestricted V admin** (role `admin`, no `sites` claim) chooses a client:

- `client_org_id` of a site. It is not part of `siteBody`, because `updateSite` replaces every field from the body and the
  current web form would clear it. It has its own call, `PUT /sites/:id/client`.
- `client_org` of a user, and the value `by-client`. A site-limited admin could otherwise create a login that sees more
  than they do.

Every other caller that creates a site gets the client **derived** from their realm (the client whose `home_realm` it is,
else none); a body naming a different one is refused. Creating a client with a `home_realm` assigns all of that realm's
unassigned sites to it in the same transaction, so no one has to edit another realm's sites one by one. The confirmation
shows their distinct `client_id` texts: a realm that really holds two customers must not be made a dedicated realm.

**Once set, a site's client cannot be changed or cleared if anything references the site**: any row in any table with a
`site_id` (shifts, visitor logs, SOS alerts, defects, routes, guards, tablets, rules, chain entries, ...), not only the
hash chain. A test lists the tables from `information_schema`, so a new table cannot be forgotten. A mistaken assignment on a
used site is corrected by the operator in the database, as a runbook step (owner choice D).

### Who sees what

The first matching row wins. A `sites` claim with site IDs can only narrow the result.

| Caller | Sites |
|---|---|
| Tablet | its one site (unchanged) |
| Token **carries a `client_org` claim**, whatever its value | roles other than `client-readonly` are dropped. Sites: the client's sites in the caller's realm, only if the claim is exactly one existing, active client **and** `sites` is exactly `["by-client"]` or a list of site IDs. Anything else (empty, malformed, two values, missing or mixed `sites`) = **nothing** |
| Realm V, `admin` / `supervisor` / `hr` | every site of every realm (owner choice C) |
| Realm V, anyone else | only the sites listed in `sites`; none listed = **nothing** |
| Dedicated realm of an **inactive** client, `client-readonly` only | nothing (also with `VENDOR_REALM` empty) |
| Any other realm | staff: the whole realm (unchanged). `client-readonly` only: sites of the realm with no client, or with the realm's own client, so a changed `VENDOR_REALM` or a stray assignment shows them nothing foreign |

`extractSites` today turns `["by-client"]` and `["garbage"]` into the same empty restricted list. The principal therefore
parses `by-client` explicitly, and the push snapshot stores it as `all_client_sites = true` next to `sites = '{}'`.
**Every "nothing" result is stored as `sites = '{}'`, `all_client_sites = false`**, never as the claim's site IDs. The
refresh fingerprint in `RefreshPushAudience` (`handler/push.go`) includes `client_org`, so a rebind is not throttled.

### Keycloak

Same realms, same roles. One new user attribute `client_org` (admin-edit only) mapped to a claim on `securepatrol-web`,
added by `infra/scripts/keycloak-config.sh` the way it adds `sites`. The mapper must be **multivalued**: a
single-valued one sends one of two values and hides the error. Dedicated realms do not need it: their
users already see exactly their client's sites.

`/users` in V requires `client_org` for a `client-readonly` user and **always writes `sites`** for one: an empty list (the
web picker's "all locations") is stored as `["by-client"]`, because `kcadmin.SetSites` would delete the attribute and
`checkSites` rejects the word as input.

Why `by-client`: code that does not know `client_org` reads it as a restriction to no site, while a user with no `sites`
attribute sees the whole realm. Checked on the current code: no claim → `restricted=false`; `["by-client"]` →
`restricted=true`, 0 sites. New code fails closed on a missing `sites`, but **old code does not**, and the Keycloak console
can remove the attribute at any time. Rollback therefore starts with a check (§4).

### Deactivating a client

A client can be deactivated only when all its sites are deactivated first (D-060, which already refuses future shifts and
active tablets). That stops the monthly recap, proof-pack and absence jobs for those sites, so e-mail and WhatsApp rules
fall silent without touching them. For sites of an inactive client the API also refuses reactivation, creation, tablet
assignment and new shifts or templates, and the shift generator skips deactivated sites (`GenerateAllShifts` does not
today). Its users see nothing and get no push (table above). Vendor staff keep the history and can still export it.

For a dedicated realm, the table row is not enough: old code has no such row and `siteFor` ignores `sites.active`. So
offboarding also **disables logins in Keycloak**, which survives any rollback: every client-held account of that realm
(any role), or the whole realm once V staff can see its sites (PR 4).

### Existing installs

- **One realm holding everything:** set `VENDOR_REALM` to it. Before that, list its `client-readonly` users: those without
  `sites` will see **nothing** until bound; those with site IDs **keep** them, so check that none spans two clients.
- **One realm per client:** create V for vendor staff; each old realm becomes a client with that `home_realm`. Its users
  and tablets behave as before.
- Do not set `VENDOR_REALM` on a realm with client users before PR 5 is deployed: PR 3 hides the sites from unbound ones,
  and only PR 5 can bind them. After it, bind each one right after setting it (runbook §2).
- Both: the operator needs a `platform-admin` account in V first (the runbook lets it live in a client realm today).

Sites in V are grouped by hand, on a screen that shows the old `client_id` text as a hint. Nothing is backfilled in SQL:
merging two spellings wrongly would show one client another's data.

## 3. Evidence stays verifiable

No client or site-grouping field is signed or hashed. Some hashed columns hold actor text such as `realm/username`
(`overridden_by`, `reviewed_by`, `amended_by`); it is written once and this change never rewrites it.

- `chain_record_hash` (migration 011) hashes columns of `attendance_records`, `checkpoint_scans`, `incidents` and
  `incident_amendments`. 017 touches none of them. The genesis value comes from the site ID.
- A signed head is `site|seq|entry_hash|signed_at|key_id` (`signer/payload.go`).
- The bundle manifest carries site ID and time zone (`chainproof/bundle.go`); kept proof packs are keyed
  `proof-packs/<site>/<month>.pdf` (`proofpack/key.go`).

So existing chains, signed heads, downloaded bundles and proof packs verify unchanged. Rules for every build PR: never
change a site ID or a record row, add no `hash_version`.

## 4. Rollback

**Do not restore the pre-deploy dump.** It drops records written since, and the signer then refuses to sign: "SIGNED HEADS
LOST FROM THE DATABASE" (D-071). Today both `infra/scripts/deploy.sh` (its failure message) and runbook §7 say to restore
it after a migration, so **PR 2 changes both in the same PR as the migration**.

Step 0, for **every** image rollback and for turning off `VENDOR_REALM`, while the new code still runs. Disable:

- (a) V `client-readonly` users without `sites`;
- (b) users with `client_org` whose `sites` is missing or holds an ID that is not that client's (old code would show it);
- (c) if the target release predates PR 5, **every** `client_org` user: PR 3 and 4 code lets them in without the field
  rules of choice B;
- (d) client-held accounts still enabled in the realm of an inactive client.

Disable through `/users`, which also logs the user out and deletes their push subscriptions. If disabled in the console
instead, delete their `push_users` rows too, or pushes continue until the snapshot ages out (30 days). The lists come from
`infra/scripts/client-rollback-check.sh`.

Turning off only `VENDOR_REALM`: step 0, unset, restart.

Image rollback to a release without migration 017 (between releases that both have it, there is no schema step):

1. Step 0.
2. Stop `api` and `notification-worker`.
3. Copy `017_*.down.sql` out of the current checkout **before** checking out the old tag, which does not contain it.
4. Run it as the owner role and set `schema_migrations.version = 16`. The old image otherwise does not start
   (golang-migrate: `no migration found for version 17`, checked with v4.20.1 and its stub driver).
5. Deploy the old tag. Only the grouping is lost.

Bound client users see nothing on old code (`by-client`) and get no push (`sites = '{}'`). Client users narrowed to site
IDs keep exactly those.

## 5. Enforcement: everything that can leak

One `Scope` value, built from the principal by the table in §2, replaces every direct realm comparison. `siteFor`,
`visibleSites` and the repository list queries take it. Handlers never read `p.Realm` to decide access.

### API routes (`handler/handler.go` `Register`)

| Routes | Check today | Change |
|---|---|---|
| `/sites/:id` (get, put, activate, deactivate), `/sites/:id/{chain/verify,chain/export,proof-pack,floorplans}`; `/guards/:id`, `/guards/:id/pin`; `/shift-templates*`, `/shifts*`; `/attendance/*` web routes; `/patrol/{routes*,live,sessions,sessions/:id,scans/:id/chain}`; `/incidents*` web routes; `/sos`, `/sos/:id/acknowledge`; `/defects*`, `/visitors*` web routes; `/media/url`; `/reports/*`; `/dashboard/summary`; `/notifications/rules*`, `/notifications/log/:id/retry`; `POST /flags/review`; `POST /ws/ticket` | `siteFor`, directly or through `routeFor`, `shiftFor`, `guardFor`, `templateFor`, `ruleFor` | `siteFor` uses `Scope` |
| `GET /sites`, `/sos/active`, `/flags`, `/notifications/log` | `visibleSites` | uses `Scope` |
| `GET /guards` (no `site_id`) | `ListGuardsByRealm` | query by visible site IDs |
| `POST /sites`, `PUT /sites/:id/client` (new) | `POST` takes the realm from the token | §2 "Who may write the binding"; realm of a new site by I1 |
| `POST /guards`, `PUT /guards/:id` | `EmployeeIDTaken` checks the **caller's** realm | check the **site's** realm, or vendor staff create duplicates in a client realm. Moving a guard needs both sites in scope; history stays with the old site (choice G) |
| `/devices`, `/devices/:id`, `/devices/:id/reset` | `device.keycloak_realm == p.Realm` | vendor staff see all realms; I3 on assignment |
| `/users*`, `/device-accounts*` | Keycloak realm of the caller | stays own-realm (choice A); `/users` follows §2 and I4, I5 |
| `/audit` | rows of the caller's realm, no site column | unrestricted V admin reads all realms; refuse a site-limited caller (open item in `PROGRESS.md`). Vendor changes to a dedicated realm's site are logged under V, so that realm's admin does not see them |
| `/sites/:id/chain/exports` | rows where `realm = p.Realm` (`chain_verify.go`) | write the **site's** realm in `auditExport` and list by site; store the actor as `realm/username` so `admin` of V and `admin` of the client stay distinct |
| `/push/*`, `/me` | caller's own data | `/me` also returns the client |
| `/device/*`, tablet `POST`s, `/media` | `deviceSite` | none, given I3 |
| `/notifications/{event-types,channels}`, `/notifications/ops-*`, `/settings/*`, `/backups` | static, or `platform-admin` | `PLATFORM_ADMIN_REALMS` = V when V is set (§2) |
| `GET /health`, `/ready`, `/metrics` | no tenant data; `/metrics` not proxied | none |

New `/clients` routes: unrestricted V admin only.

### Realtime, storage, exports, jobs, notifications

| Surface | State | Change / leak if missed |
|---|---|---|
| `GET /ws/patrol` | ticket bound to one site after `siteFor` (`patrol_live_ws.go`); hub keyed by site | none. An open socket is not rechecked after access is removed; it carries only "changed" nudges |
| Photos `sites/<site>/<kind>/<uuid>` | write checks the site prefix (`service/media.go`); `/media/url` checks site and role by kind | no object moves. Incident photo keys may name another **kind** (open item), and `getIncident` and the incident PDF presign or embed whatever is stored. Check the kind on write **and on read**: old rows are hashed and cannot be rewritten |
| Pre-signed URLs | bearer links, 15 min | accepted limit |
| Backups bucket | whole-install dumps (`platform-admin`); proof packs by site, read after `siteFor` | none |
| CSV, XLSX, PDF, bundle, proof pack | one site each, after `siteFor`; report queries filter by `site_id`, also per-guard ones (`repository/report.go`, `recap.go`) | keep it that way: a guard who worked at two clients must never be aggregated across sites in a client-visible report. Field rules of choice B apply here too |
| Web push (`notification/push.go` `stagePush`) | all subscribers of the **site's realm**, filtered by their `sites` | **highest risk.** Use the §2 table: client users only their client, none if inactive; V `client-readonly` without sites nothing; V staff also get events of other realms (else their SOS pushes are missing) |
| E-mail / WhatsApp rules, monthly recap | recipients and content per site; deactivated sites skipped by jobs | field rules of choice B. A wrong recipient typed by an admin stays a human error |
| SOS escalation, absent, SLA, patrol-not-started, device health, shift generation, retention, proof-pack job, signer | loop per site or per record | none beyond the push predicate |
| Tablet FCM | active tablets of the site | none, given I3 |
| Ops alerts, Grafana, metrics | operator only, all clients | none |
| Web realm list | `/config.js` publishes every realm and label before login; `web/src/keycloak.ts` `resolveRealm` accepts only listed realms | **anyone can read the client list.** Hiding the picker is not enough: drop client realms from `WEB_KEYCLOAK_REALMS` and let a per-client link `/?realm=<id>` name one. The web accepts any id matching the `new-realm.sh` pattern except `master`, remembers it, and Keycloak rejects unknown ones. The API still trusts only `KEYCLOAK_REALMS`. Guessable realm ids stay guessable |

## 6. Tests that prove isolation

Backend integration tests (embedded Postgres), seeded with two clients inside V and one in a dedicated realm, each with
sites and records carrying a unique marker string:

1. **Route matrix.** Enumerate `app.GetRoutes()`; every route must be listed in the test as scoped, own-data, platform or
   public, so a new route fails CI until classified. For each scoped route use a caller **whose role the route allows**
   (most refuse `client-readonly` by role, which would pass with no tenancy check at all), and require both:
   own IDs → 2xx with the own marker present; another client's IDs → 404/403.
2. **IDs in bodies and queries**, each with its own case: `/ws/ticket`, `/flags/review`, `/media/url?key=`,
   `PUT /devices/:id` `site_id`, `/users` `sites` and `client_org`, `POST /sites` `client_org_id`, own `site_id` with
   another client's `guard_id` or `floorplan_id`.
3. **Exports.** Assert on decoded content: unzip XLSX and bundles; for PDF, whose text is not searchable, assert the rows
   handed to the renderer. The own marker must be present, so an empty file cannot pass.
4. **Principal table.** §2, with `by-client`, `garbage`, mixed, empty and two-value claims, missing `sites`, an inactive
   client, and `client_org` plus `admin`. The same strings through the push snapshot, stored as in §2.
5. **Push and mail.** Raise each event at each site; assert the exact recipients in `notification_log`, including stale
   snapshots (user unbound, rebound or disabled outside the API; snapshot written before `VENDOR_REALM` was set).
6. **Invariants and writers.** I1-I5; a cross-realm tablet assignment; a site-limited V admin trying `client_org`,
   `by-client` and `client_org_id`; a dedicated-realm admin naming another client; reassignment A → NULL → B on a site
   that has only a visitor log; `PUT /sites/:id` without any client field leaves it set; disabling an unbound V
   `client-readonly` user succeeds; offboarding a client and removing its realm from `KEYCLOAK_REALMS` still starts the
   API; a tablet or shift on a site of an inactive client is refused; with `VENDOR_REALM` set to a client's `home_realm`
   (active and inactive), that realm's staff see only their own realm, get no other realm's push, and `/clients` answers
   `clients_disabled`.
7. **Evidence.** Seed at schema 16, save chain tables, signed heads and a bundle; apply 017: tables byte-identical,
   `chain_first_break` empty, the old bundle still verifies, a new export verifies. Repeat after the down script.
8. **Keycloak** (`keycloak-smoke.sh`, `ci-e2e-stack.yml`): the claim is in the token with both values when two are set, a
   user cannot edit it, and the second factor of choice I is demanded.

Each PR shows its tests failing with the guarded predicate removed, **one predicate at a time**: `siteFor`, list
queries, push, devices, audit, binding writers.

## 7. Build order

| PR | Content | Waits for owner choice |
|---|---|---|
| 0 | Incident photo kind on write and read; `/audit` for site-limited users | none |
| 1 | `Scope` refactor, no behaviour change; route-matrix test | none |
| 2 | Migration 017 and down script; `VENDOR_REALM` with its startup and preflight checks, I1/I2 error log; `/clients`; assigning V sites, auto-assigning a dedicated realm's sites, the no-reassignment rule; evidence test; **runbook rollback section and `deploy.sh` message**. No access change, no write to another realm except that grouping column | none (D defaults to refuse) |
| 3 | Enforcement: `client_org` and `by-client` parsing, role stripping, the fail-closed V row, push predicate and snapshot columns, client deactivation with its site refusals and the shift generator fix. Takes effect only with `VENDOR_REALM` or a claim, and no product path can issue the claim yet | none |
| 4 | Vendor staff across realms: sites (incl. creating one in a dedicated realm), devices (I3 in the same PR), push, guard employee ID, export log, audit | C; G (default 1) |
| 5 | **Client logins:** Keycloak attribute and mapper, `/users` writes with I4/I5, field rules of B on the server (JSON, CSV/XLSX, recap; push and e-mail bodies too if B(3)), second factor of I (`MFA_ROLES` in `keycloak-config.sh`, `kcadmin.MFARoles`, and `keycloak-smoke.sh`, which logs a `client-readonly` user in without OTP today), the rollback check script | **B and I** |
| 6 | Web: clients screen, site and user pickers, per-client realm link, demo mock, i18n | B, H |
| 7 | Enable guide; rehearsal of enable and rollback on the Docker stack | none |

### Build notes

- A failing `VENDOR_REALM` / `PLATFORM_ADMIN_REALMS` config check **refuses to start**; stored-data errors only log.
- A logged I1/I2 or vendor-realm error is easy to miss: also raise it as a metric or ops alert.
- `updatePushAudience` (`handler/users.go`) writes `client_org_id` and `all_client_sites` by the same rule as the request
  path, and the refresh fingerprint includes `all_client_sites` as well.
- "Staff" in the access table means `admin`, `supervisor` or `hr`. Test 4 covers the `client-readonly` narrowing of the
  last row for both API and push.
- Step 0 (b) and (d) accounts in a dedicated realm are out of reach of a V admin's `/users` (own realm only): use that
  realm's admin or the console, then delete their `push_users` rows.
- Disabling a whole realm also locks out the vendor's accounts there: do it after the sites are deactivated and the
  tablets have synced and been revoked.

Where PR 5 differs from the text above, or settles what it left open:

- A change to a bound account that has **no** `sites` attribute is refused (400 `client_sites_mismatch`) unless the request
  names the sites. Writing `by-client` for it would widen an account that currently sees nothing.
- The monthly recap (e-mail and WhatsApp) has **no** employee IDs for any site (owner, 2026-12-08, D-108). Choice B's
  "of a client's sites" was not enough: recipients are plain addresses, so a client can receive the recap of a site that
  has no client company.
- The `client_org` attribute and mapper are added to every realm, not only V; the API honours the binding rules in V.
- Client users can be created only through the API until PR 6: the web form has no `client_org`, so saving a
  `client-readonly` user of V there answers `client_org_required`.

TAQ-26, 27, 28 and 31 build on `client_org_id` and `Scope`. TAQ-30 and 33 are not covered here: a guard still has one
`site_id` (`middleware/device.go` `ResolveGuard` requires it to match the tablet).

## 8. Owner choices

Answered by the owner on 2026-12-08: **A(1), B(2), C(2), D(1), E(1), F(1), G(1), H(2), I(2)** (B, C, H and I stated by the
owner; the rest take the recommendation).

* B(2): employee ID numbers are hidden from client users, enforced on the server. Sending guard names and records to a
  third party still needs a UU PDP check, which the owner does (runbook §2).
* B, extended by the owner the same day (D-108): no monthly recap carries employee IDs, with or without a client company.
* I(2): every `client-readonly` user, including existing ones in every realm, must set up OTP at the deploy of PR 5.

| | Question | Options | Recommendation |
|---|---|---|---|
| A | Who administers a dedicated realm? `/users` and `/device-accounts` work only in the caller's own realm, so someone needs an `admin` account **there** to create tablet accounts and users and reset passwords (D-005 says these accounts are vendor staff) | (1) the vendor keeps its own `admin` accounts in each dedicated realm, the client gets `client-readonly`; (2) V admins manage those realms from V (extra PR with its own checks and tests); (3) the client holds an `admin` account in its realm | (1): works today. Check who holds the accounts before go-live; (2) if juggling logins hurts |
| B | What may a client user see? Today: attendance with guard names and employee IDs (API, CSV/XLSX, monthly recap e-mail), patrol routes with QR codes (D-066), incidents and photos | (1) as today; (2) hide employee IDs from client users and drop them from the recap of a client's sites; (3) counts only, no names (guard names also leave in push and e-mail bodies) | (2). Guard personal data going to a third party needs a UU PDP check |
| C | Which vendor roles see every client? | (1) admin only; (2) admin, supervisor, hr, narrowed per person with `sites` | (2) |
| D | A site with any record changes client company, or was assigned wrongly | (1) refuse; a new site for a new client, operator correction for a mistake; (2) move with all history; (3) split visibility by date | (1) |
| E | Client contract ends (legal) | (1) disable its logins, deactivate its sites and the client (§2), hand over proof packs and bundles, keep data per retention; (2) also delete (breaks the append-only chain by design) | (1); legal sets the period |
| F | Pricing per client | (1) no metering in the product; (2) count active sites or guards per client | (1) now; (2) can be derived from this model later |
| G | Guards shared between clients, payroll and overtime (TAQ-30, 33) | (1) guards belong to the vendor: staff may move one between clients' sites, recap stays per site; (2) forbid moves between clients; (3) vendor-wide payroll recap across clients | (1) now, decide (3) in TAQ-33 |
| H | Where do **new** clients live? (changes PRD OQ-6 / FR-AUTH-06) | (1) a realm each, as today; (2) inside V with `client_org` | (2): one place to manage users, no new realm to publish. Existing realms stay |
| I | Second factor for client users (today only staff enrol OTP) | (1) none; (2) required | (2). Through `MFA_ROLES` it applies to every existing `client-readonly` user in every realm at the PR 5 deploy, even with `VENDOR_REALM` empty: tell them first |
