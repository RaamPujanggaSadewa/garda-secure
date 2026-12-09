# GARDA API v1

Base path: `/api/v1` (behind nginx: `https://<host>/api/v1`). All endpoints need
`Authorization: Bearer <Keycloak access token>` — an **access** token (`typ`
`Bearer`); ID and refresh tokens are rejected with 401. JSON in/out; timestamps
are RFC 3339 (UTC in responses). Errors: `{"error": "...", "code": "machine_code",
"field"?: "input field"}`; 5xx never carry internal details (`code: internal`)
but carry `request_id` (the `X-Request-ID` the API logs with the error) for
support.

Unauthenticated operational endpoints on the API port (outside `/api/v1`):
`GET /health` (DB + Redis; proxied by nginx), `GET /ready` (DB, Redis and
MinIO reachable → 200 `{status: ready, db, redis, minio}`, else 503) and
`GET /metrics` (Prometheus). nginx proxies `/health` and `/ready` (status
only, for uptime checks) but answers 404 for `/metrics`; scrape it on the
internal network. The worker serves `/health` and
`/metrics` on `WORKER_HTTP_ADDR` (default `:9091`).

Roles (Keycloak realm roles): `admin`, `supervisor`, `hr`, `client-readonly`,
`platform-admin` (web, client `securepatrol-web`) and `device` (tablet, client
`securepatrol-tablet`). Roles are bound to the client the token was issued to:
web roles only count in web-client tokens, `device` only in tablet-client
tokens (a person logging in through the tablet client gets no roles).
`platform-admin` is the install-wide operator (channel settings, backups); see
*Administration*. Each client company has its own realm; web users only see
sites of their realm (other realms' resources answer 404).

**Tablet ("field") endpoints** additionally need the device to be approved and
the header `X-Guard-ID: <guard uuid>` (guard who unlocked the tablet with their
PIN), optionally with `X-Guard-Token` (see *Guard verification*). Create endpoints accept an optional client `id` (UUID) and event time; a
repeat with the same `id` by the **same site and guard** returns the stored row
with **200** instead of 201. An `id` that already belongs to another site's,
realm's or guard's record answers **409 `id_conflict`** (the record is not
returned). Event times must be within [now − 7 days, now + 2 min].

**Limits.** JSON bodies ≤ 64 KB (413 `body_too_large`; `POST /media` keeps its
photo limit). Free-text fields have length limits (characters): names 200,
types/categories/ID types 100, locations 300, descriptions 4000, reasons/notes/
purposes 1000, addresses 500, employee IDs/ID numbers/plates 64 — over the limit
answers 400 `field_too_long` with `field`. Rate limits answer **429
`rate_limited`** with `Retry-After` (seconds): writes per web user (default
120/min) and per tablet (600/min), new SOS alerts per tablet (5/min; retries of
a known `id` are never limited), and failed authentications per client IP
(30/min). Limits fail open when Redis is down.

**Plausibility flags.** Attendance records, checkpoint scans, incidents and SOS
alerts carry `flags: []` (never null) and the server receipt time
`received_at`; patrol sessions, defects and visitor logs carry `flags: []`
too. Values: `late_sync` (received > 10 min after the event time),
`clock_ahead` (event time > 30 s ahead of the server), `backdated_on_time`
(on-time clock-in received > 10 min late while the tablet was online after the
claimed time — also sets `needs_review`), `gps_far` (scan GPS farther from the
checkpoint than the site's `scan_radius_m`), `too_fast` (> 3 m/s from the
previous scanned checkpoint), `guard_unverified` (made without a valid guard
token, see below — on a clock-in it also sets `needs_review`; on a clock-out it
is added to the record), `qr_invalid` (scan of a signed QR payload whose
signature does not match the checkpoint's current code: forged, or printed
before *regenerate-qr*), `qr_unsigned` (QR scan without a signed payload:
legacy plain code, or `checkpoint_id` only), `qr_stale` (genuine QR scanned outside its signed time window, or a
windowless `SP1` code, D-072). Flags never reject a record.

**Guard verification (D-035).** When online, the tablet verifies the PIN with
the server: `POST /device/guard-sessions {guard_id, pin}` → `{token,
guard_id, expires_at}`. The token is a compact JWS (HS256) with claims `{sub:
guard_id, dev: device_id, site: site_id, iat, exp}`, valid `GUARD_SESSION_TTL`
(default 12 h). The tablet sends it with every request of that guard as
`X-Guard-Token: <token>` (next to `X-Guard-ID`):

| Header | Result |
|---|---|
| none | guard **unverified** — new records get `guard_unverified` |
| signed by the server for this `X-Guard-ID`, this device and its site | **verified** for a record whose event time is ≤ `exp`, or when the token is still valid now. Expired tokens are accepted up to `GUARD_TOKEN_GRACE` (default 7 days = the offline window) so queued records made before the expiry stay verified; records made after the expiry are unverified (not rejected). Beyond the grace: unverified |
| anything else (bad signature, malformed, other guard/device/site) | **403 `guard_token_invalid`** — resend the same item without the token (it is then stored unverified). `POST /sos` never rejects: a bad token just counts as unverified |

The same check applies to every endpoint taking `X-Guard-ID` (GET too).

Dates in query strings are site-local calendar dates `YYYY-MM-DD`; months `YYYY-MM`.
Reports accept `format=csv` (UTF-8 with BOM, opens in Excel) and `format=xlsx`
(sheet *Report* with a bold frozen header, typed numbers and site-local
date/times; sheet *Info* with title, filters and generation time); the incident
log also `format=pdf`. Any other value: 400 `invalid_format`. Exports never
truncate: above 50 000 rows (CSV/XLSX) or 2 000 rows (PDF) they answer 400
`export_too_large` — narrow the range. Text cells starting with `= + - @` are
prefixed with `'` in CSV/XLSX (formula injection).

**Paged lists.** `GET /incidents`, `/reports/incidents` (JSON), `/sos`,
`/defects`, `/visitors` take `limit` and `offset` (defaults/maxima: incidents
1000/1000, SOS 200/500, defects 500/1000, visitors 1000/1000; out of range: 400
`invalid_limit` / `invalid_offset`) and answer the header `X-Total-Count` (rows
matching the filter) plus `X-Truncated: true` when more rows exist beyond this
page. The body stays a JSON array.

**Site scoping (F4, D-035).** A web user may be limited to some sites of the
realm: Keycloak user attribute `sites` → access-token claim `sites` (list of
site UUIDs). Then every site-scoped endpoint answers 404 for other sites, and
realm-wide lists (`/sites`, `/guards` without `site_id`, `/devices`,
`/notifications/log`, `/sos/active`, `/users`) contain only the allowed sites.
No claim (or an empty one) = the whole realm; a claim whose values are all
invalid allows no site (fail closed). `GET /me` shows `sites` and
`sites_restricted`.

**Client companies (TAQ-25, D-098, D-104).** For web users the first matching row decides
the sites; a `sites` claim with site IDs only narrows. Tablets are unchanged.

| Caller | Sites |
|---|---|
| Token carries a `client_org` claim (any value) | every role but `client-readonly` is dropped. The client's sites in the caller's realm, only when the claim is exactly one existing, active client **and** `sites` is exactly `["by-client"]` (all of them) or a list of site IDs. Anything else: none |
| `admin`, `supervisor`, `hr` of the vendor realm (`VENDOR_REALM`) | every site of every realm, or their `sites` |
| `admin`, `supervisor`, `hr` of any other realm | as above (the whole realm, or their `sites`) |
| Other users of the vendor realm (`VENDOR_REALM`) | only the sites listed in `sites`; none listed: none |
| `client-readonly` of an inactive client's own realm | none |
| `client-readonly` of any other realm | the realm's sites without a client or of the realm's own client |

Web push follows the same table when it is sent, from the stored snapshot, so vendor
staff also get the events of other realms. An event without a site (a tablet waiting for
approval) reaches only those not limited by `sites`.

Where this file says "the caller's realm" or "another realm's site" about sites, guards,
tablets, the export log or the audit log, vendor staff are not limited to their own realm.
`/users` and `/device-accounts` stay in the caller's realm for everyone.

## Identity

| Method | Path | Roles | Notes |
|---|---|---|---|
| GET | `/me` | any | `{subject, username, realm, client_id, roles, sites[], sites_restricted, client_org?, device?}`. `roles`, `sites` and `sites_restricted` are the effective ones (see *Site scoping*); `client_org` only when the claim names one client |

## Tablet bootstrap (role `device`)

| Method | Path | Notes |
|---|---|---|
| POST | `/device/register` | `{name}` → device (`status: pending`) until an admin approves |
| GET | `/device/me` | `{device, site?, config?}` — config = site settings incl. `idle_lock_minutes` |
| GET | `/device/roster` | active device: `{site_id, guards:[{id,name,employee_id,role,pin_hash}], generated_at}` — bcrypt PIN hashes for offline unlock; `pin_hash` is `null` for a guard without a PIN and for a deactivated guard on a shift (TAQ-66) |
| GET | `/device/routes` | active routes of the site (offline cache): `[{id, site_id, name, active, created_at, checkpoints:[{id, name, qr_code, qr_signed, sla_minutes?, order_index, lat?, lng?}]}]` — signed checkpoints have `qr_code: null, qr_signed: true` (the tablet never learns valid payloads; it sends what it scans as `qr_payload`); legacy checkpoints `qr_code: "<text>", qr_signed: false` |
| GET | `/device/shifts` | field: acting guard's shifts −1 day … +7 days |
| GET | `/device/status` | field: `{server_time, config, guard, guard_verified (valid X-Guard-Token now), shift? (running or next), shift_attendance?, open_attendance?, session? (progress of the guard's running patrol; signed checkpoints have qr_code ""), patrols_due}` — call after unlock/restart. `patrols_due`: up to 5 scheduled patrols of the site not started yet, due within the next 24 h or overdue (up to 12 h): `[{route_id, route_name, due_at, grace_until, status: pending\|missed}]`, earliest first |
| GET | `/device/sos` | active device: SOS alerts of the site (any tablet) that are neither acknowledged nor already attended on a tablet (`unverified_ack_at`, D-065), for supervisors on duty |
| POST | `/device/telemetry` | active device, no guard header: health beacon `{app_version, app_build, platform, os_version, outbox_pending, outbox_failed, outbox_paused?, sos_pending, last_sync?, roster_synced_at?, clock_offset_ms, private_ca, pin_failures?, db_key_reset?, errors[] (≤ 10, each ≤ 500 chars), sent_at?}` → **204**; the latest beacon is stored per device (shown in `GET /devices`). At most 1 per minute per device (429 `rate_limited` + `Retry-After`); 400 `too_many_errors`, `invalid_count`, `field_too_long` |
| POST | `/device/guard-sessions` | active device: `{guard_id, pin}` → 200 `{token, guard_id, expires_at}` (`Cache-Control: no-store`). 401 `{code: invalid_pin, attempts_left}`; 423 `{code: pin_locked, retry_after}` (seconds, also `Retry-After`) — 5 consecutive wrong PINs of a guard (counted on the server across tablets, reset on success or when an admin sets a PIN) lock the check for 15 min; the 5th wrong PIN already answers 423; 403 `guard_not_allowed` (unknown/inactive guard or other site); 409 `pin_not_set`; 400 `pin_required`; 429 `rate_limited` (`RATE_LIMIT_GUARD_SESSIONS_PER_MIN` per tablet, default 20). Every attempt is audited with the guard (`resource_type` `device.guard-sessions`, failures/locks with the lock state as `before`) |

| PUT | `/device/push-token` | **pending or active** device, no guard header: `{token: "<FCM registration token>", platform: android\|ios}` → **204**. One token per device, the latest wins (a token registered by another device moves here). 400 `invalid_token` (1–4096 printable ASCII, no spaces), `invalid_platform`; 403 `device_unregistered`, `device_revoked`. The token is cleared when the device is revoked. See *Push notifications* |
| DELETE | `/device/push-token` | same roles → **204**; the tablet gets no more pushes |

Denials: `403 {code: device_unregistered | device_pending | device_revoked | guard_unknown | guard_not_allowed | guard_token_invalid}`, `400 {code: guard_required}`.

## Sites — `GET` web roles, writes `admin`

| Method | Path | Body |
|---|---|---|
| GET | `/sites` | active sites only; admin may add `?include_inactive=true` to also get deactivated ones (`active: false`). A `platform-admin`-only token gets 403 (no sites of its own, D-068); the web does not call it for that user |
| GET | `/sites/:id` | — |
| POST | `/sites` | `{name, client_id?, address?, timezone (IANA, default Asia/Jakarta), config_json?, client_org_id?}`. The new site belongs to the client company whose own realm the caller is in (else none); only an unrestricted admin of the vendor realm may name another (see *Client companies*), anyone else gets 403 `vendor_admin_required` / 409 `clients_disabled`. The site is created in the caller's realm, or in the named client's: its own realm, else the vendor realm (400 `client_realm_unknown` when that realm is no longer configured) |
| PUT | `/sites/:id` | as POST without `client_org_id` (ignored: it never changes or clears the client); 409 `site_inactive` on a deactivated site |
| PUT | `/sites/:id/client` | unrestricted vendor admin: `{client_org_id: uuid\|null}` (the key is required, 400 `client_org_id_required`) → site. 400 `unknown_client`; 409 `client_realm_mismatch` (the client's sites live in another realm); 409 `site_client_locked` when the site already has a client and any record references it |
| PATCH | `/sites/:id/deactivate` | admin; soft delete (history is kept; the site leaves lists, selectors and background jobs) → site; 409 `site_has_future_shifts` / `site_has_active_devices` |
| PATCH | `/sites/:id/activate` | admin; reactivates → site |
| GET | `/sites/:id/floorplans` | web roles: `[{id, site_id, name, object_key, content_type, width, height (px, as displayed), size_bytes, created_by?, created_at, url (pre-signed, 15 min)}]` |
| POST | `/sites/:id/floorplans` | admin, multipart `file` (JPEG/PNG/WebP ≤ 10 MB) + `name` → 201 floor plan; metadata stripped, stored write-once as `sites/<site>/floorplan/<uuid>.<ext>`; ≤ 20 per site (409 `too_many_floorplans`); 400 `name_required`, `file_required`, `file_too_large`, `invalid_file_type`, `invalid_image` |
| DELETE | `/sites/:id/floorplans/:floorplanId` | admin → 204; 409 `floorplan_in_use` while a checkpoint of the site's routes is placed on it |
| GET | `/sites/:id/chain/verify?from=&to=&pin=` | `admin, supervisor, client-readonly` (TAQ-18, D-073). Checks the site's record chain and signed heads for a date range (`from`, `to` = `YYYY-MM-DD` in the site's time zone, `to` inclusive, ≤ 93 days; 400 `range_required`, `invalid_time`, `range_too_long`). `pin` (repeatable, 64 hex) = signer key fingerprints you hold out of band; without one the server's own keyring vouches for itself, so `valid` is `null` (never `true`) and `trust` is `"unverified_trust"`; with a pin `trust` is `"pinned"` and `valid_pinned` says the pinned check passed. Always 200 with the result: `{valid, valid_pinned, summary: {state: valid_pinned\|unverified_trust\|unsigned_tail\|unverified_records\|no_entries\|broken, tone: ok\|notice\|broken, message, warning?: unpinned_new_key, warning_message?} (UI: show `summary.state`; only `broken` is a failure; D-075. `warning` is set when the keyring has a new_epoch key not among the `pin`s: it changes no other field, show `warning_message` with the state; D-087), status: valid\|broken\|unsigned\|stale\|unsigned_tail\|unverified_records\|no_entries\|range_mismatch\|bundle_invalid (the raw verifier status), `valid` is `true` only for a pinned pass, `false` only for `broken`, otherwise `null`, first_break?: {seq, kind, id, reason, class: chain\|record\|head\|bundle}, site_id, from, to, trust, checked: {entries, heads, from_seq, to_seq, anchor_seq, newest_head_seq, records_not_checked}}`. No record content. The check starts at the newest signed head before the range (`anchor_seq`) and ends at the first signed head after it, so its cost is the distance between heads, not the site's history. Bounded: ≤ 20 000 entries and 15 s, else 400 `verify_too_large` ("export the bundle and use garda-verify"); 429 `verify_busy` when two checks already run, or when the same user already has one running or started 6 in the last minute (separate slots from the export). 404 for another realm's site |
| GET | `/sites/:id/chain/export?from=&to=` | `admin, supervisor`. The export bundle (zip, `application/zip`, header `X-Bundle-SHA256`, `X-Bundle-Signing` = signed\|reused\|unreachable\|refused\|not_configured) for `garda-verify`. The server first asks the signer for a fresh head (D-075; `SIGNER_URL`), so the bundle ends on a signed head; if the signer does not answer or refuses the bundle is still made and `manifest.json` says why (`signing`, `signing_reason`). The bundle runs on to cover the entries that amend its records. Writes one `export_audit` row (no row, no download: 500 if it cannot be written); same range rules; ≤ 250 000 entries, 60 s and 256 MB (400 `verify_too_large`); own slots and per-user limit as above. Holds the text of the records in the range (attendance, scans, incidents), so not for `client-readonly`. Format: [chain-verification.md](chain-verification.md) |
| GET | `/sites/:id/chain/exports?actor=&kind=&include_system=&limit=&offset=` | `admin, supervisor` (D-075, migration 015). The export audit of the site, newest first (`actor` is `realm/username`; rows before D-104 hold the user name only, and the `actor` filter takes either form): `{rows: [{id, created_at, site_id, actor, kind: bundle\|proof_pack\|scheduled, range_from, range_to, bytes, result: ok\|too_large\|failed, signing, detail}], limit, offset, has_more}`. One row per export (also the stored proof pack read). The monthly job's rows (`kind` scheduled, `actor` system: the final kept copy once per site and month, and failures at most once a day) are left out unless `kind=scheduled` or `include_system=true`; `actor` and `kind` filter (400 `invalid_kind`). Requests turned away with 429 are not exports and are not recorded. `signing_reason` and `detail` are fixed codes, never the signer's own text; no record content. 403 for hr and client-readonly, 404 for another realm's site |
| GET | `/sites/:id/proof-pack?month=YYYY-MM&lang=en\|id` | `admin, supervisor` (as the export). The signed monthly proof pack (D-074): a PDF (`application/pdf`, `Cache-Control: no-store`) with attendance, patrol, incident and flag summaries per day and per guard, the chain head, the newest signed head (seq, signed_at, key_id, signature) and the key fingerprint, and on its last page how to check it with `garda-verify`. `lang` defaults to the site language. The month must have started (the current month is allowed, marked as not over). Header `X-Proofpack-Status`: `signed`, `unsigned_tail`, `failed`, `not_proven`, `no_activity` (a month without records is a valid pack, never "verified"). Header `X-Proofpack-Unpinned-Keys` (also on `stored=true`) is set beside any status when the keyring has a new signing key (D-087): the fingerprints, at most 5 then `+N`; the PDF prints the same warning. Reads the chain like the export (same slots and limits, 429 `verify_busy`, 400 `verify_too_large`); 400 `invalid_month`, `month_in_future`, `invalid_lang`. The figures are read from the database as of the generation time and are not signed (said in the PDF). The chain and the figures are read in one snapshot inside the export's slot and timeout. `&stored=true` returns the copy the scheduler kept, with the status it was kept with in `X-Proofpack-Status` (the final copy is `signed`; the open copy any other status; the open copy downloads as `proof-pack-<site8>-<month>-<lang>.open.pdf`); same per-user limit and slots (429 `verify_busy`); 404 `proof_pack_not_kept`. |

Site rows also carry `client_org_id` (omitted when the site has no client company). `client_id` is free text for display and grants nothing.

## Client companies (TAQ-25)

Only an admin of the **vendor realm** (`VENDOR_REALM`) without a `sites` claim: others 403 `vendor_admin_required`. While `VENDOR_REALM` is empty, or is some client's own realm, every call answers 409 `clients_disabled`.

| Method | Path | Body / notes |
|---|---|---|
| GET | `/clients` | `[{id, name, home_realm?, active, created_at, site_count}]` by name. `home_realm` = the client's own Keycloak realm; absent = the client lives in the vendor realm |
| GET | `/clients/preview?home_realm=` | what creating a client with this realm would group: `{site_count, client_ids: [distinct client_id texts of those sites]}`. Writes nothing. Refuses a realm as `POST /clients` does (400 `client_realm_unknown` / `client_realm_vendor`, 409 `client_realm_taken` / `client_realm_in_use`) |
| POST | `/clients` | `{name, home_realm?}` → 201. With `home_realm`, all of that realm's sites without a client become this client's, in the same transaction. 400 `name_required`, `client_realm_unknown` (not in `KEYCLOAK_REALMS`), `client_realm_vendor`; 409 `client_name_taken`, `client_realm_taken`, `client_realm_in_use` (the realm has sites of another client) |
| PUT | `/clients/:id` | `{name}` → client. The home realm never changes |
| PATCH | `/clients/:id/deactivate` | → client. 409 `client_has_active_sites` until every site of the client is deactivated (D-060), then `client_has_active_devices` / `client_has_future_shifts` while a tablet or shift is still on one of them |
| PATCH | `/clients/:id/activate` | → client. 400 `client_realm_unknown` when its home realm is no longer configured |

While a client is inactive, its client users see nothing and get no push, and its sites cannot be opened again: 409
`client_inactive` on `POST /sites` (for that client), `PATCH /sites/:id/activate`, `PUT /sites/:id/client` (assigning to it),
`PUT /devices/:id` (any status but `revoked`), `POST`/`PUT /shifts`, `POST /shift-templates` and a `PUT` that leaves a
template active. Vendor staff keep reading and exporting the history. The shift generator skips deactivated sites.

`config_json` (defaults): `clock_window_minutes` 15, `late_grace_minutes` 5,
`early_out_grace_minutes` 5, `absent_after_minutes` 30, `idle_lock_minutes` 5,
`language` `"id"|"en"`, `scan_radius_m` 150 (0–5000; 0 disables the `gps_far`
check). Responses always contain the full effective config.

## Guards — read `admin, supervisor, hr`; write `admin`

| Method | Path | Body / notes |
|---|---|---|
| GET | `/guards?site_id=` | without `site_id`: all guards of the realm's sites |
| GET | `/guards/:id` | guard has `has_pin`, `pin_locked_until?` (server PIN check locked), `site_ids` (see *Guards on several sites*) |
| POST | `/guards` | `{name, employee_id?, site_id, role: guard\|supervisor, status: active\|inactive, keycloak_user_id?, site_ids?}` — `employee_id` is unique in the realm of the guard's home site: 409 `employee_id_taken`. `site_ids` = extra sites, saved in the same request (see below) |
| PUT | `/guards/:id` | same (full replace; omitted `site_ids` keeps the extra sites). Changing `site_id` deactivates the guard's templates and removes their future shifts without attendance at the site they leave |
| PUT | `/guards/:id/sites` | admin: `{site_ids}` = the extra sites, see below |
| PUT | `/guards/:id/pin` | `{pin}` 4–6 digits; trivial PINs rejected; clears a PIN lock |

**Guards on several sites (TAQ-30).** A guard works at the home site `site_id` and at extra sites.
`GET /guards`, `GET /guards?site_id=` and `GET /guards/:id` cover every guard who works at a site in
the caller's view. `site_ids` lists only those sites (home first); `site_id` and `pin_locked_until`
are omitted when the home site is outside it. `PUT /guards/:id`, `/pin` and `/sites` need the home
site in view, else 403 `guard_managed_elsewhere`.

`site_ids` on `POST /guards` and `PUT /guards/:id` means the same as on `/sites` and is saved with the
fields or not at all. To move the home and keep the old one, send the old one in `site_ids`: its
shifts and templates stay.

`PUT /guards/:id/sites {"site_ids": [...]}` replaces the extra sites **within the caller's view**;
others are kept and the home site is ignored. Each must be in view (404), a new one active (409
`site_inactive`) and its client open. Errors: 400 `site_ids_required`, `too_many_sites` (max 100).
Removing a site, or moving the home site, deactivates the guard's templates and removes their future
shifts without attendance there; history stays. Removing a site where the guard is on a shift (from
the clock window before its start until the window after its end, without a clock-out) answers
409 `guard_on_duty`.

A tablet of a site the guard was removed from is still accepted, for an active guard, on
`POST /attendance/clock-in`, `/attendance/clock-out`, `/sos` and `/media` with `kind=selfie`: what it
queued offline, and an SOS, are never refused because of the removal. Its other records answer 403
`guard_not_allowed` until the guard is placed there again, and then only within the 7-day limit for
client timestamps. A clock-in for a shift that had not started at the removal answers 400
`no_shift`: that shift was removed.

Tablets of every one of the guard's sites accept them with the same PIN; the roster format is
unchanged. `GET /device/status` shows the tablet's own site as the guard's `site_id`.

### A deactivated guard who is on a shift (TAQ-66)

`POST /sos` and `/attendance/clock-out` still accept a deactivated guard from the tablet of a site
where they are on a shift, either now or at the body's `fired_at` / `clock_out_at`. On a shift means:

- inside a shift's clock window and not clocked out before that time, where the shift starts no
  later than 24 hours after the guard was deactivated, or
- clocked in there within the 24 hours before that time and not clocked out before it.

While that holds now, `GET /device/roster` keeps them listed with `pin_hash: null`, so the lock
screen has their SOS button and no sign-in. Everything else, and both routes outside a shift, answer
403 `guard_not_allowed`.

Templates generate no shifts for a deactivated guard (`generated_shifts` is 0). Editing or deleting
such a template keeps the guard's shifts that start no later than 24 hours after the deactivation
(they become one-off shifts) and removes the later ones, which are not generated again until the
guard is reactivated. Shifts not touched by an edit stay in the schedule.

## Devices — `admin`

| Method | Path | Body |
|---|---|---|
| GET | `/devices` | devices of the realm (site-scoped admins: their sites + unassigned; vendor admins: every realm, and unassigned tablets of other realms only when not limited by `sites`) incl. `health?` (the latest `/device/telemetry` beacon plus `received_at`), `health_at?` and `push_enabled` (the tablet registered an FCM token) |
| PUT | `/devices/:id` | `{name?, site_id, status: pending\|active\|revoked}` — `active` requires `site_id`. The site must be in the tablet's own realm (409 `device_realm_mismatch`; revoking may repeat the tablet's current site, never name another realm's). A changed status or site sends the tablet an FCM `device_status` message; `revoked` then clears its push token |
| POST | `/devices/:id/reset` | `admin` or `platform-admin`. Resets a device back to `pending`: clears `last_seen_at`, `online_since` and `push_token`. Realm-scoped. Idempotent (200 if already pending). 404 if not found or belongs to a different realm → `{device}` |

## Schedules — read `admin, supervisor, hr`; write `admin`

| Method | Path | Body / notes |
|---|---|---|
| GET | `/shift-templates?site_id=` | |
| POST | `/shift-templates` | `{site_id, guard_id, start_time "HH:MM", end_time "HH:MM" (≤ start = next day), weekdays [1=Mon…7=Sun], valid_from "YYYY-MM-DD", valid_until?, active?}` → `{template, generated_shifts, skipped_shifts}`; 409 `shift_overlap` if it collides with another active template of the guard |
| PUT | `/shift-templates/:id` | same minus site_id → regenerates future shifts; same answer and errors as `POST`. Deactivated guard: see *A deactivated guard who is on a shift* |
| DELETE | `/shift-templates/:id` | removes future shifts without attendance, except a deactivated guard's shifts that still count (TAQ-66) |
| GET | `/shifts?site_id=&from=&to=&guard_id=` | max 62 days |
| POST | `/shifts` | one-off `{site_id, guard_id, start_time, end_time}` (RFC 3339); 409 `shift_overlap` |
| PUT | `/shifts/:id` | `{guard_id?, start_time, end_time}` — detaches from template; 409 if attendance exists, 409 `shift_overlap` |
| DELETE | `/shifts/:id` | 409 if attendance exists |

A guard never has two shifts at the same time, over all sites (TAQ-30, migration 019): `[start, end)`
compared as instants, so back-to-back shifts are fine. `shift_overlap` never names the other shift.
A template day that falls on another shift of the guard is not generated (`skipped_shifts`), and
`GET /shift-templates` lists such upcoming dates in `skipped_days`. A one-off shift on a day an
active template generates only later is refused with `shift_overlap` too.

## Attendance

| Method | Path | Roles | Body / notes |
|---|---|---|---|
| GET | `/attendance/daily?site_id=&date=` | web | `{site_id, date, rows:[{shift_id, guard_id, guard_name, employee_id, shift_start, shift_end, attendance_id?, status: present\|late\|absent\|pending, clock_in_at?, clock_out_at?, late_minutes, early_out_minutes, hours_worked, needs_review, override_reason?, selfie_object_key?, flags[]}]}`. No `employee_id` for callers without `admin`, `supervisor` or `hr` |
| GET | `/attendance/review?site_id=` | admin, supervisor | records flagged `needs_review` (offline clock-in after an absent mark, or `backdated_on_time`) |
| POST | `/attendance/:id/review` | admin, supervisor | `{note?}` |
| PUT | `/attendance/shifts/:shiftId/override` | admin | `{status: present\|late\|absent, reason (required), clock_in_at?, clock_out_at?}` — every override also writes a history row (F6) |
| GET | `/attendance/:id/history` | admin, supervisor, hr | `{attendance, overrides:[{id, attendance_id, shift_id?, site_id, before_status? (null = no record before), before_clock_in_at?, before_clock_out_at?, before_reason?, after_status, after_clock_in_at?, after_clock_out_at?, reason, actor, created_at}]}` oldest first |
| GET | `/attendance/:id/chain` | admin, supervisor, hr | chain check of the record, see [Record chain check](#record-chain-check) |
| GET | `/attendance/shifts/:shiftId/history` | admin, supervisor, hr | same, by shift (`{attendance: null, overrides: []}` without a record) |
| POST | `/attendance/clock-in` | field | `{id?, clock_in_at?, selfie_object_key?, gps_lat?, gps_lng?}` → record incl. `received_at`, `flags` — 400 `no_shift`, 409 `already_clocked_in` (another record exists for the shift), `id_conflict`; concurrent retries with the same `id` all get the stored record (one 201, the rest 200) |
| POST | `/attendance/clock-out` | field | `{attendance_id?, clock_out_at?, gps_lat?, gps_lng?}` — 409 `not_clocked_in`, `clock_out_window_closed`. An `attendance_id` the server does not know closes the guard's open record at the site (an offline clock-in that replaced an auto-absent record keeps that record's id) |

## Patrol

| Method | Path | Roles | Body / notes |
|---|---|---|---|
| GET | `/patrol/routes?site_id=&active=true` | admin, supervisor, client | checkpoints `{id, name, qr_code, qr_signed, qr_version, sla_minutes?, order_index, lat?, lng?}` — `qr_code` is the text to print (signed: `SP2:<checkpoint id>:<from>:<to>:<sig>`, a fresh window `[now, now + QR_WINDOW]` on every read, D-072; the stored `SP1:` text is never returned) |
| GET | `/patrol/routes/:id` | same | |
| POST | `/patrol/routes` | admin | `{site_id, name, active?, checkpoints:[{id?, name, qr_code? , sla_minutes? (null = no SLA), order_index, floorplan_id?, plan_x?, plan_y?}]}` — ≤ 500 checkpoints. `lat/lng` are **server-owned** (D-059): submitted values are ignored, an edit keeps the stored ones, and the worker learns them from scans (median of the QR scans with GPS of the last 30 days, once there are ≥ 5 by ≥ 2 guards; manual and `qr_invalid` scans ignored); they enable the `gps_far`/`too_fast` checks for sessions started afterwards. QR: without `qr_code` the server generates a **signed** code (`qr_signed: true`, `qr_version: 1`); a custom `qr_code` is a **legacy** (unsigned) code |
| PUT | `/patrol/routes/:id` | admin | `{name, checkpoints, active?}` — checkpoints may carry a floor-plan position `floorplan_id, plan_x, plan_y` (all three or none; x/y 0..1 from the top-left of the image; the plan must belong to the route's site: 400 `invalid_plan_position`, `unknown_floorplan`; same on POST). Editing a route does not change sessions already started (they keep their snapshot) — a signed checkpoint (same `id`) keeps its code and version whatever `qr_code` is sent; a legacy one keeps the sent code, or becomes signed when `qr_code` is empty. `qr_signed`/`qr_version` in the body are ignored. Deactivating cancels the route's pending scheduled patrols; reactivating plans them again |
| POST | `/patrol/routes/:id/regenerate-qr` | admin | → route. Every checkpoint gets a new signed code (`qr_version` + 1, legacy codes become signed); all previously printed codes of the route then scan as `qr_invalid` — reprint the sheet |
| GET | `/patrol/routes/:id/schedules` | admin, supervisor | `{route_id, schedules:[{id, route_id, weekdays, start_time, end_time?, every_minutes, grace_minutes, active, created_at, updated_at}]}` |
| PUT | `/patrol/routes/:id/schedules` | admin | `{schedules:[{weekdays [1=Mon…7=Sun], start_time "HH:MM", end_time? "HH:MM", every_minutes? (null = one patrol at start_time; 15–720), grace_minutes? (default 15, 0–180, ≤ every_minutes/2), active? (default true)}]}` (≤ 20, replaces the list; `[]` removes the schedule) → `{route_id, schedules, generated_expectations}`. Repeating windows: patrols due at start, start+every, … strictly before end; `end_time` ≤ `start_time` crosses midnight (equal = 24 h); weekdays = the day the window starts; site time zone. Errors 400: `invalid_weekdays`, `invalid_start_time`, `invalid_end_time`, `end_time_required`, `invalid_every`, `invalid_grace`, `grace_too_long`, `too_many_schedules` (with `field`). Future pending patrols are regenerated |
| GET | `/patrol/live?site_id=` | admin, supervisor, client | `[{guard_name, last_scan_at?, progress}]` for running sessions — poll every 10 s, or every 60 s while the live socket below is connected (D-061). `progress.checkpoints[]` carry `floorplan_id?, plan_x?, plan_y?` and `status` (`on_time\|late\|overdue\|pending`) for drawing them on the site floor plan |
| POST | `/ws/ticket` | admin, supervisor, client | `{site_id}` → `{ticket, expires_in: 30}`. Single-use ticket for the live socket; site/realm checked like `/patrol/live` (404 other realm) |
| GET (WebSocket) | `/ws/patrol?ticket=` | ticket | Upgrade only (plain GET → 426 `upgrade_required`). Pushes `{"type":"patrol_changed","site_id"}` when a patrol of that site starts, is scanned (new scans only) or ends; the client then refetches `/patrol/live`. 401 `invalid_ticket`, 503 `ws_site_full` (50 sockets/site). Server pings every 25 s. In-process: single API instance only |
| GET | `/patrol/sessions?site_id=&from=&to=` | admin, supervisor, client | session summaries (same rows as the patrol report) incl. `flagged_scans` (scans with a flag other than `qr_unsigned`), session `flags`, `expectation_id`, `due_at`, `late_start` |
| GET | `/patrol/sessions/:id` | web or field | progress (against the route **as it was when the session started** — F9 snapshot; older sessions use the current route; summaries, reports and SLA likewise): `{session, route_name, checkpoints:[{…checkpoint, scanned_at?, method?, scan_flags?, due_at?, status: on_time\|late\|overdue\|missed\|pending}], total, scanned, completion_pct, next_index?}` — for tablets signed checkpoints have `qr_code: ""` |
| GET | `/patrol/scans/:id/chain` | admin, supervisor, client-readonly (no tablets) | chain check of one checkpoint scan, see [Record chain check](#record-chain-check) |
| POST | `/patrol/sessions` | field | `{id?, route_id, started_at?}` → session incl. `flags` (`guard_unverified`). Satisfies a scheduled patrol of the route by `started_at` (see *Patrol schedules*) |
| POST | `/patrol/sessions/:id/scans` | field | `{id?, qr_payload? \| qr_code? \| checkpoint_id?, method: qr\|manual, photo_object_key? (required for manual), scanned_at?, gps_lat?, gps_lng?}` → scan incl. `flags`. `qr_payload` = the raw scanned text: a signed `SP2:<id>:<from>:<to>:<sig>` (or the older `SP1:<id>:<sig>`) names the checkpoint (400 `unknown_checkpoint` if not on the session's route) and is verified against its current version and window — a mismatch (also a tampered window) is **accepted** but flagged `qr_invalid`; a genuine code whose window (±10 min) does not contain `scanned_at`, or that is received more than 24 h (+10 min) after the window ended, or a windowless `SP1`, is **accepted** but flagged `qr_stale` (offline scans made inside the window verify when they sync, up to a day after expiry); plain text is matched against legacy codes (`qr_unsigned`). `qr_code` (legacy, still accepted; an `SP1:`/`SP2:` value is treated as `qr_payload`) → `qr_unsigned`; `checkpoint_id` with `method: qr` → `qr_unsigned`. Manual check-ins get no QR flag. Other flags: `gps_far`, `too_fast`, `late_sync`, `clock_ahead`, `guard_unverified` |
| POST | `/patrol/sessions/:id/end` | field | `{ended_at?, abandoned?}` |

## Incidents, SOS, defects, visitors

| Method | Path | Roles | Body / notes |
|---|---|---|---|
| GET | `/incidents?site_id=&from=&to=&type=&severity=&status=&limit=&offset=` | admin, supervisor, client | paged (see *Paged lists*). `type`/`severity` match the **effective** values |
| GET | `/incidents/:id` | same | `{incident, guard_name, amendments[], photos:[{key, url?, uploaded}]}`; `photos` and the PDF leave out stored keys that are not incident photos of the site |
| GET | `/incidents/:id/pdf` | same | printable PDF: effective values with the filed originals of amended fields, GPS, amendment history, photos (scaled; "not available" when not uploaded) |
| GET | `/incidents/:id/chain` | same | chain check of the incident and its amendments, see [Record chain check](#record-chain-check) |
| POST | `/incidents` | field | `{id?, type, severity: low\|medium\|high\|critical, description?, location?, photo_object_keys[≤5], occurred_at?, gps_lat?, gps_lng?}` — `photo_object_keys` must be `incident` photos of the tablet's site (400 `invalid_object_key`). GPS both or none, lat −90..90, lng −180..180 (400 `invalid_gps`). Stages `incident_filed` (every incident) and, for high/critical, `incident_high` |
| PUT | `/incidents/:id/status` | admin, supervisor | `{status: open\|in_progress\|resolved}` |
| POST | `/incidents/:id/amendments` | admin, supervisor | `{changes:{type?,severity?,description?,location?}, reason}` — original stays immutable |
| GET | `/sos?site_id=&unack_only=true&limit=&offset=` | admin, supervisor | paged |
| GET | `/sos/active` | admin, supervisor | unacknowledged SOS of **every** site the caller may see (realm, narrowed by site scoping), newest first, ≤ 100 rows (`X-Total-Count`, `X-Truncated`): `[{id, site_id, site_name, guard_id, guard_name, fired_at, received_at, gps_lat?, gps_lng?}]` — for the banner on every page; poll it |
| POST | `/sos` | field | `{id?, fired_at?, gps_lat?, gps_lng?}` — retry with same `id` until 2xx; new alerts are rate limited per tablet (429 `rate_limited`, retries of a known `id` never are). The alert and its notification deliveries are stored in one transaction (a 2xx means the notifications are queued); a replay re-creates deliveries that are missing (e.g. a recipient added since), within 24 h |
| POST | `/sos/:id/acknowledge` | admin, supervisor, or field guard with role supervisor | Web, or a tablet with a verified `X-Guard-Token`: sets `acknowledged_by/at`. Tablet without a verified token (D-065): **200**, sets only `unverified_ack_by` (guard name) and `unverified_ack_at`; the site's tablets are told (`sos_ack`) and stop listing the alert, but it stays unacknowledged: `/sos/active`, `unack_only`, the dashboard count and the `sos_unacknowledged` reminders go on until a verified or web acknowledgement. In practice that is the web: the tablet app offers Acknowledge only for alerts in `GET /device/sos`. The request has no event time, so a tablet acknowledgement queued offline and synced after the guard token expired is unverified too. The first acknowledgement of each kind is kept |
| GET | `/defects?site_id=&status=&limit=&offset=` | admin, supervisor | paged |
| POST | `/defects` | field | `{id?, defect_type, location?, description?, photo_object_key?, reported_at?}` |
| PUT | `/defects/:id/status` | admin, supervisor | `{status}` |
| GET | `/visitors?site_id=&from=&to=&limit=&offset=` | admin, supervisor | paged; `id_number` **masked** (`3201********0001`) |
| GET | `/visitors/:id` | admin, supervisor | `{visitor (full id_number), photos:[{key, url?, uploaded}]}` |
| POST | `/visitors` | field | `{id?, visitor_name, id_type?, id_number?, plate?, host_name?, entry_at?, purpose?, photo_object_key?}` — `id_number` is stored encrypted (AES-GCM); responses to tablets show it masked |
| POST | `/visitors/:id/exit` | field | `{exit_at?}` |

## Record chain check

`GET /attendance/:id/chain`, `/patrol/scans/:id/chain`, `/incidents/:id/chain` (D-086). Roles and site scope are those of viewing the
record (another realm or a site you may not see: 404). No record content is returned. `Cache-Control: no-store`.
Limited per user (one running, 30 a minute) and in all (4 at a time): 429 `verify_busy`. One 10 s deadline: 400 `verify_too_large`.

```
{state, trust, checked_at, record: Check, amendments: Check[]}  // amendments: incidents only, else []
Check = {kind: attendance|scan|incident|incident_amendment, record_id, state, reason?,
         seq?, entry_hash?, chained_at?, origin?: live|backfill,
         entries?,                                              // chain entries naming the record; > 1 = changed since first chained
         signed_seq?, signed_at?}                               // only when state is signed
```

`seq` and the following fields are absent when there is no entry.

`trust`: `pinned` when the server has `CHAIN_KEY_PINS` (signer key fingerprints in its configuration, outside the database), else
`unverified_trust`: the keyring in the database vouches for itself, so `signed` only means "signed by a key the database names".

`state` (top level: the worst of the record and its amendments, `mismatch` > `no_entry` > `not_checked` > `unsigned` > `signed`):

| state | meaning | reason |
|---|---|---|
| `signed` | the record matches its newest entry, which a signed head covers with a signature that verifies | |
| `unsigned` | matches, no signed head at or after the entry | `overdue` when chained more than 26 h ago |
| `mismatch` | the record, the chain or a signature disagree | `record_changed`, `entry_changed`, `chain_broken`, `signed_head_mismatch`, `signature_invalid` |
| `no_entry` | no chain entry names the record | |
| `not_checked` | could not be decided; never a success | `no_signer_key` (empty keyring), `key_untrusted` (a head's key is not reached from a pin, or is older than a new epoch that is not pinned, or a configured pin is not a trusted key in the keyring), `too_far` (over 20 000 links to walk in the request) |

**This is the server checking its own data; it is not independent proof** (use the proof pack or `garda-verify` with your own key
fingerprint). It checks the record, its newest entry, the entry before it and the links up to the first signed head at or after it (else
the chain's end); that no entry after it is missing, that the chain's end holds, and that the newest signed head still matches the chain.
It does **not** walk the whole chain, so it does not see damage further back, a deleted amendment, or a rollback of entries that no head
ever signed when the chain's end is moved back with them: `/sites/:id/chain/verify` and `garda-verify` check more. The signer is not
contacted.

## Media (tablet)

`POST /media` multipart: `file` (JPEG/PNG/WebP ≤ 10 MB), `kind`
(`selfie|checkpoint|incident|defect|visitor`), `id?` (UUID). Returns
`{object_key, content_type, size, sha256}`. Keys are deterministic:
`sites/<site_id>/<kind>/<id>.<ext>` — a tablet can reference
`sites/<site>/<kind>/<id>.jpg` in a record **before** uploading (offline) as long
as it later uploads a JPEG with the same `id`. Readers show `uploaded: false` until then.

The server strips metadata before storing (EXIF incl. GPS, XMP, IPTC, comments;
PNG text chunks; WebP EXIF/XMP) — JPEG orientation is kept; `size`/`sha256`
describe the stored (stripped) file. Photos are **write-once evidence**: an
identical re-upload of the same `id` (same stripped size and SHA-256) answers
**200** with the same body (safe retry); any other upload to an existing key
answers **409 `media_exists`** — tablets should treat it as "already uploaded"
and never retry it. Unreadable images: 400 `invalid_image`.

`GET /media/url?key=` (web roles) → `{key, url?, uploaded}` — pre-signed URL (15 min)
for a photo of a site the caller can read, if the role may see that kind:

| kind | roles |
|---|---|
| `selfie` | admin, supervisor, hr |
| `visitor`, `defect` | admin, supervisor |
| `incident`, `checkpoint` | admin, supervisor, client-readonly |
| `floorplan` | admin, supervisor, hr, client-readonly |

Other roles get 403 `media_forbidden`.

Incident rows (`/incidents`, `/reports/incidents`, detail, dashboard counts)
carry the **effective** values (D-009 amendments: latest amendment per field)
in `type`, `severity`, `description`, `location`, plus `amended` (bool) and,
for fields that differ, `original_type?`, `original_severity?`,
`original_description?`, `original_location?` (the filed values; the stored
original never changes). Also `gps_lat?`, `gps_lng?`.

List rows of `/incidents`, `/sos`, `/defects`, `/visitors` and attendance records
(`/attendance/review`, clock-in, override) include `guard_name`. Incidents,
SOS alerts, scans and attendance records include `flags` (and `received_at`).

## Reports & dashboard

| Method | Path | Roles |
|---|---|---|
| GET | `/dashboard/summary?site_id=` | web — `{shifts_today, attended_today, absent_today, active_patrols, open_incidents, sos_alerts_unacknowledged, open_defects, attendance_pending_review, weekly_attendance:[{date,present,late,absent}], incidents_by_severity}` |
| GET | `/reports/attendance/daily?site_id=&date=` | web — as `/attendance/daily`; no `employee_id` (nor the *Employee ID* column) for client users |
| GET | `/reports/attendance/monthly?site_id=&month=` | web — `{site_id, month, rows, totals, patrol_compliance}`; rows `{guard_id, guard_name, employee_id, scheduled_days, days_present, days_late, days_absent, days_upcoming, early_out_days, scheduled_shifts, present, late, absent, early_out, pending, total_hours, patrol_sessions, patrol_completion_pct}`; `totals` = the same counts summed over the site plus `guards` (patrol completion = session-weighted average); `patrol_compliance` = the site's schedule compliance totals of the month (shape of `/reports/patrol-compliance` `totals`). **Attendance is counted per guard-day** (FR-REP-05): a calendar day in the site's time zone, keyed by the day the shift *starts* (a night shift crossing midnight or the month end counts on its start day, in the month it starts); several shifts of one guard on one day are one day. Day status after overrides: `absent` if any shift is absent, else `late` if any is late, else `present` if a shift is present; a day whose shifts are all still pending (future, ongoing or not yet flagged) is `upcoming`. `early_out_days` = days with at least one early departure (independent of the status). A guard who worked at several sites is counted at each site for the shifts scheduled there. `scheduled_shifts, present, late, absent, early_out, pending` stay per shift (transparency; basis of the guard KPIs). CSV/XLSX columns: *Guard, Employee ID, Scheduled days, Days present, Days late, Days absent, Days upcoming, Early-out days, Hours, Scheduled shifts, Patrols, Patrol completion %*, last row *Total (N guards)*. Callers without `admin`, `supervisor` or `hr` get no `employee_id` and no *Employee ID* column |
| GET | `/reports/patrol/sessions?site_id=&from=&to=` | admin, supervisor, client — `{site_id, rows:[{session_id, route_id, route_name, guard_id, guard_name, started_at, ended_at?, status, total_checkpoints, scanned_count, sla_breaches, flagged_scans, completion_pct, flags, expectation_id (null = not a scheduled patrol), due_at, late_start}]}`; CSV adds *Scheduled for* and *Late start* |
| GET | `/reports/incidents?…same filters as /incidents` | admin, supervisor, client — JSON paged like `/incidents`; CSV/XLSX/PDF (all rows, effective values, columns *Amended*, *Original values*, *GPS*; PDF without the ID column) |
| GET | `/reports/guards/kpi?site_id=&from=&to=` | admin, supervisor, hr — rows `{guard_name, attendance_rate_pct, on_time_rate_pct, patrol_completion_pct, incidents_filed, sla_breaches, scheduled_patrols, schedule_compliance_pct}` — `scheduled_patrols` = scheduled patrols due in the range that the guard's sessions satisfied, `schedule_compliance_pct` = share started within the grace period (null when 0; missed patrols are not attributable to a guard) |
| GET | `/reports/patrol-compliance?site_id=&from=&to=` | admin, supervisor, client — `{site_id, from, to, rows:[{date (site-local, by due time), route_id, route_name, expected, started_on_time, late, missed, pending, compliance_pct}], totals:{expected, started_on_time, late, missed, pending, compliance_pct}}`; `compliance_pct` = on time / (on time + late + missed), null when nothing is decided yet; `expected` excludes cancelled patrols. ≤ 92 days, `format=csv` |
| GET | `/reports/scorecard?site_id=&month=` | web — SLA and compliance scorecard (TAQ-28, D-100) of the **client company of the site** (or of the realm's sites that have none), added up over those sites the caller may see; no guard is named. `{site_id, month, previous_month, client: {id, name}\|null, targets, can_edit_targets, total: {current, previous}, sites: [{site_id, site_name, current, previous}]}`. `current`/`previous` = `{patrol_completion_pct, schedule_compliance_pct, attendance_pct, on_time_pct, sos_response_minutes, patrol_sessions, scheduled_patrols, shifts, sla_breaches, sos_alerts, sos_acknowledged}`; a percentage or time is `null` when there was nothing to measure. Definitions: patrol completion and schedule compliance as in the monthly recap and `/reports/patrol-compliance`; attendance = (present + late) / decided shifts, on time = present / (present + late); `sos_response_minutes` = median from the server receiving an SOS to its verified acknowledgement (unacknowledged alerts, including those with only an unverified acknowledgement, are not in the median: a response target is **not met** while `sos_acknowledged < sos_alerts`, also when the median is `null`). Months are each site's own. Default month: the current one |
| PUT | `/reports/scorecard/targets?site_id=` | `admin` without a `sites` limit (else 403 `targets_need_all_sites`) — replaces the targets of the site's client: `{patrol_completion_pct, schedule_compliance_pct, attendance_pct, on_time_pct, sos_response_minutes}`; omitted or `null` = unset (the default). Percentages 0–100, minutes above 0 and at most 1440, else 400 `target_out_of_range`. → `{site_id, targets}` |

## Administration

Per-realm administration — `admin`:

| Method | Path | Body / notes |
|---|---|---|
| GET | `/notifications/event-types` | `{event_types, channels}` |
| GET | `/notifications/channels` | `[{name, configured}]` — registered delivery channels (`email`, `whatsapp`; validated in code, F10) and whether the install-wide settings configure them |
| GET | `/notifications/rules?site_id=` | |
| POST | `/notifications/rules` | `{site_id, event_type, channel (a registered channel, else 400 invalid_channel), recipient}` — WhatsApp numbers are stored as digits in international format (`08…` → `628…`) |
| PUT | `/notifications/rules/:id` | `{enabled}` |
| DELETE | `/notifications/rules/:id` | |
| GET | `/notifications/log?site_id=&status=queued\|sent\|failed&limit=` | |
| POST | `/notifications/log/:id/retry` | failed deliveries only; queues **one** more attempt |
| GET | `/audit?from=&to=&actor=&resource_type=&resource_id=&limit=&offset=` | audit log of the caller's realm (an unrestricted vendor admin: every realm), newest first → `{rows, limit, offset, has_more}`. 403 `audit_site_limited` for a user limited to some sites (`sites` claim): rows have no site. `from`/`to`: RFC 3339 or `YYYY-MM-DD` (UTC, `to` inclusive); `actor`: username or guard ID; `resource_type`: e.g. `guards`, `patrol` (matches `patrol.routes`, `patrol.sessions`), `attendance.shifts`; `limit` ≤ 500 (default 100) |

| GET | `/flags?site_id=&guard_id=&from=&to=&flag=&reviewed=&limit=&offset=` | `admin`, `supervisor` (TAQ-21). Plausibility flags of attendance, scans, patrol sessions, incidents, SOS, defects and visitors of the caller's visible sites, newest event first, one row per flag → `{rows, limit, offset, has_more}`. `from` and `to` are required (as for `/audit`; at most 92 days apart); `reviewed=true|false`; `limit` ≤ 200 (default 50), `offset` ≤ 5000; `qr_unsigned` is listed only with `flag=qr_unsigned`. 404 for a `site_id` of another realm; 400 `range_required`, `range_too_long`, `invalid_guard_id`, `invalid_reviewed`, `invalid_offset`, `invalid_time` |
| POST | `/flags/review` | `admin`, `supervisor`. `{kind, record_id, flag, note?}` (kind: `attendance`, `scan`, `session`, `incident`, `sos`, `defect`, `visitor`; note ≤ 500 chars) → 200 flag row with `reviewed_by`, `reviewed_at`, `note` and `already_reviewed` (false when this call created the mark, true when the first review was kept). Stored in `flag_reviews`; the record is not modified. 404 when the record does not carry that flag or belongs to another realm; 400 `invalid_flag_kind`, `invalid_record_id` |

Flag rows: `{kind, record_id, flag, site_id, site_name, guard_id, guard_name, event_at, reviewed_by?, reviewed_at?, note?}`.

Audit rows: `{id, user_id, realm, actor, guard_id?, roles[], action ("PUT /api/v1/guards/:id"), method, route, resource_type, resource_id?, params? ({"shiftId": …}), request_id?, summary? (redacted JSON body of staff writes — passwords, tokens, PINs, ID numbers removed), before?, after? (attendance override; guard, site, route, device, shift and template changes), ip, user_agent, status_code, created_at}`. Every POST/PUT/PATCH/DELETE is recorded; the table is append-only.

### Users and tablet accounts — `admin` (F1)

Managed in the caller's realm through the Keycloak Admin REST API (confidential
client `securepatrol-admin-api` per realm). Keycloak unreachable, or the realm
has no admin-client secret: **503 `kc_unavailable`**. Every change is audited
with before/after state (never passwords).

| Method | Path | Body / notes |
|---|---|---|
| GET | `/users?search=&role=&enabled=&first=&max=` | people of the realm (tablet accounts excluded), by username; `max` ≤ 500 (default 100), `X-Total-Count` → `[{id, username, email, first_name, last_name, enabled, roles[], sites[], client_org?, otp_configured, required_actions[], created_at}]` (a client user with every site of its client has `sites: []`; stored as `by-client`). Site-scoped admins only see users limited to (a subset of) their sites |
| GET | `/users/:id` | one user (404 `user_not_found` also for tablet accounts) |
| POST | `/users` | `{username (3–64, a-z 0-9 . _ @ -, not device-/service-account-), email?, first_name?, last_name?, roles[] (≥ 1 of admin, supervisor, hr, client-readonly; platform-admin only by a platform admin), sites[] (site UUIDs of the realm; empty = whole realm; required for site-scoped admins), client_org? (see *Client users* below), send_invite (bool), temporary_password?}` → 201 `{user, invite_sent, invite_error? ("invite_failed": e-mail could not be sent; set a password instead), temporary_password? (only when not invited: the given one or a generated one, shown once)}`. Required actions: `UPDATE_PASSWORD`, plus `CONFIGURE_TOTP` for every web role, `client-readonly` included. Errors: 400 `invalid_username`, `invalid_email`, `email_required` (invite without e-mail), `roles_required`, `invalid_site`, `password_policy`; 403 `role_not_allowed`, `sites_required`; 409 `username_taken`, `email_taken` |
| PUT | `/users/:id` | `{first_name?, last_name?, email?, enabled?, roles?, sites?, client_org?}` (omitted = unchanged; `client_org: ""` unbinds) → user. Disabling ends the sessions. 403 `cannot_modify_self` (removing your own admin/platform-admin role, disabling or re-scoping yourself), `role_not_allowed` (platform-admin users can only be changed by a platform admin) |
| POST | `/users/:id/reset-password` | `{send_email?: bool, temporary_password?}` → `{temporary_password}` (shown once; must be changed at next login) or `{email_sent: true}`; 403 `cannot_modify_self`; 400 `email_required` |
| POST | `/users/:id/reset-otp` | removes the OTP credentials, adds `CONFIGURE_TOTP`, ends the sessions → `{user_id, otp_removed, otp_configured: false}`; 403 `cannot_modify_self` |
| POST | `/users/:id/logout` | ends every session → `{logged_out: true}` |

**Client users (TAQ-25).** `client_org` binds an account to one client company; it then has
that client's sites only. Setting or changing it needs an unrestricted vendor admin
(403 `vendor_admin_required`, 409 `clients_disabled`). In the vendor realm:

* a `client-readonly`-only account must have one (400 `client_org_required`);
* only such an account may have one (400 `client_org_not_allowed`);
* `sites` empty = every site of the client; otherwise each must be a site of that client
  (400 `client_sites_mismatch`; also when a bound account has no sites and the request
  names none);
* 400 `unknown_client`; 409 `client_realm_mismatch` (the client has its own realm),
  `client_inactive`.

A request that only disables an account is never refused by these rules.
| GET | `/device-accounts` | tablet accounts (Keycloak users with only role `device`) → `[{id, username, name, enabled, created_at, device? (the registered tablet using this account, see /devices)}]` |
| POST | `/device-accounts` | `{name}` → 201 `{account, password}` — username `device-<slug of name>`, random 24-character password shown **once** (enter it on the tablet); 409 `username_taken`, 400 `invalid_name` |
| POST | `/device-accounts/:id/reset-password` | → `{account, password}` (shown once); the tablet's sessions end |
| PUT | `/device-accounts/:id` | `{enabled}` → account; disabling ends its sessions (a tablet keeps working offline until it next talks to the server; revoke the device in `/devices` too) |

Install-wide settings, operations alerts and backups — **`platform-admin`**
(if `PLATFORM_ADMIN_REALMS` is set, only platform admins of those realms;
others get 403 `platform_admin_required`):

| Method | Path | Body / notes |
|---|---|---|
| GET | `/notifications/ops-event-types` | `{event_types: [ops_backup_failed, ops_backup_stale, ops_sos_undelivered, ops_job_failing], channels}` |
| GET | `/notifications/ops-rules` | install-wide ops alert recipients `[{id, event_type, channel, recipient, enabled, created_by?, created_at}]` |
| POST | `/notifications/ops-rules` | `{event_type (ops_*), channel: email\|whatsapp, recipient}` → 201 (same recipient rules as site rules); 409 `duplicate` |
| PUT | `/notifications/ops-rules/:id` | `{enabled}` |
| DELETE | `/notifications/ops-rules/:id` | 204 |
| GET | `/notifications/ops-log?status=&limit=` | deliveries of ops alerts (rows without a site) |
| POST | `/notifications/ops-log/:id/retry` | failed ops deliveries only |
| GET | `/settings/channels` | `{smtp:{host,port,user,password,from}, whatsapp:{api_url,token,phone_number_id,template_name,template_lang}}` — secrets masked as `********` |
| PUT | `/settings/channels` | same shape; send `********` to keep a stored secret — only allowed while SMTP host/port/user and WhatsApp `api_url`/`phone_number_id` are unchanged, otherwise 400 `secret_required` (re-enter the password/token). 400 `invalid_smtp_port` (allowed 25, 465, 587, 2525), `invalid_smtp_host`, `smtp_host_not_allowed` (resolves to loopback/private/link-local; allow-list via `SMTP_ALLOWED_PRIVATE_NETS`), `smtp_host_unresolvable`, `whatsapp_url_not_allowed` (must start with a `WHATSAPP_API_URL_ALLOWLIST` prefix, default `https://graph.facebook.com/`), `invalid_phone_number_id` |
| POST | `/settings/channels/test` | `{channel, recipient}` — sends immediately; on failure 502 `{code: delivery_failed, reason}` with `reason` one of `not_configured`, `invalid_recipient`, `destination_not_allowed`, `timeout`, `connection_failed`, `tls_failed`, `auth_failed`, `rejected`, `failed` (details only in the server log) |
| GET | `/backups` | last 60 runs `{id, object_key, size_bytes?, status, trigger, error?, requested_by?, created_at, started_at?, finished_at?, keycloak_object_key?, keycloak_size_bytes?}` — the Keycloak database is dumped into `keycloak_object_key` when `BACKUP_KEYCLOAK_DATABASE_URL` is set |
| POST | `/backups` | queue a manual backup (202); the worker runs it within a minute |
| GET | `/system/status` | what the install runs and how old its backups are (TAQ-37). `{version: {running?: "v1.2.3"}, update: {state: current\|available\|unknown, reason?: unreleased_build\|no_release\|unreachable\|disabled, latest?, checked_at?}, backup: {state: ok\|stale\|failed\|none, last_success_at?, size_bytes?, includes_login_db, last_failure_at?}, offsite: {state: ok\|stale\|failed\|none\|unknown, last_success_at?, check_state: ok\|stale\|failed\|unknown, check_last_success_at?}}`. A missing field is unknown. `running` is absent for builds without a release number; `latest` is the highest `vX.Y.Z` repository tag (asked at most every 6 h; `UPDATE_CHECK_URL=off` disables); `stale` = no success for 26 h (integrity check: 35 days); `failed` = the newest finished run failed |

Event types: `sos`, `sla_missed`, `absent`, `late_clock_in`, `incident_high`
(high/critical incidents), `incident_filed` (every new incident, any severity —
both fire for a high incident when both have rules), `defect_opened`, `monthly_recap` (sent from the 1st at 07:00 site time; if the
worker was down it catches up until the 5th; e-mail gets an HTML table,
WhatsApp a plain-text summary, both per guard-day as in `/reports/attendance/monthly`
with a site total, in the site's language (`id`/`en`), without employee ID numbers (every site, D-109); both include the site's patrol schedule
compliance when it has scheduled patrols; both start with that site's scorecard of the month against
the month before and the client's targets, `/reports/scorecard`, when there is anything to show), `patrol_not_started` (a scheduled
patrol was not started within its grace period — see *Patrol schedules*),
`sos_unacknowledged` (an SOS still unacknowledged `SOS_ESCALATE_AFTER` (3 min)
after it reached the server, repeated every `SOS_ESCALATE_EVERY` (5 min), 3
reminders at most; after a worker outage only the latest due reminder is sent;
placeholders `{guard} {site} {time} {minutes} {escalation} {location}`). `absent` covers shifts up to 3 days back
(older flags found after a worker outage are recorded but not notified after
24 h). `sla_missed` is raised for late scans, for unscanned SLA checkpoints of
a session that ended (also early or auto-abandoned), and for overdue
checkpoints of a running session only when the tablet was online across the
due time or a later scan already arrived — sessions recorded offline are
judged when they sync/end, by event time.

**Ops alerts** are install-wide (no site; managed by `platform-admin`, like
the channel settings): `ops_backup_failed` (a backup run failed),
`ops_backup_stale` (no successful backup for 26 h; daily), `ops_sos_undelivered`
(an SOS delivery gave up after ~30 min of retries, or an SOS fired at a site
with no SOS rule), `ops_job_failing` (a scheduled job failed 5 times in a row;
hourly). Retry schedules: SOS 10 s, 20 s, 30 s, then every 60 s for 30 min;
other events 30 s, 2 min, 10 min, 30 min, then `failed`.

## Push notifications

Browser push (Web Push, RFC 8030/8291/8292 with VAPID) for dashboard users and
Firebase Cloud Messaging (HTTP v1) for tablets. Both are optional (runbook
*Push notifications*). Push deliveries go through the same outbox as e-mail
and WhatsApp (`notification_log`, channels `webpush` — recipient = subscription
id — and `fcm` — recipient = FCM token; SOS lane for `sos`,
`sos_unacknowledged`, `sos_ack`), but they are **not** listed in
`/notifications/log` / `ops-log`, have no rule recipients and are deleted 30
days after they finished. A push service answering 404/410 (FCM:
`UNREGISTERED`) removes the subscription/token; other errors follow the retry
policy. Push never raises `ops_sos_undelivered` (an SOS without e-mail/WhatsApp
rule still does).

Every route below: web roles `admin, supervisor, hr, client-readonly,
platform-admin`; each user manages only their own browsers and preferences.

| Method | Path | Body / notes |
|---|---|---|
| GET | `/push/config` | `{webpush: {enabled, vapid_public_key (base64url, 65-byte P-256 point; "" when off)}, fcm: {enabled}}` |
| POST | `/push/subscriptions` | `{kind: "webpush", endpoint, keys: {p256dh, auth}, label?}` (a browser `PushSubscription`; label ≤ 100 chars, e.g. "Chrome on Windows") → 201 `{id}`; 200 `{id}` when the caller already had this endpoint (keys/label refreshed). An endpoint of another user (same browser profile, new login) moves to the caller (201). 400 `invalid_endpoint` (https, default port, no credentials, host a push service: `fcm.googleapis.com`, `android.googleapis.com`, `*.push.services.mozilla.com`, `*.push.apple.com`, `*.notify.windows.com`, plus `WEBPUSH_ALLOWED_HOSTS`; IP literals rejected), `invalid_keys` (p256dh a P-256 point, auth 16 bytes, base64url), `invalid_kind`, `field_too_long`; 409 `push_disabled`, `too_many_subscriptions` (20 per user) |
| GET | `/push/subscriptions` | own browsers, newest first: `[{id, kind, label, endpoint, created_at, last_success_at, last_failure_at, last_error}]` (keys are never returned) |
| DELETE | `/push/subscriptions/:id` | own only → 204, else 404 |
| GET | `/push/preferences` | `{events: {<event>: bool}, available: [<event>]}` — `available` = push events the caller's roles can receive (catalogue order), `events` = effective value (the user's override, else the default) of each |
| PUT | `/push/preferences` | `{events: {<event>: bool}}` (partial) → same shape as GET; 400 `invalid_event` for an event not in `available` |
| POST | `/push/test` | `{lang?: id\|en}` (optional body) — sends a test push to all of the caller's browsers right away → `{sent, failed}`; gone subscriptions are removed (count as failed). 409 `push_disabled`; 3 per minute per user (429) |

**Push events and audiences** (realm of the site; site-scoped users per D-042
only for their sites; defaults in brackets, users override per event):

| Group | Event | Roles (default) | Deep link `url` | Severity |
|---|---|---|---|---|
| SOS & incidents | `sos` | admin, supervisor (on) | `/incidents?tab=sos` | critical |
| | `sos_unacknowledged` | admin, supervisor (on) | `/incidents?tab=sos` | critical |
| | `incident_high` | admin, supervisor (on); client-readonly (off) | `/incidents?id=<id>` | high |
| | `incident_filed` | admin, supervisor (off) | `/incidents?id=<id>` | normal |
| Patrol | `patrol_not_started` | admin, supervisor (on); client-readonly (off) | `/patrol` | high |
| | `sla_missed` | admin, supervisor (on) | `/patrol` | high |
| Attendance | `absent` | admin, supervisor, hr (on) | `/attendance` | high |
| | `late_clock_in` | admin, supervisor, hr (off) | `/attendance` | normal |
| | `attendance_review` | admin, supervisor (on) | `/attendance?tab=review` | normal |
| Operations | `defect_opened` | admin, supervisor (on) | `/incidents?tab=defects` | normal |
| | `device_pending` | admin (on) | `/settings?tab=devices` | normal |
| | `device_unhealthy` | admin (on) | `/settings?tab=devices` | high |

`attendance_review` (a clock-in landed in the review queue), `device_pending`
(a new tablet registered; realm-wide, no site) and `device_unhealthy` (an
active tablet's beacon shows outbox items unsynced for > 1 h, a clock off by
> 2 min, or no beacon for > 1 h although the tablet was active today in site
time; at most once per tablet every 6 h) are **push only** — not rule events.
Audiences come from a snapshot of each user's realm, roles, `sites` and
`client_org` claims, checked against the current client data when sending,
stored at subscribe time and refreshed on the user's authenticated requests
(at most every 10 min unless they change) and when an admin edits the user
(`PUT /users/:id`; a disabled user loses all subscriptions). Users without an
authenticated request for `PUSH_AUDIENCE_MAX_AGE` (30 days) get no pushes.

**Web push payload** (JSON, end-to-end encrypted, aes128gcm):
`{title, body, url, tag, event, severity: critical|high|normal, site_id}` —
title/body are the event's notification text in the site language (body ≤ 600
chars), `url` an app path, `tag` `<event>-<ref id>` (`sos-<id>` for an SOS and
its reminders, so a reminder replaces the alert). Test push: `event: "test"`,
`url: "/notifications"`. Headers: `TTL` 120 s for `sos`/`sos_unacknowledged`,
else 3600 s; `Urgency: high` for critical, else `normal`.

**Tablet (FCM) messages** are high-priority **data messages** (no
`notification` block), all values strings:
`data = {type, site_id, ref_id, title, body}`; Android `priority: high`,
`ttl` and `collapse_key` per type; iOS `apns-push-type: background`,
`content-available: 1`.

| `type` | Sent to | `ref_id` | TTL |
|---|---|---|---|
| `sos` | the other active tablets of the site (not the one that raised it) | SOS id | 60 s |
| `sos_ack` | the site's active tablets, once, at the first acknowledgement or unverified tablet response (D-065), whichever comes first | SOS id | 5 min |
| `patrol_not_started` | the site's active tablets | expectation id | 15 min |
| `device_status` | that tablet, when its status or site changes (approved, revoked, moved; also while pending) — re-read `/device/me` | device id | 24 h |
| `sync` | the site's active tablets after roster (guards, PINs), routes, QR codes, patrol schedules, shifts/templates or site settings changed — debounced: changes are collected per 30-second window and sent at its end (title/body empty) | "" | 1 h |

## Patrol schedules (D-035)

Routes get schedule windows (`PUT /patrol/routes/:id/schedules`). The worker
materialises the scheduled patrols ("expectations") 48 h ahead (hourly,
idempotent) in the site's time zone; changing the schedule replaces the
pending future ones. Each patrol has `due_at` and `grace_until = due_at +
grace`; status `pending | started | missed | cancelled`.

* **Matching** (by the session's event time `started_at`, also for sessions
  synced later from an offline tablet): a session of the route started in
  `[due_at − grace, grace_until]` satisfies the nearest open patrol → `started`.
  A session started after `grace_until` (and before the next patrol's window
  opens, at most 12 h after `due_at`) satisfies the most recent missed/overdue
  patrol → `started` with `late_start: true`. One session satisfies at most one
  patrol.
* **Not started:** every minute, patrols past `grace_until` without a session
  become `missed` and `patrol_not_started` is staged (transactional outbox,
  site rules; params `route`, `due`, `date`, `grace_until`, `grace`). An offline
  tablet does not suppress it — a session synced later still flips the patrol
  to `started`. Patrols found missed more than 24 h after their grace period
  (worker outage) are recorded without a notification.
* Deactivating a route cancels its pending patrols.
