# TAQ-25 design: client companies inside one vendor

Status: **proposed**, no product code yet. Written against `init` at `f5c5b55`. Paths are under `backend/internal/` unless
they start with another top folder.

Goal (TAQ-25): sites are grouped under client companies; a client user sees only its own sites; vendor staff see all; the
existing Keycloak realms keep working; existing data migrates. Words used here: **vendor** = the security company (one
install), **client** = a customer company (not an OAuth client), **V** = the vendor's Keycloak realm.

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
client_orgs (id uuid PK, name text NOT NULL, home_realm text UNIQUE,  -- NULL = this client lives in V
             active boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now())
UNIQUE (lower(name))
sites.client_org_id      uuid NULL REFERENCES client_orgs(id)
push_users.client_org_id uuid NULL
```

New setting `VENDOR_REALM` (must be listed in `KEYCLOAK_REALMS`). **Empty = today's behaviour**, and the client
management API answers `clients_disabled`.

`sites.keycloak_realm` keeps its meaning, "where this site's tablets and local users live", and never changes. So no
tablet re-registers and no user moves.

Invariants, enforced on every write:

| # | Rule | Why |
|---|---|---|
| I1 | A site of client C is in `C.home_realm`, or in V when that is NULL | client users and tablets can reach it |
| I2 | A dedicated realm (some client's `home_realm`, never V) holds no other client's site | its unbound users see the whole realm |
| I3 | A tablet is assigned only to a site of its own realm | `updateDevice` (`handler/admin.go`) checks only `siteFor`; once vendor staff see across realms, a tablet of client A could be put on a site of client B and download its roster and PIN hashes |
| I4 | `client_org` is set only on a user whose single web role is `client-readonly` | a client never holds a staff role |

### Who sees what

The first matching row wins. A `sites` claim with site IDs can only narrow the result.

| Caller | Sites |
|---|---|
| Tablet | its one site (unchanged) |
| Token has `client_org` | that client's sites **in the caller's realm**; every role except `client-readonly` is dropped from the principal |
| Realm V, `admin` / `supervisor` / `hr` | every site of every realm (owner choice C) |
| Realm V, anyone else | only the sites listed in `sites`; none listed = **nothing** |
| Any other realm | the whole realm (unchanged) |

### Keycloak

Same realms, same roles. One new user attribute `client_org` (admin-edit only) mapped to a claim on `securepatrol-web`,
added by `infra/scripts/keycloak-config.sh` the way `configure_sites` adds `sites`. `/users` sets it, and in V it refuses
a `client-readonly` user without one.

A client user also carries `sites = ["by-client"]`, meaning "all sites of my client" (or real site IDs to narrow). A
`client_org` claim without a `sites` claim grants nothing. This is what makes a rollback safe: code that does not know
`client_org` reads `by-client` as a restriction to no site, while a user with no `sites` claim would see the whole realm.
Both were checked on the current code: no claim → `restricted=false`; `["by-client"]` → `restricted=true`, 0 sites.

Existing installs:

- **One realm holding everything:** set `VENDOR_REALM` to it. First list its `client-readonly` users: they see nothing
  until bound (fail closed, on purpose).
- **One realm per client:** create V for vendor staff; each old realm becomes a client with that `home_realm`. Its users
  and tablets behave as before.

Grouping existing sites is done by an admin in V, on a screen that shows the old `client_id` text as a hint. It is not
backfilled in SQL: merging two spellings wrongly would show one client another's data.

## 3. Evidence stays verifiable

No client or site-grouping field is signed or hashed. Some hashed columns hold actor text such as `realm/username`
(`overridden_by`, `reviewed_by`, `amended_by`); it is written once and this change never rewrites it.

- `chain_record_hash` (migration 011) hashes columns of `attendance_records`, `checkpoint_scans`, `incidents` and
  `incident_amendments`. 017 touches none of them. The genesis value comes from the site ID.
- A signed head is `site|seq|entry_hash|signed_at|key_id` (`signer/payload.go`).
- The bundle manifest carries site ID and time zone (`chainproof/bundle.go`); kept proof packs are keyed
  `proof-packs/<site>/<month>.pdf` (`proofpack/key.go`).

So existing chains, signed heads, downloaded bundles and proof packs verify unchanged. Rules for every build PR: never
change a site ID or a record row, add no `hash_version`. Giving a site that already has chain entries to **another**
client would hand over its history, so the API refuses it (owner choice D); the first assignment from NULL is allowed.

## 4. Rollback

- **Do not restore the pre-deploy dump** (the runbook §7 default for migrations). It drops records written since, and the
  signer then refuses to sign: "SIGNED HEADS LOST FROM THE DATABASE" (D-071).
- The previous image **does not start** on the new schema: golang-migrate returns `no migration found for version 17`
  (checked with v4.20.1 and its stub driver). Before deploying the old tag, run `017_*.down.sql` as the owner role and set
  `schema_migrations.version = 16`. This loses only the grouping.
- Bound client users see nothing on old code (`by-client`). Their push snapshot is stored with `sites = '{}'`, so old code
  sends them nothing either.
- Turning off only `VENDOR_REALM`: first disable any unbound `client-readonly` user in V (made in the Keycloak console,
  or left over from before the switch), who would otherwise see the whole realm again.

PR 6 writes these steps into the runbook and rehearses them.

## 5. Enforcement: everything that can leak

One `Scope` value, built from the principal by the table in §2, replaces every direct realm comparison. `siteFor`,
`visibleSites` and the repository list queries take it. Handlers never read `p.Realm` to decide access.

### API routes (`handler/handler.go` `Register`)

| Routes | Check today | Change |
|---|---|---|
| `/sites/:id` (get, put, activate, deactivate), `/sites/:id/{chain/verify,chain/export,proof-pack,floorplans}`; `/guards/:id`, `/guards/:id/pin`, `POST /guards`; `/shift-templates*`, `/shifts*`; `/attendance/*` web routes; `/patrol/{routes*,live,sessions,sessions/:id,scans/:id/chain}`; `/incidents*` web routes; `/sos`, `/sos/:id/acknowledge`; `/defects*`, `/visitors*` web routes; `/media/url`; `/reports/*`; `/dashboard/summary`; `/notifications/rules*`, `/notifications/log/:id/retry`; `POST /flags/review`; `POST /ws/ticket` | `siteFor`, directly or through `routeFor`, `shiftFor`, `guardFor`, `templateFor`, `ruleFor` | `siteFor` uses `Scope` |
| `GET /sites`, `/sos/active`, `/flags`, `/notifications/log` | `visibleSites` | uses `Scope` |
| `GET /guards` (no `site_id`) | `ListGuardsByRealm` | query by visible site IDs |
| `POST /sites` | realm taken from the token | body takes `client_org_id`; realm by I1 |
| `POST /guards`, `PUT /guards/:id` | `EmployeeIDTaken` per realm | unchanged: staff only, uniqueness stays per realm |
| `/devices`, `/devices/:id`, `/devices/:id/reset` | `device.keycloak_realm == p.Realm` | vendor staff see all realms; I3 on assignment |
| `/users*`, `/device-accounts*` | Keycloak realm of the caller | stays own-realm; `/users` sets `client_org`, enforces I4 |
| `/audit` | rows of the caller's realm, no site column | vendor admin without a `sites` claim reads all realms; refuse a site-limited caller (open item in `PROGRESS.md`) |
| `/sites/:id/chain/exports` | rows where `realm = p.Realm` (`chain_verify.go`) | write the **site's** realm in `auditExport`, list by site; otherwise vendor exports vanish from the client realm's log |
| `/push/*`, `/me` | caller's own data | `/me` also returns the client |
| `/device/*`, tablet `POST`s, `/media` | `deviceSite` | none, given I3 |
| `/notifications/{event-types,channels}`, `/notifications/ops-*`, `/settings/*`, `/backups` | static, or `platform-admin` | preflight requires `PLATFORM_ADMIN_REALMS` when V is set (empty means any realm) |
| `GET /health`, `/ready`, `/metrics` | no tenant data; `/metrics` not proxied | none |

New `/clients` routes: `admin` of V only.

### Realtime, storage, exports, jobs, notifications

| Surface | State | Change / leak if missed |
|---|---|---|
| `GET /ws/patrol` | ticket bound to one site after `siteFor` (`patrol_live_ws.go`); hub keyed by site | none. An open socket is not rechecked after access is removed; it carries only "changed" nudges |
| Photos `sites/<site>/<kind>/<uuid>` | write checks the site prefix (`service/media.go`); read goes through `/media/url` or the record's `siteFor` | no object moves. Incident photo keys may name another **kind**, so a client can be shown a selfie or visitor ID photo of its own site (open item): fix before client logins |
| Pre-signed URLs | bearer links, 15 min | accepted limit |
| Backups bucket | whole-install dumps (`platform-admin`); proof packs by site, read after `siteFor` | none |
| CSV, XLSX, PDF, bundle, proof pack | one site each, after `siteFor`; report queries filter by `site_id`, also per-guard ones (`repository/report.go`, `recap.go`) | keep it that way: a guard who worked at two clients must never be aggregated across sites in a client-visible report |
| Web push (`notification/push.go` `stagePush`) | all subscribers of the **site's realm**, filtered by their `sites` | **highest risk.** Use the §2 predicate: a V client user sees only its client; V staff also get events of other realms (else their SOS pushes are missing). Ships in the same PR as `client_org` |
| E-mail / WhatsApp rules, monthly recap | recipients and content per site | none. Wrong recipient typed by an admin stays a human error |
| SOS escalation, absent, SLA, patrol-not-started, device health, shift generation, retention, proof-pack job, signer | loop per site or per record | none beyond the push predicate |
| Tablet FCM | active tablets of the site | none, given I3 |
| Ops alerts, Grafana, metrics | operator only, all clients | none |
| Web realm picker | `/config.js` publishes every realm and its label before login (`web/docker-entrypoint.d/40-securepatrol-config.sh`) | **anyone can read the client list.** A per-client link with the picker hidden (PR 5, owner choice H) |

## 6. Tests that prove isolation

Backend integration tests (embedded Postgres), seeded with two clients inside V and one client in its own realm, each
with sites and records carrying a unique marker string:

1. **Route matrix.** Enumerate `app.GetRoutes()`; every route must be listed in the test as scoped, own-data, platform or
   public, so a new route fails CI until classified. Call each scoped route as every caller kind with another client's
   IDs: expect 404/403. Lists and exports must not contain another client's marker.
2. **Principal table.** Unit test of §2, including bad claim values, missing `sites`, and a console-made user with
   `client_org` plus `admin`.
3. **Push and mail.** Raise each event at each site; assert the exact recipients in `notification_log`.
4. **Invariants.** I1-I4 refused, including a cross-realm tablet assignment and reassigning a site with records.
5. **Evidence.** Seed at schema 16, save chain tables, signed heads and a bundle; apply 017: tables byte-identical,
   `chain_first_break` empty, the old bundle still verifies, a new export verifies. Repeat after the down script.
6. **Keycloak** (`keycloak-smoke.sh`, `ci-e2e-stack.yml`): the claim is in the token and a user cannot edit it.

For 1 and 3, the PR must show the test failing with the client predicate removed.

## 7. Build order

| PR | Content | Waits for owner choice |
|---|---|---|
| 0 | Close the two open gaps: incident photo kind, `/audit` for site-limited users | none |
| 1 | `Scope` refactor, no behaviour change; route-matrix test | none |
| 2 | Migration 017, `VENDOR_REALM`, `/clients`, site assignment with I1, I2, reassignment refusal; evidence test. No access change | none (D defaults to refuse) |
| 3 | `client_org` claim and role stripping, `/users`, `keycloak-config.sh`, push predicate, I4, DECISIONS entry | none |
| 4 | Vendor staff across realms: sites, devices (I3 in the same PR), push, export log, audit, platform realm default | C |
| 5 | Web: clients screen, site and user pickers, demo mock, i18n, realm picker | B for what client pages show, H for the picker |
| 6 | Runbook (enable, rollback), rehearsal on the Docker stack | none |

TAQ-26, 27, 28 and 31 build on `client_org_id` and `Scope`. TAQ-30 and 33 are not covered here: a guard still has one
`site_id` (`middleware/device.go` `ResolveGuard` requires it to match the tablet).

## 8. Owner choices

None of these is decided here.

| | Question | Options | Recommendation |
|---|---|---|---|
| A | Who holds the `admin` / `supervisor` / `hr` accounts in today's client realms? (D-005 says vendor staff) | (1) leave them; (2) clients get `client-readonly` only; (3) add a "client admin" role who manages own users | (2). Check the accounts before go-live; (3) only when a client asks |
| B | What may a client user see? Today: attendance with guard names and employee IDs, patrol routes with QR codes (D-066), incidents and their photos, reports | (1) as today; (2) hide employee IDs; (3) counts only, no names | (2). Guard personal data going to a third party needs a UU PDP check |
| C | Which vendor roles see every client? | (1) admin only; (2) admin, supervisor, hr, narrowed per person with `sites` | (2) |
| D | A site with records changes client company | (1) refuse, create a new site; (2) move with all history; (3) split visibility by date | (1) |
| E | Client contract ends: data and evidence (legal) | (1) disable logins, hand over proof packs and bundles, keep data per retention; (2) delete (breaks the append-only chain by design) | (1); legal sets the period |
| F | Pricing per client | (1) no metering in the product; (2) count active sites or guards per client | (1) now; (2) can be derived from this model later |
| G | Guards shared between clients, payroll and overtime (TAQ-30, 33) | (1) guards belong to the vendor, recap stays per site; (2) vendor-wide payroll recap across clients | (1) now, decide (2) in TAQ-33 |
| H | Where do **new** clients live? (changes PRD OQ-6 / FR-AUTH-06) | (1) a realm each, as today; (2) inside V with `client_org` | (2): one place to manage users, no realm list to publish. Existing realms stay |
| I | Second factor for client users (today only staff enrol OTP) | (1) none; (2) required | (2) |
