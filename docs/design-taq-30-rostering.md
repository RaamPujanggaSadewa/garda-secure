# TAQ-30 design: a guard on several sites

Goal: a guard can be scheduled at several sites; shifts never overlap; reports split hours per site.
Follows choice G(1) of [design-taq-25-multi-client.md](design-taq-25-multi-client.md) (answered by
the owner 2026-12-08): guards belong to the vendor, staff may place one at several clients' sites, recaps stay per site. No vendor-wide
payroll recap (TAQ-33).

## 1. Data model

- `guards.site_id` keeps its place and becomes the **home site**: it owns the guard (name, role,
  status, PIN, employee ID).
- Migration 020 adds `guard_sites(guard_id, site_id, created_at, ended_at)`, primary key on both IDs:
  the **extra** sites. A guard may work at `home ∪ guard_sites without ended_at`. A row with
  `ended_at` is a site they left (§3).
- `shifts`, `shift_templates` and `attendance_records` already carry their own `site_id`. No column
  and no row of attendance changes.

Only extra sites are stored, so existing guards need no backfill and older code simply ignores the
table.

## 2. No overlapping shifts (migration 019)

Two shifts of one guard overlap when `a.start < b.end AND b.start < a.end`, over **all** sites. Times
are `timestamptz`, so time zones and night shifts need no special case, and a shift may start at the
instant the previous one ends. Travel time between sites is not modelled.

- A trigger on `shifts` enforces it for every writer. It takes a per-guard transaction lock first, so
  two parallel requests cannot both pass. An exclusion constraint was not used: it cannot be added
  while old data already overlaps.
- Existing overlaps stay as they are (runbook query to list them). Editing such a shift must resolve it.
- API: a one-off shift answers `409 shift_overlap`, also when it falls on a day an active template
  will only generate after the 14-day horizon. A template that collides with another active template
  of the guard answers the same. A template occurrence that collides with a one-off shift is skipped
  and counted in `skipped_shifts`: the one-off is the deliberate exception.
- A template day without a shift is never silent: the template list carries `skipped_days` (the web
  warns on the pattern) and the worker logs it. This also covers templates that overlapped before
  the rule.
- The refusal never says **where** the other shift is. An admin limited to some sites can still learn
  **when** a guard is busy elsewhere, by trying times or reading `skipped_days`: that follows from
  refusing overlaps at all. Client users cannot.
- Moving a guard now deactivates their templates and removes their future shifts without attendance
  at the site they leave. Migration 019 does the same once for leftovers of earlier moves, which would
  otherwise block the new roster, and keeps what it removed in `roster_cleanup` (runbook).

## 3. Tablets, PIN, offline, old app versions

- The tablet of site S accepts an active guard whose home is S or who is placed at S: roster,
  guard session, `X-Guard-ID`. A guard has **one PIN** for all sites; the server lockout is per guard.
- The wire format does not change and the roster still carries no site of the guard. **Old tablet apps
  work unchanged**; there is no mobile change.
- A site (placement or former home) cannot be removed while the guard is on a shift there:
  `409 guard_on_duty`, from the clock window before the start until the window after the end, unless
  clocked out.
- Offline: a new placement appears after the next roster sync. A removed one stays usable on an
  offline tablet until it syncs or its roster is too old. The server still takes that guard's
  **clock-in, its selfie, clock-out and SOS** from that tablet, so none of them is lost to a removal.
- Limits: other queued records (patrol, incident, defect, visitor) are refused (`guard_not_allowed`)
  and stay in the outbox until the guard is placed there again, and the server takes them only within
  7 days of their time (`timestamp_out_of_range` after that). A clock-in for a shift that had not
  started at the removal fails for good (`no_shift`): the shift was removed.
- Deactivating a guard refuses everything, **except** SOS and clock-out while they are on a shift
  (TAQ-66, D-110): a home-site admin cannot see shifts elsewhere, so a deactivation must not cut off
  an emergency. Shifts starting more than 24 hours after it do not count, and templates stop generating.

## 4. Isolation: no client sees a guard's work elsewhere

- Records, reports, exports, proof packs and notifications are already filtered by the record's
  `site_id`. A per-guard figure is always computed inside one site.
- Guard records: **visible** to staff who see any of the guard's sites; **changed** (fields, PIN,
  placements) only by an admin who sees the home site. A caller gets `site_ids` limited to their
  `Scope`, and `site_id` and the PIN lock only when the home site is in it. A tablet gets its own
  site as the guard's `site_id`.
- Placements need both sites in the caller's `Scope`: a realm's own staff stay in their realm,
  vendor staff (TAQ-25 PR 4, D-104) may place across realms. The other realm sees the guard narrowed
  to its own sites. Employee IDs are unique only in the realm of the home site. Replacing the set never touches sites the caller cannot see.
- `409 shift_overlap` never says where the other shift is; an admin can infer when (§2). Only admins
  can trigger it.
- Client users in the vendor realm are `client-readonly` and cannot call `/guards`. They see the name
  and employee ID of a guard on their own site's records, as today.

## 5. Evidence

Nothing hashed or signed is touched: no record row, site ID or `chain_record_hash` input changes.
Chains, signed heads, bundles and proof packs verify as before; a migration test proves it.

## 6. Reports

Recap, daily, KPI, scorecard and exports are per site and count only that site's shifts, so a guard's
hours are split by site by construction (tested). A guard who works two sites on one day counts one
guard-day at **each**; TAQ-33 must not add them up as two paid days.

## 7. Rollback

Down scripts drop the trigger and `guard_sites`. Older code ignores placements: it refuses a placed
guard at the extra site's tablet and then flags their shifts there absent, so delete those future
shifts first (runbook §7).

## 8. Build order

1. This design, migration 019, the overlap rule and the move clean-up.
2. Migration 020, placements, tablet acceptance, isolation tests.
3. Web: placements in the guard form, demo mode, texts.
