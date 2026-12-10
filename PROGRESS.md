# Progress

Live status board for all agents. **Claim a task before working on it** (see
CLAUDE.md → Coordination protocol). Keep entries short; link commits/PRs.

Agent tag format: `<pc-or-user>/<short-name>` — e.g. `muhamhad-pc1/claude`.

## In progress

| Task | Agent | Since | Notes |
|---|---|---|---|
| TAQ-66: SOS refused for a guard deactivated while on shift | `mikbalt/taq-66-sos` | 2026-12-08 | PR #127 for review (D-110, migration 021); not yet tried on a real tablet. Merge before #128, which moves its migration to 022 |
| TAQ-37 part 2: web-triggered update + /health version | `mikbalt/taq-37-admin` | 2026-12-09 | Owner picked A=2 / B=No / C=Private / D=Yes (D-112 supersedes the closed PR #130's D-111). This PR ships D only: `/health` now reports the real `APP_VERSION` from `cfg.AppVersion`. A=2 (host-agent update) and C=Private (registry-token storage shape) are routed to Architect through the CEO; not in this PR. No migration |
| TAQ-37 Part 2 PR 1 of 6: garda-host-agent skeleton (Go binary, systemd unit, install.sh step) | `mikbalt/taq-37-part2-pr1` | 2026-12-09 | PR #135; D-114 (host-agent architecture); touches `backend/cmd/garda-host-agent/**`, `infra/systemd/**`, `install.sh`, `DECISIONS.md`. No migration |
| TAQ-37 Part 2 PR 5 of 6: web UI (*Settings → System status* Prepare/Apply update + SSE subscriber) (D-119) | `mikbalt/taq-37-part2-pr5-web` | 2026-12-09 | Branch `mikbalt/taq37-part2-pr5-web-update`; web + i18n only, no migration. Adds `canStartUpdate` capability (role + Keycloak `auth_time` ≤ 10 min, hides the button rather than disabling it) and a `SystemUpdatePanel` driving `/system/update/{plan,apply,stream}` (D-118). SSE subscriber uses `fetch` + ReadableStream (bearer auth; `EventSource` cannot attach `Authorization`), closes cleanly on unmount. Demo mock scripts plan → applied so `npm run e2e` exercises it under the production CSP. `lint/typecheck/test/build` green; happy-path e2e green; 403 render path unit-tested |
| TAQ-38: managed-hosting decision options (docs only) | `mikbalt/taq-38-hosting` | 2026-12-08 | PR for review: [design-taq-38-hosting.md](docs/design-taq-38-hosting.md); owner choices open, no DECISIONS entry; no migration |
| TAQ-30: cross-site guard rostering (D-102, D-103; migrations 019, 020) | `mikbalt/taq-30-rostering` | 2026-12-08 | PRs #113, #115, #116 ready for review (review findings fixed; G(1) answered by the owner 2026-12-08). Open: employee IDs are unique only in the home site's realm, so a vendor's cross-realm placement can meet a duplicate; TAQ-33 must not pay two guard-days for two sites on one day; no travel-time gap between sites; offline records of a removed placement other than clock-in, clock-out and SOS stay parked on the tablet |
| TAQ-25: design PR 4 (vendor staff across realms) and PR 5 (client logins) | `mikbalt/taq-25-logins` | 2026-12-08 | Owner choices answered 2026-12-08 (C2, B2, I2, H2, rest as recommended); PR 4 (#117, D-104, merged) and PR 5 (#119, D-108, D-109: no employee IDs in any monthly recap) ready for review, no migrations; PR 6 and 7 not started. Follow-ups for PR 6: client screens and `client_org` in the web user form, tablet dialog offers other realms' sites |
| TAQ-25 PR 6: web client screens + realm-list leak fix (TBD #1 option a) | `mikbalt/taq-25-pr6-web` | 2026-12-09 | PR #134 (D-113; renumbered from D-111 after rebase, see D-112's reference to the closed PR #130); web + i18n only, no migration; `lint/typecheck/test/build` green; follow-ups: manual pass in `dev:demo` + against a real stack before merge |
| TAQ-36: guided onboarding wizard (web) | `mikbalt/taq-36-wizard` | 2026-12-08 | PR open for review (D-101); not yet run against a real stack or tablet; no migration |
| TAQ-28: per-client SLA and compliance scorecard | `mikbalt/taq-28-scorecard` | 2026-12-08 | PR ready for review (D-100, migration 018). Open: response-time definition (median vs average, unverified acks, incidents), who of a client may see SOS figures and set targets, `patrol_not_started` e-mail still says "petugas" |

## Migration numbers

| # | File | Owner | Status |
|---|---|---|---|
| 001 | init_schema | — | pushed |
| 002 | audit_log | — | pushed |
| 003 | v1_core (devices, shift templates, patrol sessions, amendments, notifications, settings, backups) | `muhamhad-pc1/claude` | pushed |
| 004 | be_reliability (outbox, ops alerts, SLA, backups) | `muhamhad-pc1/claude-be-rel` | pushed |
| 005 | be_security (audit append-only, received_at/flags, per-site employee_id) | `muhamhad-pc1/claude-be-sec` | pushed |
| 006 | be_field (guard sessions, signed QR, patrol schedules) | `muhamhad-pc1/claude-be-field` | pushed |
| 007 | be_features (overrides history, route snapshots, floor plans, channels, retention, telemetry, incident GPS) | `muhamhad-pc1/claude-be-features` | pushed |
| 008 | push (subscriptions, preferences, device push tokens, SOS escalations) | `muhamhad-pc1/claude-push` | pushed |
| 009 | site_active (`sites.active`) | `mokhataq/site-deactivation` | pushed |
| 010 | sos_unverified_ack (`sos_alerts.unverified_ack_by/at`) | `muhamhad-pc1/claude-verify` | pushed |
| 011 | record_chain (per-site hash chain, TAQ-17) | `mikbalt/taq-17-chain` | pushed |
| 012 | flag_reviews (TAQ-21) | `mikbalt/guard-fraud` | pushed |
| 013 | signed_heads, keyring, owner/runtime role split (TAQ-56) | `mikbalt/taq-56-signer` | pushed |
| 014 | chain_export (`chain_record_canonical`, chain time index; TAQ-18) | `mikbalt/taq-18-verify` | pushed |
| 015 | export_audit (TAQ-58) | `mokhataq/taq-58` | pushed |
| 016 | role_append_only (TAQ-57) | `mokhataq/taq-57` | pushed |
| 017 | client_orgs (TAQ-25 design PR 2) | `mokhataq/taq-25-clients` | pushed |
| 018 | sla_targets (TAQ-28) | `mikbalt/taq-28-scorecard` | pushed |
| 019 | shift_no_overlap (TAQ-30) | `mikbalt/taq-30-rostering` | pushed |
| 020 | guard_sites (TAQ-30) | `mikbalt/taq-30-rostering` | pushed |
| 021 | guard_deactivated_at (TAQ-66) | `mikbalt/taq-66-sos` | PR #127 |
| 022 | *(next free)* | | |

## Milestones (PRD §11)

| Milestone | Status |
|---|---|
| M1 Infra & Auth | 🟢 backend + config done; full Docker stack smoke-tested 2026-11-23 (TAQ-6, fresh `make env/certs/up` on macOS Docker Desktop, `SERVER_HOST=localhost`) |
| M2 Core Attendance | 🟢 backend + web done |
| M3 Patrol | 🟢 backend + web + mobile: schedules, signed QR, live view on site floor plans (polling, D-014) |
| M4 Incident & Field Reports | 🟢 backend + web + mobile (D-024) |
| M5 Web Dashboard & Reports | 🟢 redesigned (D-022): setup guide, Today dashboard, all pages; verified in demo mode (all roles, desktop + 390 px); ⚠️ not yet exercised against a running stack |
| M6 Notifications & Email | 🟢 backend done (rules, log, retry, SMTP/WhatsApp, monthly recap); needs real SMTP/WA test |
| M7 Hardening & Go-Live | 🟡 audit 2026-10 (docs/audit-2026-10.md): wave 1 merged (backend reliability + security, infra/ops/CI); wave 2 in progress; ⚠️ full stack still never booted — ci-e2e-stack.yml does it on GitHub |

## Backlog (unclaimed)

Planned major upgrades (React 19, Vite 8, Zod 4, Tailwind 4, Flutter, Redis 8, Grafana 13): see [docs/maintenance.md](docs/maintenance.md).

Audit 2026-11-21 (`muhamhad-pc1/claude-verify`; read-only audit by three agents, fixed items are in Done) - open findings, most severe first
- [ ] **web, nit** follow-up of D-092: a site-limited admin still sees the Audit menu item and gets the translated 403 with a retry button; hide it when `/me` says `sites_restricted`.
- [ ] **backend test, low** `TestProofPackPrintedCommandRuns` fails on a machine with `pdftotext` (also on a clean `init`, 2026-12-08): it reads page 3, but the pack had 4 pages.
- [ ] **infra, high** `infra/backup-offsite/offsite.sh:62-70`: `ensure_repo` runs `restic init` whenever the repo is unreadable. With the off-site disk not mounted it silently creates a new repo on the system disk and reports success. Fix: never init during `backup`; fail when `/repo` is not a mountpoint or has no marker. Needs Docker + restic to test.
- [ ] **mobile, low** follow-up of D-065: the tablet says "SOS acknowledged" for an unverified response too, and sends no event time with the acknowledgement. Show "noted, confirm on the web" when the reply has no `acknowledged_at`.
- [ ] **backend, low** deactivating a guard leaves their templates and future shifts (moving one is fixed, D-102).
- [ ] **infra, medium** `infra/docker-compose.app.yml:236`, `.env.example:129`: default `ADMIN_ALLOW_CIDRS` contains `172.16.0.0/12`, which includes the stack's own bridge gateway; traffic relayed by docker-proxy (IPv6 on an IPv4-only bridge) passes the Keycloak admin allow-list. Fix: `deny <SP_DOCKER_SUBNET>` before the allows, or publish on `0.0.0.0:443` only.
- [ ] **backend, low** `handler/shifts.go:255-258`: `updateShift` checks for attendance outside the transaction and treats a DB error as "none". Fix: `AND NOT EXISTS (...)` in the `UPDATE`, 0 rows -> 409.
- [ ] **backend, low** `handler/app.go:96,100`: `POST /sos` passes the per-IP auth-failure limiter and the write limiter before its own exemption; a site behind one NAT IP can get SOS delayed by 429.
- [ ] **backend + web, low** `handler/handler.go:107-110`: the `/devices` group requires `admin`, so the `platform-admin` grant on `POST /devices/:id/reset` (docs/api.md, `web/src/lib/roles.ts`) can never apply. Decide which side is right.
- [ ] **infra, low** `infra/docker-compose.ops.yml:222`: `.env` is bind-mounted as a single file into `backup-offsite`; `sed -i` replaces the inode, so off-site config bundles carry a stale `.env`. Mount the directory.
- [ ] **infra, low** `infra/prometheus/alerts.yml:69-84`: no `absent()` rule for the `sp_offsite_*` series; an off-site backup that never ran never alerts.
- [ ] **infra, low** `.github/workflows/ci-e2e-stack.yml:178-196`: CI never restores an app DB dump or runs `restic restore`.
- [ ] **web, low** `pages/Patrol.tsx:30-35`: a 10 s `refetchInterval` on `['patrol-live']` defeats the 60 s slow poll while the WebSocket is up (D-062). Server load only.
- [ ] **web, low** `pages/settings/LogTab.tsx`, `pages/Audit.tsx`: realm-wide lists format every row in the selected site's time zone.
- [ ] **web, low** `pages/settings/SiteModal.tsx`: no form field for `scan_radius_m` (the value is now kept on save, but can only be set through the API).
Verification
- [x] Smoke-test the full Docker stack (`make up`): done 2026-11-23 (TAQ-6) - logins for every role incl. TOTP enrolment, MinIO via :9443 (pre-signed GET 200), manual + scheduled backup, `restore-db.sh` of both dumps. Not covered: LAN/DNS `SERVER_HOST`, real SMTP/WhatsApp, FCM, off-site restic run
- [ ] Run the `verify` skill tiers 2 and 3 (Go integration tests, Docker stack) on a PC that has Go and Docker; they were not proven where the skill was written
- [ ] Real SMTP + WhatsApp template delivery test — dry run done (TAQ-7, `dryrun_test.go`); the live run needs owner credentials, checklist in `docs/runbook.md` §4

Web
- [ ] HR receives `attendance_review` push but `/attendance?tab=review` is admin/supervisor only — drop HR from the event or give HR a read-only review view
- [ ] Manual UI pass against a running stack (all roles, both languages)
- [x] Promote page-local kits to `components/ui`: Avatar/PersonCell, FilterChips/ChipGroup, Segmented, PeriodStepper, ConfirmDialog, Switch, Stat/StatRow, LiveIndicator, IconTile — done in #41 (DateRangeFilter kept in patrol/kit: coupled to patrol preset logic)
- [ ] `Table`: optional row-click prop (Patrol history uses its own table markup)
- [ ] Attendance "Perlu ditinjau" chip counts only the selected day while the tab counts all days — align or label
- [ ] Device dialog: "set back to pending" action

Infra / Ops
- [ ] Create the Firebase project (Android app `id.co.garda.tablet`), install the service-account file on the server and the 4 `SP_FCM_*` values as GitHub secrets (runbook: Push notifications)
- [x] Rehearse the Keycloak 24→26 DB migration (runbook §2 "Rehearsal on a copy"; run `keycloak-smoke.sh` and a real-authenticator OTP login on production after the real upgrade)
- [ ] Configure the `production` environment secrets and do a first tagged deploy (runbook §7)
- [ ] Let's Encrypt on the real hostname: first `scripts/acme.sh issue` against staging, then production (runbook §6; tooling + renewal tested on Pebble, D-067)
- [x] Load test 2 sites / 10 guards (M7): done 2026-11-23 (TAQ-13), see docs/load-test.md

Mobile (D-024) — open audit items, see docs/audit-2026-10.md
- [ ] First real APK on a tablet: private-CA TLS, camera/QR, kiosk mode (runbook §3)

## Done

| Task | Agent | Date | Ref |
|---|---|---|---|
| TAQ-37 Part 2 PR 7 of 7: compose bind-mount `/srv/garda-agent/{requests,results}` into the API container, pinned shared GID 10100 (`garda-api`) between `backend/Dockerfile`'s `app` user (now `uid 10100`) and the `garda-host-agent` systemd user; `install.sh:install_host_agent` creates `garda-api` + chowns the two shared dirs `garda-host-agent:garda-api` mode **2770** (SGID) so files written by either side inherit the shared group; `in-progress/` stays agent-only. `infra/systemd/garda-host-agent.service` adds `garda-api` to `SupplementaryGroups`. `infra/docker-compose.app.yml` bind-mounts `/srv/garda-agent/requests` (rw) and `/srv/garda-agent/results` (ro) at the paths the handler defaults to. Supersedes design-note §2.1.4 "docker group only" + renames §2.1.6 `api-group` → `garda-api`. D-120. No migration. Resolves Architect TBD on UID/GID coordination. Follow-up: run the owner's local smoke (`make up` → `POST /system/update/plan` → agent picks up the file → SSE forwards the JSONL to EOF) once WSL + Docker Desktop are up on the operator's host | `mikbalt/taq-37-part2-pr7-wire` | 2026-12-10 | #146 (merged dde3f83) |
| TAQ-37 Part 2 PR 4: /system/update/{plan,apply,stream} API with platform-admin+fresh-OTP gate (D-118). Extends `backend/internal/handler/system.go` with three handlers that drop single-field request files under `UPDATE_REQUESTS_DIR` and tail `UPDATE_RESULTS_DIR/<id>.jsonl` for SSE (close on design §2.1.5 terminal states). New `middleware.RequirePlatformAdminFreshOTP` combines platform-admin role + non-empty `PLATFORM_ADMIN_REALMS` + `auth_time` within 10 min; `Principal.AuthTime` reads the Keycloak `auth_time` claim. `main.go` untouched (hot-spot discipline: handler reads config via `h.Cfg`). Resolves Architect TBD #3: `notification.EventOpsUpdateStuck` + EN/ID templates so operators can route Needs_Human through the existing ops-alert channels (agent is the publisher in a follow-up PR). Integration test covers plan + apply happy path with audit-log deltas, 403 on empty realms, 403 on stale/missing OTP, SSE ordering + terminal-state close; `TestRouteMatrix` updated. No migration | `mikbalt/taq-37-part2-pr4-api` | 2026-12-09 | #142 (merged eee4276) |
| TAQ-37 Part 2 PR 2: cosign keyless signing (CD) + fail-closed `verifyImage` in the host-agent. `.github/workflows/cd-deploy.yml` signs api/web/backup-offsite by digest on tag push (OIDC identity `cd-deploy.yml@refs/tags/v*`, Fulcio + Rekor). `backend/cmd/garda-host-agent/verify.go` shells `cosign verify` against a compiled-in identity regexp + `token.actions.githubusercontent.com`; fails closed on empty ref, missing binary (actionable message), bad signature, network error. D-115 (cosign keyless verify); one-line note folded onto D-114 (socket activation + LISTEN_FDS). No migration. Follow-up: PR 4 wires `verifyImage` into the `Verifying` transition before `docker compose up`; `workflow_dispatch` reruns are not signed and need a new tag push | `mikbalt/taq-37-part2-pr2-cosign` | 2026-12-09 | #138 (merged 8627f5b) |
| TAQ-37 Part 2 PR 3: GHCR private-image token flow (resolves TAQ-70). `install.sh --ghcr-token` with interactive /dev/tty prompt and non-interactive fail-closed; token written to `.env` mode 0600. New `backend/cmd/garda-host-agent/token.go`: `TokenSource` interface (future GitHub-App swap stays vendor-side), `EnvFileSource` re-reads `.env` on every call so a rotation needs no agent restart (`StateTokenRotate`), `RegistryClient` shells `docker login --password-stdin`. Fail-closed on missing token, missing docker binary, registry rejection. D-117. No migration. Platform-admin + OTP gate on `POST /system/update/token` lands in PR 4 | `mikbalt/taq-37-part2-pr3` | 2026-12-09 | #139 (merged 8338c77) |
| TAQ-37 Part 2 PR 6: CI migration `up -> down -> up` gate and `*.down.sql` header enforcement (D-116). Headers added to every existing migration 001-021. Companion host-agent / cosign / private-registry decisions (D-114, D-115) and PRs remain open. No migration, no runtime code change | `mikbalt/taq-37-part2-pr6-migration-ci` | 2026-12-09 | #136 (merged 54bb347) |
| TAQ-25: PR 7 enable-rollout rehearsal procedure in [docs/rehearsal-taq-25.md](docs/rehearsal-taq-25.md); docs only, no migration. Owner runs the rehearsal on their Macbook and fills the Outcome column in a follow-up | `mikbalt/taq-25-pr7-rehearsal` | 2026-12-09 | #131 (merged 5960cf3) |
| TAQ-35: one-command installer (`install.sh`) and its CI proof (D-096); no migration. Follow-ups: owner choices (public cert path, licence, support scope, released images) escalated to the CEO. | `mikbalt/taq-35-installer` | 2026-12-08 | #107 (merged ef68a0e) |
| Web: the first SOS arriving on a quiet Graphite page other than Today (`/patrol`) shows open again, as D-106 intends (SosBanner baseline now includes an empty first response); no migration. Follow-up for the Graphite author: at 360 px the open SOS row's guard line overlaps the timer (already so on `init`). | mikbalt/sos-first-open | 2026-12-08 | this PR |
| Web: Graphite brand v1.1 as an example on Today (`/`) and Patrol (`/patrol`) only, scoped by `html.theme-graphite`; compact Today, one SOS block with fold, `ActionStrip`, clear selected filters; no migration (D-106). Follow-ups: owner review; roll out page by page via `GRAPHITE_ROUTES`; tablet restyle is a separate branch. | raam/web-graphite-example | 2026-12-08 | branch `agent/raam/web-graphite-example` |
| Off-site backup image: AGPL `mc` replaced by a two-backend rclone build, licences and source notice in the image, failed mirror no longer reported OK; no migration (D-107). Follow-ups: lawyer review (GPL packages of the Alpine base in all images; offline image bundles); licence texts for the API's and the web bundle's libraries | `mikbalt/mc-licence` | 2026-12-08 | this PR |
| Proprietary licence (`LICENSE`, README, `UNLICENSED` manifest); no migration (D-105). Follow-ups: lawyer review; third-party notices in shipped artefacts; decide whether auditors may run `garda-verify`; remove the committed `backend/garda-verify` binary | `mikbalt/licence` | 2026-12-08 | this PR |
| TAQ-37 part 1: operator status view (platform-admin), `make restore-drill`, full-drill fixes, design for web-triggered update/restore (owner choice open); no migration (D-099). Follow-ups: `offsite.sh` writes check result 0 before any check ran, so `OffsiteCheckFailed` can fire on a new install; public `/health` reports a fixed `1.0.0`; no release published yet | `mokhataq/taq-37-ops-status` | 2026-12-08 | this PR |
| Client companies: access enforcement, client deactivation; no migration (D-098, TAQ-25 design PR 3, stacked on PR 2). Follow-ups: design PR 4 and later wait for owner choices B, C, G, H, I; do not set `VENDOR_REALM` on a realm with client users before PR 5 | `mokhataq/taq-25-clients` | 2026-12-08 | this PR (in review) |
| Client companies: migration 017, `VENDOR_REALM`, `/clients`, grouping of sites, rollback runbook; no access change (D-097, TAQ-25 design PR 2) | `mokhataq/taq-25-clients` | 2026-12-08 | this PR |
| One access `Scope` for web callers (no behaviour change) and a route-matrix test; no migration (D-094, TAQ-25 design PR 1) | `mokhataq/taq-25-build` | 2026-12-08 | this PR |
| Incident photos limited to the `incident` kind on write and read; `/audit` refused to site-limited users; no migration (D-092, TAQ-25 design PR 0) | `mokhataq/taq-25-build` | 2026-12-08 | this PR |
| Web toolchain on Node 24 LTS: `ci-web.yml`, web builder image, `@types/node` (D-091, first upgrade of TAQ-40; React, Vite/Zod/Tailwind, Flutter, Redis, Grafana stay open) | `mikbalt/taq-40-node24` | 2026-12-08 | this PR |
| Mobile dark mode: setup, pending, incident, defect and visitor screens and the setup dialogs on theme tokens (D-090, TAQ-63). Follow-up: clock-in, outbox, SOS alerts and tablet info still use `AppColors`; not yet seen on a device or emulator | `mokhataq/taq-63` | 2026-12-07 | this PR (in review) |
| Unpinned new-key warning printed in the proof-pack PDF and shown on Reports -> Proof pack; no migration (D-089, TAQ-64) | `mikbalt/margate` | 2026-12-07 | this PR |
| Per-record chain hash and check state in the web Evidence block: `GET .../chain` for attendance, scan, incident; no migration (D-086, TAQ-60) | `mikbalt/undine` | 2026-12-07 | #96 (in review) |
| UI revamp (web): design tokens (TAQ-43, #61), IBM Plex fonts (TAQ-44, #77), flat icons (TAQ-45, #79), flat cards (TAQ-46, #83), muted status badges (TAQ-47, #84), Evidence block (TAQ-48, #85), action-first dashboard (TAQ-49, #86), visual pass (#88), glossary and banned-word tests (TAQ-54, #89), dark mode toggle + 360 px (TAQ-59, #90; D-081), copy fixes (TAQ-55, #91) | `mokhataq/*` | 2026-12-02 | see PRs |
| UI revamp (mobile): Buku Jaga theme (TAQ-51, #78; D-083), shared widgets and Lucide icons (TAQ-52, #92; D-084), guard home / patrol / scan-success screens (TAQ-53, #93; D-085) | `mokhataq/*` | 2026-12-02 | see PRs |
| Signer and chain follow-ups: PR A hardening (#80), PR B retention, proof pack, export log page (TAQ-57, #87); no migration | `mokhataq/taq-57` | 2026-12-02 | #80, #87 |
| Tamper-evidence docs and demo: one-page explainer (EN/ID), claims table with evidence, `docs/tamper-evidence/demo/demo.sh` (seed, export, VALID, edit caught, tampered bundle) (TAQ-23) | mokhataq/taq-23 | 2026-11-27 | docs/tamper-evidence/. Stacked on #68 (merge after it). Open: which claims sales may use; strict `--expect-*` demo only from the day after seeding |
| Signed monthly proof-pack PDF per site and month: summaries, chain head, newest signed head, key fingerprint, verification steps on the last page (EN/ID), UNSIGNED TAIL notice; web Reports -> Proof pack; scheduled `proof_packs` job; no migration (D-074, TAQ-20; stacked on #67) | `mokhataq/taq-20` | 2026-11-27 | this PR |
| Backend: per-site hash chain over attendance, scan and incident records, migration 011, `FirstChainBreak` (D-069, TAQ-17; verification endpoint is TAQ-18) | `mikbalt/taq-17-chain` | 2026-11-26 | this PR |
| Time-bound checkpoint QR: `SP2:` payload with a signed window (`QR_WINDOW`, default 30 d), scans judged by event time with 10 min skew, stale scans accepted but flagged `qr_stale`; mobile parses SP2; no migration (D-072, TAQ-19) | `mokhataq/taq-19` | 2026-11-26 | this PR |
| Web: platform-admin-only user no longer calls `GET /sites` (403 on every page, header 'No sites yet'): `viewSites` capability gates the site list, header says 'Install-wide (no sites)'; API unchanged (D-068, TAQ-41) | `mokhataq/taq-41` | 2026-11-23 | this PR |
| Load test 2 sites / 10 guards (TAQ-13, docs/load-test.md, harness infra/loadtest) and manual UI pass, all roles, EN + ID (TAQ-14, docs/ui-pass-2026-11.md); fixed on the way: API /metrics 500 (#58), fresh-install 503 kc_unavailable (#59); open: TAQ-41 | `mikbalt/agent-taq-13-load` | 2026-11-23 | this PR |
| Audit 2026-11-21 fixes: failure counters at 0 for alerts; rollback with RESTORE_FRESH=1 + VERSION pinned early; offline clock-out with unknown attendance_id; site check on device reset; web: site list retry, SOS polling ungated, site edit keeps scan_radius_m, on-duty night shifts, SOS badge polling, push test language | `muhamhad-pc1/claude-verify` | 2026-11-21 | no migration |
| Mobile outbox: priority-0 items (SOS, SOS ack) are independent, so a rejected or waiting SOS no longer blocks other items or a second SOS (the rest stays strict FIFO); a wait beyond 30 min (device clock set back) counts as due; rejected-SOS state is per item; 3 tests | `muhamhad-pc1/claude-verify` | 2026-11-22 | no migration |
| Mobile: an SOS the tablet could not store (outbox insert fails) shows a red "not saved, press again and call" banner instead of "SOS delivered"; test added. Flutter now on this PC (analyze + 90 tests) | `muhamhad-pc1/claude-verify` | 2026-11-22 | no migration |
| Tablet SOS acknowledgement without a verified PIN is only noted (`unverified_ack_by/at`): tablets go quiet, the web alert stays open and keeps escalating (D-065); web SOS list shows who responded; verify journey `sos-unverified-ack`; client-readonly keeps signed QR codes (D-066) | `muhamhad-pc1/claude-verify` | 2026-11-22 | migration 010 |
| SOS delivery gives up atomically with its ops alert (D-064, finding F1); integration test + model updated | `muhamhad-pc1/claude-verify` | 2026-11-21 | no migration |
| Project skills for agents (D-063): `verify` (web demo driver, 5 proven journeys, feature map) and `sos-delivery` (model check of the SOS outbox) | `muhamhad-pc1/claude-verify` | 2026-11-21 | no migration |
| Promote page-local UI kits to components/ui (issue #41): Avatar/PersonCell, FilterChips/ChipGroup, Segmented, PeriodStepper, ConfirmDialog, Switch, Stat/StatRow, LiveIndicator, IconTile; lib/avatar.ts; kit files re-export for compat | `mokhataq/ui-kits` | 2026-11-18 | no migration |
| Device dialog reset to pending (issue #42): `POST /devices/:id/reset`, `resetDevice` capability, confirm dialog, demo mock | `mokhataq/device-reset` | 2026-11-18 | no migration |
| Attendance chip count fix (issue #44): chip now shows total review count (all days) + Table `onRowClick` prop (issue #43) | `mokhataq/attendance-chip-fix` | 2026-11-18 | no migration |
| WebSocket live patrol updates (issue #38): in-process hub, ticket auth, `usePatrolLive`, nginx upgrade location; D-062. Follow-ups: Redis pub/sub for multi-instance; worker-side session closing does not nudge (60 s poll covers it) | `mokhataq/ws-live-patrol` | 2026-11-18 | no migration |
| Site deactivation / soft delete (issue #34): migration 009, activate/deactivate API, SitesTab UI, demo mock; D-060 | `mokhataq/site-deactivation` | 2026-11-17 | migration 009 |
| Checkpoint GPS learned from scans (worker job `checkpoint_positions`), manual lat/lng removed from the route editor; D-059 | `muhamhad-pc1/claude` | 2026-10-20 | no migration |
| Initial scaffold, infra compose split, backend handlers (first pass) | — | 2026-10-07 | 60b3c05…d189988 |
| PRD v3 decisions OQ-7/8/9, CLAUDE.md / PROGRESS.md / DECISIONS.md | `muhamhad-pc1/claude` | 2026-10-07 | 928fb4a |
| Backend v1 core: multi-realm JWT + RBAC, device/guard auth, migration 003, shift templates + generator, attendance rules, patrol sessions + SLA, incidents/amendments, SOS, defects, visitors, media upload, reports + CSV, dashboard, notifications (rules/log/retry, SMTP/WhatsApp), encrypted channel settings, backups, scheduler; unit + integration tests (embedded Postgres) | `muhamhad-pc1/claude` | 2026-10-07 | ace9df5 |
| Infra: Alpine API image with pg_dump, compose fixes (worker command, Keycloak DB/path/proxy, healthchecks), nginx fixes (/api prefix, web:80, /auth, MinIO :9443, 12 MB uploads), two realm files + generator, env examples, Makefile, CI (integration tests, nginx/realm validation) | `muhamhad-pc1/claude` | 2026-10-07 | ace9df5 |
| Web v1: runtime `/config.js`, multi-realm org picker, role-aware nav, site selector, EN/ID i18n, Dashboard + SOS banner, Attendance (+override, review queue), Schedules, Guards (+PIN), Patrol (route editor + QR print, live, sessions), Incidents/SOS/Defects/Visitors, 5 reports + CSV + print, Settings (sites, devices, rules, channels, log, backups) | `muhamhad-pc1/claude` | 2026-10-07 | 7d851f8 |
| Backend: `guard_name` on list rows, `GET /media/url` | `muhamhad-pc1/claude` | 2026-10-07 | 8cfc11a |
| CI/CD fixes: gosec pinned, web Docker image job, mobile CI manual-only, tag/manual deploy from `infra/` with health wait; actionlint clean | `muhamhad-pc1/claude` | 2026-10-08 | c3ffc59 |
| Web UX overhaul (D-022): design system + `web/DESIGN.md`, new shell & navigation, setup guide + welcome flow, Today dashboard, redesigned attendance/roster/guards, patrol/incidents, reports/settings, organisation picker, demo mode, code-split pages; WhatsApp `08…` normalisation (D-023) | `muhamhad-pc1/claude` | 2026-10-09 | this push |
| Docs: `docs/api.md` (API contract), `docs/runbook.md` (install, users, tablets, backups/restore) | `muhamhad-pc1/claude` | 2026-10-07 | ace9df5 |
| Mobile tablet app v1 (D-024): setup + device sign-in/approval, offline PIN lock screen, home, clock in/out (selfie+GPS), QR + manual patrol with live SLA, incidents/defects/visitors, SOS (hold 2 s, priority outbox, never parked), offline outbox with retry/backoff + outbox screen, EN/ID; 22 tests + golden screenshots; backend `GET /device/status`, `GET /device/sos` | `muhamhad-pc1/claude` | 2026-10-12 | this commit; MOB-1, MOB-10 fixed |
| Hardening wave 1 — backend reliability: transactional notification outbox, SOS lane, Postgres claim, SMTP timeouts, job isolation, SLA coverage, backups (Keycloak DB, TZ, timeout, alerts), ops alerts, metrics, /ready, worker health (D-026..D-030) | `muhamhad-pc1/claude-be-rel` | 2026-10-12 | merge 5c8e2f5 |
| Hardening wave 1 — backend security: Go 1.26 + deps + govulncheck, replay ownership, settings exfil guard, platform-admin, token/azp binding, limits + rate limits, append-only audit + GET /audit, write-once photos + EXIF strip, per-kind photo access, plausibility flags (D-031..D-033) | `muhamhad-pc1/claude-be-sec` | 2026-10-12 | merge e2314d6 |
| Hardening wave 1 — infra/ops/CI: SERVER_HOST + private CA + preflight, healthchecks, nginx (DNS, headers, CSP, rate limits, admin allow-list, :9443), Silo, enforced staff OTP, least privilege, monitoring/alerting, restic off-site backups, deploy/restore scripts, SHA-pinned CI, Trivy, e2e stack job, GHCR CD (D-034) | `muhamhad-pc1/claude-infra` | 2026-10-12 | merge e906804, 05e9cf1 |
| Wave 2 backend — server-verified guard sessions, signed checkpoint QR, patrol schedules + `patrol_not_started` + compliance report (D-036..D-038) | `muhamhad-pc1/claude-be-field` | 2026-10-12 | merge agent/muhamhad-pc1/be-field |
| Wave 2 mobile — hardening MOB-2..MOB-11 (protected sign-out, lock-screen SOS, server time offset, outbox failure handling, encrypted local data, release signing + new app id, bundled CA, site time zone, EXIF strip) + guard-session and signed-QR client; 63 tests (D-039) | `muhamhad-pc1/claude-mobile` | 2026-10-12 | merge d916d4f |
| Wave 2 web — WEB-1..10: deps (0 high), CSP-clean build, realm-wide SOS banner + sound, idle logout, a11y (axe clean), all error codes EN/ID, per-route error boundary, safe URLs, lazy charts, demo guard; UIs for platform-admin settings, ops alerts/log, audit log, plausibility flags; 100 unit + 82 e2e tests (D-040) | `muhamhad-pc1/claude-web` | 2026-10-12 | merge 9feb63b |
| Wave 2 backend — users + device accounts via Keycloak admin API, per-site scoping, realm-wide `GET /sos/active`, `incident_filed`, effective amended values, override history, XLSX/PDF exports + paging, route snapshots, channel registry, floor plans + batched live view, retention + encrypted visitor IDs, tablet telemetry, incident GPS (D-041..D-049) | `muhamhad-pc1/claude-be-features` | 2026-10-12 | ab4c3aa |
| Wave 3 web — Users & access (Keycloak users, roles, site scope, reset password/OTP), tablet accounts + health drawer, setup guide tablet step, scope hint, attendance override history, visitor detail (audited reveal); 135 unit + 97 e2e tests | `muhamhad-pc1/claude-web-people` | 2026-10-13 | merge f5811b7 |
| Wave 3 web — floor plans + checkpoint placement, live patrol on the plan, patrol schedules editor, compliance report + KPI/monthly columns, regenerate QR, Excel/CSV/PDF downloads, amended incidents, incident GPS, `incident_filed`/`patrol_not_started` rules, channel list, paging, `/sos/active`; 156 unit + 119 e2e tests after merge | `muhamhad-pc1/claude-web-patrol` | 2026-10-13 | merge with web-people |
| Monthly recap per guard-day (F13): backend report + totals, CSV/XLSX total row, recap e-mail/WA in site language, web table + totals (D-051) | `muhamhad-pc1/claude-recap-days` | 2026-10-13 | merge recap-days |
| Keycloak 24.0.5 → 26.8.0: hostname v2, management port 9000, bootstrap admin vars, token contract (full scope off, `basic` scope), keycloak-js 26.2.4, `make keycloak-smoke`, `RESTORE_FRESH` rollback, CI stack checks, runbook upgrade procedure (D-052) | `muhamhad-pc1/claude-kc26` | 2026-10-13 | merge keycloak-26 |
| Rebrand SecurePatrol → GARDA: all user-visible names (web, tablet, e-mail/WA, exports, Keycloak display names, alerts, docs, sales guide), app id `id.co.garda.tablet`, single icon source `branding/` + generator, PWA manifest (D-053) | `muhamhad-pc1/claude-rebrand` | 2026-10-14 | merge rebrand-garda |
| Push notifications: Web Push (VAPID) + FCM sender, subscriptions & per-user preferences, Notifications page + service worker, `sos_unacknowledged` reminders, `attendance_review`/`device_pending`/`device_unhealthy`; tablet FCM client with local notifications and push-aware polling (D-054..D-057) | `muhamhad-pc1/claude-push`, `claude-push-mobile` | 2026-10-14 | merges 60141be, ea33a13 |
| Dependabot clean-up: merged minor updates (Go x/crypto + miniredis, npm minor group, Prometheus 3.15, Alpine 3.24), closed majors/obsolete PRs, monthly grouped config without majors; docs/maintenance.md; stabilised push e2e | `muhamhad-pc1/claude` | 2026-10-14 | merge deps-2026-10 |
| CI green on all workflows: excelize CVE fixes, `apk upgrade` in images, full Chromium for e2e, stable axe checks, Keycloak port check; first successful APK build (geolocator_android pinned to 4.6.1 for Flutter 3.24) | `muhamhad-pc1/claude` | 2026-10-14 | 7bbc6bb, 6e617ba |
| Flutter 3.47.7 + AGP 9 / Gradle 9.1 / Kotlin 2.2 (mokhataq), plugins for API 35+, macOS node-exporter mode; CI pins Flutter 3.47.7; installable debug APK artifact on every CI run (D-058) | `mokhataq`, `muhamhad-pc1/claude` | 2026-10-16 | merge merge/mokhataq-2026-10-16 |
| Verification usability (D-075, TAQ-58): the export asks the signer for a fresh head (`SIGNER_URL`, signer outage = honest unsigned tail with reason), bundles run on to the entries that amend their records (exit 8 no longer routine), online check `summary.state` (only `broken` is a failure), append-only `export_audit` (migration 015) and `GET /sites/:id/chain/exports`. Follow-ups: web page for the export audit, alert on `signing != signed`, TAQ-57 hardening | `mokhataq/taq-58` | 2026-11-27 | this PR |
| Warning about an unpinned new signing key in `garda-verify` and the online check (`summary.warning`); verdicts and exit codes unchanged (D-087, TAQ-62; follow-up: proof pack does not show it) | `mikbalt/sprat` | 2026-12-07 | this PR |
| Signer service, `signed_heads` + `keyring` (migration 013), owner/runtime role split, `signer verify`, runbook §10 "Signer service" (D-071, TAQ-56; stacked on #63; offline CLI TAQ-18, anchor delivery TAQ-22; follow-up: Prometheus alert on signer down, separate minimal image) | `mikbalt/taq-56-signer` | 2026-11-26 | this PR |
| Verification endpoint and offline CLI: `GET /sites/:id/chain/verify` + `/chain/export`, `garda-verify` (static binary), bundle format, `internal/chainproof`, migration 014, docs/chain-verification (EN, ID) (D-073, TAQ-18; follow-ups: web UI button, audit-log of exports, TAQ-22 anchor delivery can feed `--anchor`) | `mikbalt/taq-18-verify` | 2026-11-26 | this PR |
| Compact SOS banner: one row per alert, "+N" opens the rest (2 rows on phones, 5 on desktop), tokens only; alert and acknowledge logic unchanged (TAQ-61) | `mikbalt/sprat` | 2026-12-07 | this PR |
| React 19 (web only), recharts 2.15.4, `react` chunk fix (D-093, TAQ-40; follow-ups: Recharts 3, Vite 8, Zod 4, Tailwind 4; browser e2e against the real stack is manual) | `mikbalt/taq-40-react19` | 2026-12-08 | this PR |
| Vite 8 (web build only), build output check in CI (D-095, TAQ-40; follow-ups: Recharts 3, Zod 4, Tailwind 4; browser e2e against the real stack is manual) | `mikbalt/taq-40-vite8` | 2026-12-08 | this PR |
