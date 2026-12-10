/**
 * Demo-mode API: an axios adapter that answers every endpoint in docs/api.md
 * from the in-memory World. Loaded with a dynamic import only when
 * config.demo is on, so it never ships in the normal request path.
 */
import type { AxiosAdapter, AxiosInstance, AxiosResponse, InternalAxiosRequestConfig } from 'axios'
import type {
  ScorecardMetrics,
  ScorecardTargets,
  AuditRow,
  FlagRow,
  CheckpointProgress,
  DailyAttendanceRow,
  GuardKpiRow,
  MonthlyRecapRow,
  PatrolRoute,
  PatrolSession,
  SessionProgress,
  SessionSummary,
  Severity,
} from '../types'
import type { PushSubscriptionRow } from '../types/push'
import { getUserRoles } from '../keycloak'
import { registerDemoScript } from '../api/updateStream'
import { emptyWorld, iso, seedWorld, uid, wib, type World } from './world'
import { demoHealth, demoMe, registerPeopleMocks, visibleSites, visitorReadAudit } from './mockPeople'
import { csvBlob, pdfBlob, xlsxBlob } from './files'
import { aggregateRecap, recapTotals } from '../lib/recap'
import {
  compliance,
  expectations,
  floorplanUrl,
  guardSchedule,
  newId,
  planPositionError,
  scheduleError,
  seedPatrolDemo,
  sessionSchedule,
  signedQR,
  type DemoSchedule,
  type PatrolWorld,
} from './patrolDemo'

const STORE_KEY = 'sp.demo.world'
const MODE_KEY = 'sp.demo.mode'

export type DemoMode = 'sample' | 'empty'

function load(): World {
  try {
    const raw = sessionStorage.getItem(STORE_KEY)
    // Older saved worlds lack newer collections: fill them in.
    if (raw) return { ...emptyWorld(), ...(JSON.parse(raw) as Partial<World>) } as World
  } catch {
    /* fall through */
  }
  return demoMode() === 'empty' ? emptyWorld() : seedWorld()
}

const w: World = load()
/** Floor plans, schedules, signed QR codes and amendments of the sample data (D-037/38/43/48). */
const pw = w as PatrolWorld
if (demoMode() === 'sample') seedPatrolDemo(pw)

function persist() {
  try {
    sessionStorage.setItem(STORE_KEY, JSON.stringify(w))
  } catch {
    /* storage full or blocked — keep in memory */
  }
}

export function demoMode(): DemoMode {
  try {
    return (localStorage.getItem(MODE_KEY) as DemoMode) || 'sample'
  } catch {
    return 'sample'
  }
}

/** Resets the demo data, optionally switching between sample and empty. */
export function resetDemo(mode: DemoMode = demoMode()) {
  try {
    localStorage.setItem(MODE_KEY, mode)
    sessionStorage.removeItem(STORE_KEY)
    localStorage.removeItem('sp.site')
  } catch {
    /* ignore */
  }
  window.location.reload()
}

// ── HTTP helpers ─────────────────────────────────────────────────────────────

class HttpError {
  constructor(public status: number, public code: string, public msg: string, public field?: string) {}
}
/** A page of a paged list: the body is `rows`, `X-Total-Count` is `total`. */
class Paged {
  constructor(public rows: unknown[], public total: number) {}
}
/** A body with an explicit status (e.g. 200 instead of 201 for an idempotent create). */
class WithStatus {
  constructor(public status: number, public data: unknown) {}
}
const notFound = () => new HttpError(404, 'not_found', 'not found')
const bad = (code: string, msg: string) => new HttpError(400, code, msg)

/** Role checks like the API (docs/api.md), using the demo role. */
const hasRole = (...roles: string[]) => getUserRoles().some((r) => roles.includes(r))
function requireRoles(...roles: string[]) {
  if (!hasRole(...roles)) throw new HttpError(403, 'forbidden', 'forbidden')
}
function requirePlatform() {
  if (!hasRole('platform-admin')) throw new HttpError(403, 'platform_admin_required', 'platform-admin role required')
}

type Params = Record<string, string | undefined>
type Body = Record<string, unknown>
type Handler = (p: { params: Params; query: Params; body: Body }) => unknown

const routes: { method: string; re: RegExp; keys: string[]; fn: Handler }[] = []
function on(method: string, path: string, fn: Handler) {
  const keys: string[] = []
  const re = new RegExp('^' + path.replace(/:(\w+)/g, (_, k: string) => (keys.push(k), '([^/]+)')) + '/?$')
  routes.push({ method, re, keys, fn })
}

const now = () => new Date()
const byId = <T extends { id: string }>(list: T[], id?: string) => {
  const v = list.find((x) => x.id === id)
  if (!v) throw notFound()
  return v
}
const siteOf = (q: Params) => byId(w.sites, q.site_id)
const guardName = (id: string) => w.guards.find((g) => g.id === id)?.name ?? '—'

/** [from, to) for site-local dates (WIB in the demo). */
function dayRange(date?: string): [Date, Date] {
  const start = date ? new Date(Date.parse(date + 'T00:00:00+07:00')) : wib(0, 0)
  return [start, new Date(start.getTime() + 86_400_000)]
}
function dateRange(from?: string, to?: string): [Date, Date] {
  return [dayRange(from)[0], dayRange(to)[1]]
}
function monthRange(month?: string): [Date, Date] {
  const m = month ?? new Date(Date.now() + 7 * 3600_000).toISOString().slice(0, 7)
  const [y, mo] = m.split('-').map(Number)
  return [new Date(Date.UTC(y, mo - 1, 1) - 7 * 3600_000), new Date(Date.UTC(y, mo, 1) - 7 * 3600_000)]
}
const inRange = (t: string | undefined, [a, b]: [Date, Date]) => !!t && Date.parse(t) >= a.getTime() && Date.parse(t) < b.getTime()

// ── Domain computations (ports of the backend logic) ─────────────────────────

function progress(s: PatrolSession): SessionProgress {
  const route = byId(w.routes, s.route_id)
  const scans = w.scans.filter((x) => x.session_id === s.id)
  const ended = s.status !== 'in_progress'
  let anchor = Date.parse(s.started_at)
  let scanned = 0
  let next: number | undefined
  const checkpoints: CheckpointProgress[] = route.checkpoints.map((cp, i) => {
    const sc = scans.filter((x) => x.checkpoint_id === cp.id).sort((a, b) => a.scanned_at.localeCompare(b.scanned_at))[0]
    const due = cp.sla_minutes ? anchor + cp.sla_minutes * 60_000 : undefined
    const out: CheckpointProgress = { ...cp, due_at: due ? new Date(due).toISOString() : undefined, status: 'pending' }
    if (sc) {
      scanned++
      out.scan_id = sc.id
      out.scanned_at = sc.scanned_at
      out.method = sc.method
      out.scanned_by = sc.guard_id
      out.scan_flags = sc.flags?.length ? sc.flags : undefined
      out.status = due && Date.parse(sc.scanned_at) > due ? 'late' : 'on_time'
      anchor = Date.parse(sc.scanned_at)
    } else {
      out.status = ended ? 'missed' : due && Date.now() > due ? 'overdue' : 'pending'
      if (next === undefined && !ended) next = i
      if (due) anchor = due
    }
    return out
  })
  const total = route.checkpoints.length
  return {
    session: s, route_name: route.name, checkpoints, total, scanned,
    completion_pct: total ? Math.round((scanned / total) * 1000) / 10 : 0, next_index: next,
  }
}

function summary(s: PatrolSession): SessionSummary {
  const p = progress(s)
  return {
    session_id: s.id, route_id: s.route_id, route_name: p.route_name, guard_id: s.guard_id, guard_name: guardName(s.guard_id),
    started_at: s.started_at, ended_at: s.ended_at, status: s.status, total_checkpoints: p.total, scanned_count: p.scanned,
    sla_breaches: p.checkpoints.filter((c) => c.status === 'late' || c.status === 'overdue').length, completion_pct: p.completion_pct,
    flagged_scans: w.scans.filter((x) => x.session_id === s.id && (x.flags?.length ?? 0) > 0).length,
    // D-035: session flags and the scheduled patrol it satisfied.
    flags: (s as { flags?: string[] }).flags ?? [], ...sessionSchedule(pw, s),
  } as SessionSummary
}

// ── Patrol schedules (D-038): see patrolDemo.ts ───────────────────────────────

const schedulesOf = (routeId: string) => (pw.route_schedules ??= {})[routeId] ?? []
const rangeMs = ([a, b]: [Date, Date]): [number, number] => [a.getTime(), b.getTime()]

function dailyRows(siteId: string, range: [Date, Date]): DailyAttendanceRow[] {
  return w.shifts
    .filter((s) => s.site_id === siteId && inRange(s.start_time, range))
    .sort((a, b) => a.start_time.localeCompare(b.start_time))
    .map((s) => {
      const g = w.guards.find((x) => x.id === s.guard_id)
      const a = w.attendance.find((x) => x.shift_id === s.id)
      const hours = a?.clock_in_at && a.clock_out_at ? (Date.parse(a.clock_out_at) - Date.parse(a.clock_in_at)) / 3_600_000 : 0
      return {
        shift_id: s.id, guard_id: s.guard_id, guard_name: g?.name ?? '—',
        // As the API: client users get no employee ID (the key is left out, so exports have no column).
        ...(hasRole('admin', 'supervisor', 'hr') && { employee_id: g?.employee_id }),
        shift_start: s.start_time, shift_end: s.end_time, attendance_id: a?.id, status: a?.status ?? 'pending',
        clock_in_at: a?.clock_in_at, clock_out_at: a?.clock_out_at, late_minutes: a?.late_minutes ?? 0,
        early_out_minutes: a?.early_out_minutes ?? 0, hours_worked: Math.round(hours * 10) / 10,
        needs_review: a?.needs_review ?? false, override_reason: a?.override_reason, selfie_object_key: a?.selfie_object_key,
        flags: a?.flags ?? [],
      }
    })
}

/** Monthly recap per guard-day in the site's time zone (FR-REP-05, see lib/recap). */
function monthly(siteId: string, range: [Date, Date]): MonthlyRecapRow[] {
  const daily = dailyRows(siteId, range)
  const tz = w.sites.find((s) => s.id === siteId)?.timezone ?? 'Asia/Jakarta'
  const counts = aggregateRecap(
    daily.map((r) => ({ guard_id: r.guard_id, start: r.shift_start, status: r.status, early_out: r.early_out_minutes > 0, hours: r.hours_worked })),
    tz,
  )
  const rows = new Map<string, MonthlyRecapRow>()
  for (const r of daily) {
    if (!rows.has(r.guard_id)) rows.set(r.guard_id, { guard_id: r.guard_id, guard_name: r.guard_name, ...('employee_id' in r && { employee_id: r.employee_id }), ...counts.get(r.guard_id)! })
  }
  for (const s of w.sessions.filter((x) => x.site_id === siteId && inRange(x.started_at, range))) {
    const m = rows.get(s.guard_id)
    if (!m) continue
    const p = progress(s)
    m.patrol_completion_pct = Math.round(((m.patrol_completion_pct * m.patrol_sessions + p.completion_pct) / (m.patrol_sessions + 1)) * 10) / 10
    m.patrol_sessions++
  }
  return [...rows.values()].sort((a, b) => a.guard_name.localeCompare(b.guard_name))
}

// ── Routes ───────────────────────────────────────────────────────────────────

on('GET', '/me', () => demoMe(w.sites))

// Sites
on('GET', '/sites', ({ query }) => visibleSites(w.sites).filter((s) => s.active !== false || (query.include_inactive === 'true' && hasRole('admin'))))
on('GET', '/sites/:id', ({ params }) => byId(w.sites, params.id))
on('POST', '/sites', ({ body }) => {
  if (!String(body.name ?? '').trim()) throw bad('name_required', 'name is required')
  const s = { id: uid(), keycloak_realm: 'demo', active: true, created_at: iso(now()), timezone: 'Asia/Jakarta', ...body } as World['sites'][0]
  w.sites.push(s)
  return s
})
on('PUT', '/sites/:id', ({ params, body }) => {
  const s = byId(w.sites, params.id)
  if (s.active === false) throw new HttpError(409, 'site_inactive', 'site is deactivated')
  return Object.assign(s, body)
})
on('PATCH', '/sites/:id/deactivate', ({ params }) => {
  const s = byId(w.sites, params.id)
  if (w.shifts.some((x) => x.site_id === s.id && Date.parse(x.start_time) > Date.now())) throw new HttpError(409, 'site_has_future_shifts', 'upcoming shifts exist')
  if (w.devices.some((d) => d.site_id === s.id && d.status === 'active')) throw new HttpError(409, 'site_has_active_devices', 'active tablets exist')
  s.active = false
  return s
})
on('PATCH', '/sites/:id/activate', ({ params }) => Object.assign(byId(w.sites, params.id), { active: true }))

// Client companies: the demo is a vendor install with the feature enabled.
on('GET', '/clients', () => w.clients ?? [])
on('POST', '/clients', ({ body }) => {
  const name = String(body.name ?? '').trim()
  if (!name) throw bad('name_required', 'name is required')
  if (w.clients?.some((c) => c.name.toLowerCase() === name.toLowerCase())) throw new HttpError(409, 'client_name_taken', 'a client company with this name already exists')
  const homeRealm = body.home_realm == null ? null : String(body.home_realm).trim() || null
  const c = { id: uid(), name, home_realm: homeRealm, active: true, created_at: iso(now()) }
  ;(w.clients ??= []).push(c)
  return c
})
on('PUT', '/clients/:id', ({ params, body }) => {
  const c = byId((w.clients ??= []), params.id)
  const name = String(body.name ?? '').trim()
  if (!name) throw bad('name_required', 'name is required')
  if (w.clients.some((x) => x.id !== c.id && x.name.toLowerCase() === name.toLowerCase())) throw new HttpError(409, 'client_name_taken', 'a client company with this name already exists')
  c.name = name
  return c
})
on('PATCH', '/clients/:id/deactivate', ({ params }) => {
  const c = byId((w.clients ??= []), params.id)
  const active = w.sites.filter((s) => s.client_org_id === c.id && s.active !== false)
  if (active.length > 0) throw new HttpError(409, 'client_has_active_sites', `${active.length} active location(s) remain`)
  c.active = false
  return c
})
on('PATCH', '/clients/:id/activate', ({ params }) => Object.assign(byId((w.clients ??= []), params.id), { active: true }))

on('PUT', '/sites/:id/client', ({ params, body }) => Object.assign(byId(w.sites, params.id), { client_org_id: body.client_org_id ?? undefined }))

// Guards
/** A guard works at the home site and at the extra ones kept in site_ids (TAQ-30). */
const guardSites = (g: World['guards'][0]) => (g.site_id ? [g.site_id, ...(g.site_ids ?? []).filter((id) => id !== g.site_id)] : [])
const guardView = (g: World['guards'][0]) => ({ ...g, site_ids: guardSites(g) })
function closeRoster(g: World['guards'][0]) {
  const left = (siteId: string) => !guardSites(g).includes(siteId)
  w.templates.filter((t) => t.guard_id === g.id && left(t.site_id)).forEach((t) => (t.active = false))
  w.shifts = w.shifts.filter((s) => !(s.guard_id === g.id && left(s.site_id) && Date.parse(s.start_time) > Date.now() && !w.attendance.some((a) => a.shift_id === s.id)))
}
/** Applies a change of locations; refused while the guard is on a shift at one being left. */
function changeSites(g: World['guards'][0], change: () => void) {
  const before = { ...g, site_ids: [...(g.site_ids ?? [])] }
  change()
  const after = guardSites(g)
  const window = 15 * 60_000
  const onDuty = w.shifts.some(
    (s) =>
      s.guard_id === g.id && guardSites(before).includes(s.site_id) && !after.includes(s.site_id) &&
      Date.parse(s.start_time) - window <= Date.now() && Date.parse(s.end_time) + window > Date.now() &&
      !w.attendance.some((a) => a.shift_id === s.id && a.clock_out_at),
  )
  if (onDuty) {
    Object.assign(g, before)
    throw new HttpError(409, 'guard_on_duty', 'this guard is on a shift at a location being removed')
  }
  closeRoster(g)
}
on('GET', '/guards', ({ query }) => w.guards.filter((g) => !query.site_id || guardSites(g).includes(query.site_id)).map(guardView))
on('GET', '/guards/:id', ({ params }) => guardView(byId(w.guards, params.id)))
on('POST', '/guards', ({ body }) => {
  if (!body.site_id) throw bad('site_id_required', 'site_id is required')
  const g = { id: uid(), has_pin: false, role: 'guard', status: 'active', created_at: iso(now()), updated_at: iso(now()), ...body } as World['guards'][0]
  w.guards.push(g)
  return guardView(g)
})
on('PUT', '/guards/:id', ({ params, body }) => {
  const g = byId(w.guards, params.id)
  changeSites(g, () => {
    // Moving the home site drops it as such; it stays only if site_ids lists it.
    const home = g.site_id
    g.site_ids = (g.site_ids ?? []).filter((id) => id !== home)
    Object.assign(g, body, { updated_at: iso(now()) })
    g.site_ids = (g.site_ids ?? []).filter((id) => id !== g.site_id)
  })
  return guardView(g)
})
on('PUT', '/guards/:id/sites', ({ params, body }) => {
  const g = byId(w.guards, params.id)
  changeSites(g, () => (g.site_ids = (body as { site_ids: string[] }).site_ids.filter((id) => id !== g.site_id)))
  return guardView(g)
})
on('PUT', '/guards/:id/pin', ({ params, body }) => {
  if (!/^\d{4,6}$/.test(String(body.pin ?? ''))) throw bad('invalid_pin', 'PIN must be 4–6 digits')
  if (['1234', '0000', '1111', '123456'].includes(String(body.pin))) throw bad('weak_pin', 'PIN is too easy to guess')
  Object.assign(byId(w.guards, params.id), { has_pin: true, pin_locked_until: undefined })
  return { has_pin: true }
})

// Devices
on('GET', '/devices', () => w.devices.map((d, i) => ({ ...d, ...demoHealth(d, i), push_enabled: d.status === 'active' && i % 2 === 0 })))
on('PUT', '/devices/:id', ({ params, body }) => {
  const d = byId(w.devices, params.id)
  if (body.status === 'active' && !body.site_id) throw bad('site_required', 'assign a site before activating the device')
  return Object.assign(d, body, { updated_at: iso(now()), approved_at: d.approved_at ?? (body.status === 'active' ? iso(now()) : undefined) })
})
on('POST', '/devices/:id/reset', ({ params }) => {
  const d = byId(w.devices, params.id)
  return Object.assign(d, { status: 'pending', last_seen_at: null, push_enabled: false, updated_at: iso(now()) })
})

// Schedules
on('GET', '/shift-templates', ({ query }) =>
  w.templates.filter((t) => t.site_id === query.site_id).map((t) => ({ ...t, skipped_days: skippedDays(t) })),
)
on('POST', '/shift-templates', ({ body }) => {
  const t = { id: uid(), active: true, created_at: iso(now()), updated_at: iso(now()), ...body } as World['templates'][0]
  assertNoClash(t)
  w.templates.push(t)
  return { template: t, ...generate(t) }
})
on('PUT', '/shift-templates/:id', ({ params, body }) => {
  assertNoClash({ ...byId(w.templates, params.id), ...(body as Partial<World['templates'][0]>) })
  const t = Object.assign(byId(w.templates, params.id), body, { updated_at: iso(now()) })
  w.shifts = w.shifts.filter((s) => !(s.template_id === t.id && Date.parse(s.start_time) > Date.now() && !w.attendance.some((a) => a.shift_id === s.id)))
  return { template: t, ...generate(t) }
})
on('DELETE', '/shift-templates/:id', ({ params }) => {
  w.templates = w.templates.filter((t) => t.id !== params.id)
  w.shifts = w.shifts.filter((s) => !(s.template_id === params.id && Date.parse(s.start_time) > Date.now()))
  return null
})
/** The occurrences of a template in the next two weeks (demo sites are WIB). */
function occurrences(t: World['templates'][0]): [Date, Date][] {
  if (!t.active) return []
  const [sh, sm] = t.start_time.split(':').map(Number)
  const [eh, em] = t.end_time.split(':').map(Number)
  const out: [Date, Date][] = []
  for (let day = 0; day <= 14; day++) {
    const start = wib(day, sh, sm)
    if (start.getTime() <= Date.now()) continue
    const wd = ((new Date(start.getTime() + 7 * 3600_000).getUTCDay() + 6) % 7) + 1
    if (!t.weekdays.includes(wd)) continue
    out.push([start, eh * 60 + em <= sh * 60 + sm ? wib(day + 1, eh, em) : wib(day, eh, em)])
  }
  return out
}
const overlaps = (start: number, end: number, from: string, to: string) => start < Date.parse(to) && Date.parse(from) < end
function assertNoClash(t: World['templates'][0]) {
  const mine = occurrences(t)
  const clash = w.templates.some(
    (o) => o.id !== t.id && o.guard_id === t.guard_id && occurrences(o).some(([from, to]) => mine.some(([a, b]) => overlaps(a.getTime(), b.getTime(), iso(from), iso(to)))),
  )
  if (clash) throw new HttpError(409, 'shift_overlap', 'the guard already has a shift at that time')
}
function assertFree(s: { id?: string; guard_id: string; start_time: string; end_time: string }) {
  const busy = w.shifts.some((o) => o.id !== s.id && o.guard_id === s.guard_id && overlaps(Date.parse(s.start_time), Date.parse(s.end_time), o.start_time, o.end_time))
  if (busy) throw new HttpError(409, 'shift_overlap', 'the guard already has a shift at that time')
}
/** Dates a template gets no shift because the guard has another one then. */
function skippedDays(t: World['templates'][0]): string[] {
  return occurrences(t)
    .filter(([start, end]) => !w.shifts.some((s) => s.template_id === t.id && s.start_time === iso(start)) && w.shifts.some((s) => s.template_id !== t.id && s.guard_id === t.guard_id && overlaps(start.getTime(), end.getTime(), s.start_time, s.end_time)))
    .map(([start]) => new Date(start.getTime() + 7 * 3600_000).toISOString().slice(0, 10))
}
function generate(t: World['templates'][0]): { generated_shifts: number; skipped_shifts: number } {
  const res = { generated_shifts: 0, skipped_shifts: 0 }
  for (const [start, end] of occurrences(t)) {
    if (w.shifts.some((s) => s.template_id === t.id && s.start_time === iso(start))) continue
    if (w.shifts.some((s) => s.guard_id === t.guard_id && overlaps(start.getTime(), end.getTime(), s.start_time, s.end_time))) {
      res.skipped_shifts++
      continue
    }
    w.shifts.push({ id: uid(), guard_id: t.guard_id, site_id: t.site_id, template_id: t.id, start_time: iso(start), end_time: iso(end), created_at: iso(now()) })
    res.generated_shifts++
  }
  return res
}
on('GET', '/shifts', ({ query }) =>
  w.shifts
    .filter((s) => s.site_id === query.site_id && inRange(s.start_time, dateRange(query.from, query.to)) && (!query.guard_id || s.guard_id === query.guard_id))
    .sort((a, b) => a.start_time.localeCompare(b.start_time)),
)
on('POST', '/shifts', ({ body }) => {
  const s = { id: uid(), created_at: iso(now()), ...body } as World['shifts'][0]
  assertFree(s)
  w.shifts.push(s)
  return s
})
on('PUT', '/shifts/:id', ({ params, body }) => {
  if (w.attendance.some((a) => a.shift_id === params.id)) throw new HttpError(409, 'shift_has_attendance', 'shift already has attendance')
  assertFree({ ...byId(w.shifts, params.id), ...(body as Partial<World['shifts'][0]>) })
  return Object.assign(byId(w.shifts, params.id), body, { template_id: undefined })
})
on('DELETE', '/shifts/:id', ({ params }) => {
  if (w.attendance.some((a) => a.shift_id === params.id)) throw new HttpError(409, 'shift_has_attendance', 'shift already has attendance')
  w.shifts = w.shifts.filter((s) => s.id !== params.id)
  return null
})

// Attendance
on('GET', '/attendance/daily', ({ query }) => ({ site_id: query.site_id, date: query.date ?? iso(wib(0, 0)).slice(0, 10), rows: dailyRows(siteOf(query).id, dayRange(query.date)) }))
on('GET', '/attendance/review', ({ query }) => w.attendance.filter((a) => a.site_id === query.site_id && a.needs_review).map((a) => ({ ...a, guard_name: guardName(a.guard_id) })))
on('POST', '/attendance/:id/review', ({ params, body }) =>
  Object.assign(byId(w.attendance, params.id), { needs_review: false, reviewed_by: 'demo', reviewed_at: iso(now()), review_note: body.note ?? undefined }),
)
on('PUT', '/attendance/shifts/:shiftId/override', ({ params, body }) => {
  if (!String(body.reason ?? '').trim()) throw bad('reason_required', 'a reason is required for an attendance override')
  const shift = byId(w.shifts, params.shiftId)
  let a = w.attendance.find((x) => x.shift_id === shift.id)
  if (!a) {
    a = { id: uid(), shift_id: shift.id, guard_id: shift.guard_id, site_id: shift.site_id, status: 'present', late_minutes: 0, early_out_minutes: 0, needs_review: false, created_at: iso(now()) }
    w.attendance.push(a)
  }
  const before = { ...a }
  const fresh = !w.attendance.some((x) => x.id === a!.id && x.overridden_at) && !before.clock_in_at && !before.override_reason
  const out = Object.assign(a, { status: body.status, override_reason: body.reason, overridden_by: 'demo/admin', overridden_at: iso(now()), needs_review: false, clock_in_at: body.clock_in_at ?? a.clock_in_at, clock_out_at: body.clock_out_at ?? a.clock_out_at })
  ;(fx.attendance_overrides ??= []).push({
    id: uid(), attendance_id: a.id, shift_id: shift.id, site_id: shift.site_id,
    before_status: fresh ? undefined : before.status, before_clock_in_at: before.clock_in_at, before_clock_out_at: before.clock_out_at, before_reason: before.override_reason,
    after_status: out.status, after_clock_in_at: out.clock_in_at, after_clock_out_at: out.clock_out_at,
    reason: String(body.reason), actor: 'demo/admin', created_at: iso(now()),
  })
  return out
})
on('GET', '/attendance/:id/history', ({ params }) => {
  const a = byId(w.attendance, params.id)
  return { attendance: a, overrides: (fx.attendance_overrides ?? []).filter((o) => o.attendance_id === a.id) }
})
on('GET', '/attendance/shifts/:shiftId/history', ({ params }) => {
  const a = w.attendance.find((x) => x.shift_id === params.shiftId)
  return { attendance: a ?? null, overrides: a ? (fx.attendance_overrides ?? []).filter((o) => o.attendance_id === a.id) : [] }
})

// Chain check (D-086). Demo data: no chain exists, the states only show the UI.
const demoCheck = (kind: string, id: string, at: string) => {
  const signed = now().getTime() - Date.parse(at) > 3_600_000
  const entry_hash = Array.from({ length: 64 }, (_, i) => ((id.charCodeAt(i % id.length) * (i + 7)) % 16).toString(16)).join('')
  return {
    kind, record_id: id, state: signed ? 'signed' : 'unsigned', seq: (id.charCodeAt(id.length - 1) % 90) + 10,
    entry_hash, chained_at: at, origin: 'live', entries: 1, ...(signed && { signed_at: new Date(Date.parse(at) + 3_600_000).toISOString() }),
  }
}
const demoChain = (record: ReturnType<typeof demoCheck>, amendments: ReturnType<typeof demoCheck>[] = []) => ({
  state: [record, ...amendments].some((c) => c.state === 'unsigned') ? 'unsigned' : 'signed',
  trust: 'unverified_trust', checked_at: iso(now()), record, amendments,
})
on('GET', '/attendance/:id/chain', ({ params }) => {
  const a = byId(w.attendance, params.id)
  return demoChain(demoCheck('attendance', a.id, a.clock_in_at ?? iso(now())))
})
on('GET', '/patrol/scans/:id/chain', ({ params }) => {
  const scan = w.sessions.flatMap((s) => progress(s).checkpoints).find((c) => c.scan_id === params.id)
  return demoChain(demoCheck('scan', params.id!, scan?.scanned_at ?? iso(now())))
})
on('GET', '/incidents/:id/chain', ({ params }) => {
  const i = byId(w.incidents, params.id)
  const amendments = w.amendments.filter((a) => a.incident_id === i.id).map((a) => demoCheck('incident_amendment', a.id, a.created_at))
  return demoChain(demoCheck('incident', i.id, i.created_at), amendments)
})

// Patrol
on('GET', '/patrol/routes', ({ query }) => w.routes.filter((r) => r.site_id === query.site_id && (query.active !== 'true' || r.active)))
on('GET', '/patrol/routes/:id', ({ params }) => byId(w.routes, params.id))
type QRCheckpoint = PatrolRoute['checkpoints'][0] & { qr_signed?: boolean; qr_version?: number }
const normalizeRoute = (body: Body, base?: PatrolRoute): PatrolRoute => {
  const stored = new Map(((base?.checkpoints ?? []) as QRCheckpoint[]).map((c) => [c.id, c]))
  const cps = ((body.checkpoints as QRCheckpoint[]) ?? []).map((c, i) => {
    const old = c.id ? stored.get(c.id) : undefined
    const id = c.id || uid()
    // D-059: GPS positions are learned from scans; submitted values are ignored.
    c = { ...c, lat: old?.lat ?? null, lng: old?.lng ?? null }
    const custom = !!c.qr_code && !c.qr_code.startsWith('SP1:')
    // D-035: new codes are signed; signed codes stay; custom codes are legacy.
    if (old?.qr_signed || !custom) {
      const version = old?.qr_signed ? (old.qr_version ?? 1) : (old?.qr_version ?? 0) + 1
      return { ...c, id, qr_code: signedQR(id, version), qr_signed: true, qr_version: version, order_index: i }
    }
    return { ...c, id, qr_signed: false, qr_version: old?.qr_version ?? 0, order_index: i }
  })
  if (!String(body.name ?? '').trim()) throw bad('name_required', 'route name is required')
  if (cps.length === 0) throw bad('checkpoints_required', 'a route needs at least one checkpoint')
  return { ...(base ?? { id: uid(), site_id: String(body.site_id), created_at: iso(now()) }), name: String(body.name), active: body.active !== false, checkpoints: cps } as PatrolRoute
}
function checkPlans(siteId: string, body: Body) {
  const e = planPositionError(pw, siteId, (body.checkpoints as never[]) ?? [])
  if (e) throw bad(e.code, e.msg)
}
on('POST', '/patrol/routes', ({ body }) => {
  checkPlans(String(body.site_id), body)
  const r = normalizeRoute(body)
  w.routes.push(r)
  return r
})
on('PUT', '/patrol/routes/:id', ({ params, body }) => {
  checkPlans(byId(w.routes, params.id).site_id, body)
  const r = normalizeRoute(body, byId(w.routes, params.id))
  w.routes = w.routes.map((x) => (x.id === r.id ? r : x))
  return r
})
on('POST', '/patrol/routes/:id/regenerate-qr', ({ params }) => {
  const r = byId(w.routes, params.id)
  r.checkpoints = (r.checkpoints as QRCheckpoint[]).map((c) => {
    const version = (c.qr_version ?? 0) + 1
    return { ...c, qr_code: signedQR(c.id, version), qr_signed: true, qr_version: version }
  })
  return r
})
on('GET', '/patrol/routes/:id/schedules', ({ params }) => ({ route_id: params.id, schedules: schedulesOf(byId(w.routes, params.id).id) }))
on('PUT', '/patrol/routes/:id/schedules', ({ params, body }) => {
  const r = byId(w.routes, params.id)
  const input = ((body.schedules as Partial<DemoSchedule>[]) ?? []).map((sc) => ({
    weekdays: [...new Set(sc.weekdays ?? [])].sort((a, b) => a - b), start_time: sc.start_time ?? '', end_time: sc.end_time || null,
    every_minutes: sc.every_minutes ?? null, grace_minutes: sc.grace_minutes ?? 15, active: sc.active !== false,
  }))
  const err = scheduleError(input)
  if (err) throw new HttpError(400, err.code, err.msg, err.field)
  const list: DemoSchedule[] = input.map((sc) => ({ id: newId(), route_id: r.id, created_at: iso(now()), updated_at: iso(now()), ...sc }))
  ;(pw.route_schedules ??= {})[r.id] = list
  const ahead = expectations(pw, r.site_id, Date.now(), Date.now() + 48 * 3600_000).filter((e) => e.route_id === r.id).length
  return { route_id: r.id, schedules: list, generated_expectations: ahead }
})
// Live socket (#38): demo has no backend, so no ticket — the Live tab keeps polling.
on('POST', '/ws/ticket', () => {
  throw notFound()
})
on('GET', '/patrol/live', ({ query }) =>
  w.sessions
    .filter((s) => s.site_id === query.site_id && s.status === 'in_progress')
    .map((s) => {
      const p = progress(s)
      const last = p.checkpoints.map((c) => c.scanned_at).filter(Boolean).sort().pop()
      return { guard_name: guardName(s.guard_id), last_scan_at: last, progress: p }
    }),
)
on('GET', '/patrol/sessions', ({ query }) =>
  w.sessions.filter((s) => s.site_id === query.site_id && inRange(s.started_at, dateRange(query.from, query.to))).sort((a, b) => b.started_at.localeCompare(a.started_at)).map(summary),
)
on('GET', '/patrol/sessions/:id', ({ params }) => progress(byId(w.sessions, params.id)))

// Incidents & field reports
on('GET', '/incidents', ({ query }) =>
  w.incidents
    .map(effective)
    .filter((i) => i.site_id === query.site_id && (!query.type || i.type === query.type) && (!query.severity || i.severity === query.severity) && (!query.status || i.status === query.status) && (!query.from || inRange(i.occurred_at, dateRange(query.from, query.to))))
    .sort((a, b) => b.occurred_at.localeCompare(a.occurred_at)),
)
on('GET', '/incidents/:id', ({ params }) => {
  const i = effective(byId(w.incidents, params.id))
  return { incident: i, guard_name: guardName(i.guard_id), amendments: w.amendments.filter((a) => a.incident_id === i.id), photos: i.photo_object_keys.map((key) => ({ key, uploaded: true, url: photoUrl(key) })) }
})
on('GET', '/incidents/:id/pdf', ({ params }) => {
  const i = effective(byId(w.incidents, params.id)) as World['incidents'][0] & Record<string, unknown>
  const site = w.sites.find((x) => x.id === i.site_id)
  const lines = [
    `Site: ${site?.name ?? ''}`, `Occurred: ${i.occurred_at}`, `Category: ${i.type}`, `Severity: ${i.severity}`, `Status: ${i.status}`,
    `Location: ${i.location ?? '-'}`, `Reported by: ${guardName(i.guard_id)}`, `GPS: ${i.gps_lat != null ? `${i.gps_lat}, ${i.gps_lng}` : 'not recorded'}`, '',
    'Description:', ...(String(i.description ?? '-').match(/.{1,95}(\s|$)/g) ?? []),
    ...(i.amended ? ['', 'Amended after filing (originals):', ...['type', 'severity', 'location', 'description'].filter((k) => i[`original_${k}`] != null).map((k) => `  ${k}: ${String(i[`original_${k}`]).slice(0, 90)}`)] : []),
    '', `Photos: ${i.photo_object_keys.length}`,
  ]
  return Object.assign(pdfBlob(`Incident report - ${i.type}`, lines), { __file: `incident-${i.id}.pdf` })
})
on('GET', '/sites/:id/proof-pack', ({ params, query }) => {
  const site = byId(w.sites, params.id)
  if (!/^\d{4}-\d{2}$/.test(query.month ?? '')) throw bad('invalid_month', 'month must be YYYY-MM')
  if (query.lang && query.lang !== 'en' && query.lang !== 'id') throw bad('invalid_lang', 'lang must be en or id')
  if (query.stored === 'true') throw bad('proof_pack_not_kept', 'no proof pack was kept for that month')
  const lines = [`Site: ${site.name}`, `Month: ${query.month}`, 'Demo data: the real pack is made by the server (D-074).', '', 'UNSIGNED TAIL: the demo has no signer.']
  return Object.assign(pdfBlob(`Proof pack ${query.month}`, lines), { __file: `proof-pack-${query.month}.pdf` })
})
on('GET', '/sites/:id/chain/exports', ({ params }) => ({
  rows: [
    { id: 3, created_at: '2026-11-27T08:10:00Z', site_id: params.id, actor: 'Admin Demo', kind: 'proof_pack', range_from: '2026-10-31T17:00:00Z', range_to: '2026-11-30T17:00:00Z', bytes: 184320, result: 'ok', signing: 'unreachable', detail: 'status unsigned_tail' },
    { id: 2, created_at: '2026-11-26T03:00:00Z', site_id: params.id, actor: 'Supervisor Demo', kind: 'bundle', range_from: '2026-11-01T00:00:00Z', range_to: '2026-11-08T00:00:00Z', bytes: 90112, result: 'ok', signing: 'signed', detail: '' },
    { id: 1, created_at: '2026-11-20T03:00:00Z', site_id: params.id, actor: 'Admin Demo', kind: 'bundle', range_from: '2026-11-01T00:00:00Z', range_to: '2026-12-01T00:00:00Z', bytes: 0, result: 'too_large', signing: '', detail: 'verify_too_large' },
  ],
  limit: 50, offset: 0, has_more: false,
}))
on('GET', '/sites/:id/chain/export', ({ params, query }) =>
  Object.assign(new Blob([`demo bundle ${params.id} ${query.from}..${query.to}`], { type: 'application/zip' }), { __file: `garda-chain-demo-${query.from}_${query.to}.zip` }),
)
on('PUT', '/incidents/:id/status', ({ params, body }) => Object.assign(byId(w.incidents, params.id), { status: body.status, updated_at: iso(now()) }))
on('POST', '/incidents/:id/amendments', ({ params, body }) => {
  if (!String(body.reason ?? '').trim()) throw bad('reason_required', 'a reason is required')
  const a = { id: uid(), incident_id: params.id!, changes: body.changes as Record<string, string>, reason: String(body.reason), amended_by: 'demo/supervisor', created_at: iso(now()) }
  w.amendments.push(a)
  return a
})
on('GET', '/sos/active', () =>
  w.sos
    .filter((s) => !s.acknowledged_at)
    .sort((a, b) => b.fired_at.localeCompare(a.fired_at))
    .map((s) => ({ id: s.id, site_id: s.site_id, site_name: w.sites.find((x) => x.id === s.site_id)?.name ?? '—', guard_id: s.guard_id, guard_name: guardName(s.guard_id), fired_at: s.fired_at, received_at: s.received_at, gps_lat: s.gps_lat, gps_lng: s.gps_lng })),
)
on('GET', '/sos', ({ query }) => w.sos.filter((s) => s.site_id === query.site_id && (query.unack_only !== 'true' || !s.acknowledged_at)).sort((a, b) => b.fired_at.localeCompare(a.fired_at)))
on('POST', '/sos/:id/acknowledge', ({ params }) => {
  const s = byId(w.sos, params.id)
  s.acknowledged_by ??= 'demo/supervisor'
  s.acknowledged_at ??= iso(now())
  return s
})
on('GET', '/defects', ({ query }) => w.defects.filter((d) => d.site_id === query.site_id && (!query.status || d.status === query.status)).map((d) => ({ flags: [], ...d })))
on('PUT', '/defects/:id/status', ({ params, body }) => Object.assign(byId(w.defects, params.id), { status: body.status, updated_at: iso(now()) }))
on('GET', '/visitors', ({ query }) =>
  w.visitors.filter((v) => v.site_id === query.site_id && inRange(v.entry_at, dateRange(query.from, query.to))).map((v) => ({ flags: [], ...v, id_number: mask(v.id_number) })),
)
on('GET', '/visitors/:id', ({ params }) => {
  requireRoles('admin', 'supervisor')
  const v = byId(w.visitors, params.id)
  w.audit.push(visitorReadAudit(v.id)) // reading the full ID number is audited (D-046)
  persist()
  return { visitor: { flags: [], ...v }, photos: v.photo_object_key ? [{ key: v.photo_object_key, uploaded: true, url: photoUrl(v.photo_object_key) }] : [] }
})
on('GET', '/media/url', ({ query }) => {
  const kind = (query.key ?? '').split('/')[2]
  const allowed: Record<string, string[]> = {
    selfie: ['admin', 'supervisor', 'hr'],
    visitor: ['admin', 'supervisor'],
    defect: ['admin', 'supervisor'],
    incident: ['admin', 'supervisor', 'client-readonly'],
    checkpoint: ['admin', 'supervisor', 'client-readonly'],
    floorplan: ['admin', 'supervisor', 'hr', 'client-readonly'],
  }
  if (allowed[kind] && !hasRole(...allowed[kind])) throw new HttpError(403, 'media_forbidden', 'your role may not view this photo')
  return { key: query.key, uploaded: true, url: photoUrl(query.key ?? '') }
})

// Reports & dashboard
on('GET', '/dashboard/summary', ({ query }) => {
  const site = siteOf(query)
  const rows = dailyRows(site.id, dayRange())
  const weekly = Array.from({ length: 7 }, (_, i) => {
    const date = new Date(wib(i - 6, 0).getTime() + 7 * 3600_000).toISOString().slice(0, 10)
    const r = dailyRows(site.id, dayRange(date))
    return { date, present: r.filter((x) => x.status === 'present').length, late: r.filter((x) => x.status === 'late').length, absent: r.filter((x) => x.status === 'absent').length }
  })
  const open = w.incidents.filter((i) => i.site_id === site.id && i.status !== 'resolved')
  const bySev: Partial<Record<Severity, number>> = {}
  for (const i of open) bySev[i.severity] = (bySev[i.severity] ?? 0) + 1
  return {
    shifts_today: rows.length,
    attended_today: rows.filter((r) => r.status === 'present' || r.status === 'late').length,
    absent_today: rows.filter((r) => r.status === 'absent').length,
    active_patrols: w.sessions.filter((s) => s.site_id === site.id && s.status === 'in_progress').length,
    open_incidents: open.length,
    sos_alerts_unacknowledged: w.sos.filter((s) => s.site_id === site.id && !s.acknowledged_at).length,
    open_defects: w.defects.filter((d) => d.site_id === site.id && d.status !== 'resolved').length,
    attendance_pending_review: w.attendance.filter((a) => a.site_id === site.id && a.needs_review).length,
    weekly_attendance: weekly,
    incidents_by_severity: bySev,
  }
})
on('GET', '/reports/attendance/daily', ({ query }) => ({ site_id: query.site_id, date: query.date, rows: dailyRows(siteOf(query).id, dayRange(query.date)) }))
on('GET', '/reports/attendance/monthly', ({ query }) => {
  const rows = monthly(siteOf(query).id, monthRange(query.month))
  return {
    site_id: query.site_id, month: query.month, rows, totals: recapTotals(rows),
    patrol_compliance: compliance(pw, siteOf(query).id, ...rangeMs(monthRange(query.month))).totals,
  }
})
// Scorecard (TAQ-28): the demo has one client per demo realm and no targets until saved.
const noTargets: ScorecardTargets = { patrol_completion_pct: null, schedule_compliance_pct: null, attendance_pct: null, on_time_pct: null, sos_response_minutes: null }
const targetsBy = new Map<string, ScorecardTargets>()
function scorecardMetrics(siteIds: string[], month: string): ScorecardMetrics {
  const range = monthRange(month)
  const t = recapTotals(siteIds.flatMap((id) => monthly(id, range)))
  const comp = siteIds.map((id) => compliance(pw, id, ...rangeMs(range)).totals)
  const sum = (k: 'started_on_time' | 'late' | 'missed') => comp.reduce((n, c) => n + c[k], 0)
  const decided = sum('started_on_time') + sum('late') + sum('missed')
  const attended = t.present + t.late
  const shifts = attended + t.absent
  const sos = w.sos.filter((s) => siteIds.includes(s.site_id) && inRange(s.received_at, range))
  const answered = sos.flatMap((s) => (s.acknowledged_at && s.received_at ? [(Date.parse(s.acknowledged_at) - Date.parse(s.received_at)) / 60_000] : [])).sort((a, b) => a - b)
  const round1 = (v: number) => Math.round(v * 10) / 10
  const share = (part: number, whole: number) => (whole ? round1((part / whole) * 100) : null)
  return {
    patrol_completion_pct: t.patrol_sessions ? t.patrol_completion_pct : null,
    schedule_compliance_pct: share(sum('started_on_time'), decided),
    attendance_pct: share(attended, shifts),
    on_time_pct: share(t.present, attended),
    sos_response_minutes: answered.length ? round1((answered[Math.floor((answered.length - 1) / 2)] + answered[Math.floor(answered.length / 2)]) / 2) : null,
    patrol_sessions: t.patrol_sessions, scheduled_patrols: decided, shifts, sla_breaches: 0, sos_alerts: sos.length, sos_acknowledged: answered.length,
  }
}
on('GET', '/reports/scorecard', ({ query }) => {
  const site = siteOf(query)
  const month = query.month ?? new Date().toISOString().slice(0, 7)
  const before = new Date(Date.parse(month + '-01T00:00:00Z') - 86_400_000).toISOString().slice(0, 7)
  const sites = visibleSites(w.sites).filter((s) => s.client_org_id === site.client_org_id)
  const both = (ids: string[]) => ({ current: scorecardMetrics(ids, month), previous: scorecardMetrics(ids, before) })
  return {
    site_id: site.id, month, previous_month: before, client: null,
    targets: targetsBy.get(site.client_org_id ?? '') ?? noTargets, can_edit_targets: hasRole('admin'),
    total: both(sites.map((s) => s.id)),
    sites: sites.map((s) => ({ site_id: s.id, site_name: s.name, ...both([s.id]) })),
  }
})
on('PUT', '/reports/scorecard/targets', ({ query, body }) => {
  requireRoles('admin')
  const site = siteOf(query)
  const targets = { ...noTargets, ...(body as Partial<ScorecardTargets>) }
  targetsBy.set(site.client_org_id ?? '', targets)
  return { site_id: site.id, targets }
})
on('GET', '/reports/patrol-compliance', ({ query }) => ({ site_id: query.site_id, from: query.from, to: query.to, ...compliance(pw, siteOf(query).id, ...rangeMs(dateRange(query.from, query.to))) }))
on('GET', '/reports/patrol/sessions', ({ query }) => ({
  site_id: query.site_id,
  rows: w.sessions.filter((s) => s.site_id === query.site_id && inRange(s.started_at, dateRange(query.from, query.to))).map(summary),
}))
on('GET', '/reports/incidents', ({ query }) =>
  w.incidents
    .map(effective)
    .filter((i) => i.site_id === query.site_id && (!query.type || i.type === query.type) && (!query.severity || i.severity === query.severity) && (!query.status || i.status === query.status) && (!query.from || inRange(i.occurred_at, dateRange(query.from, query.to))))
    .sort((a, b) => b.occurred_at.localeCompare(a.occurred_at)),
)
on('GET', '/reports/guards/kpi', ({ query }): { site_id?: string; rows: GuardKpiRow[] } => ({
  site_id: query.site_id,
  rows: monthly(siteOf(query).id, dateRange(query.from, query.to)).map((m) => {
    const decided = m.present + m.late + m.absent
    return {
      guard_id: m.guard_id, guard_name: m.guard_name,
      attendance_rate_pct: decided ? Math.round(((m.present + m.late) / decided) * 1000) / 10 : 0,
      on_time_rate_pct: m.present + m.late ? Math.round((m.present / (m.present + m.late)) * 1000) / 10 : 0,
      patrol_completion_pct: m.patrol_completion_pct,
      incidents_filed: w.incidents.filter((i) => i.guard_id === m.guard_id).length,
      sla_breaches: w.sessions
        .filter((s) => s.guard_id === m.guard_id && s.site_id === query.site_id)
        .reduce((n, s) => n + progress(s).checkpoints.filter((c) => c.status === 'late' || c.status === 'overdue').length, 0),
      ...guardSchedule(pw, String(query.site_id), ...rangeMs(dateRange(query.from, query.to)), m.guard_id),
    } as GuardKpiRow
  }),
}))

// Administration
on('GET', '/notifications/event-types', () => ({ event_types: ['sos', 'sos_unacknowledged', 'sla_missed', 'absent', 'late_clock_in', 'incident_high', 'incident_filed', 'defect_opened', 'monthly_recap', 'patrol_not_started'], channels: ['email', 'whatsapp'] }))
on('GET', '/notifications/channels', () => [
  { name: 'email', configured: !!w.channels.smtp?.host },
  { name: 'whatsapp', configured: !!w.channels.whatsapp?.phone_number_id },
])
on('GET', '/notifications/rules', ({ query }) => w.rules.filter((r) => r.site_id === query.site_id))
on('POST', '/notifications/rules', ({ body }) => {
  const r = { id: uid(), enabled: true, created_at: iso(now()), ...body } as World['rules'][0]
  w.rules.push(r)
  return r
})
on('PUT', '/notifications/rules/:id', ({ params, body }) => Object.assign(byId(w.rules, params.id), { enabled: !!body.enabled }))
on('DELETE', '/notifications/rules/:id', ({ params }) => {
  w.rules = w.rules.filter((r) => r.id !== params.id)
  return null
})
on('GET', '/notifications/log', ({ query }) => w.log.filter((l) => (!query.site_id || l.site_id === query.site_id) && (!query.status || l.status === query.status)))
on('POST', '/notifications/log/:id/retry', ({ params }) => {
  Object.assign(byId(w.log, params.id), { status: 'queued', last_error: undefined })
  return { status: 'queued' }
})
// Push notifications (docs/api.md /push/*): in memory, reset on reload like a fresh browser session.
const DEMO_VAPID_KEY = 'BMq1fmPg8AzlxBtu9BAMXXrnv7ZHddAm_OP_dwQGJNHzfDtLx_jfbPnTcbGpLln9Z9ffQpmSLrj8BM_Jdh5uM3c'
const PUSH_EVENTS = ['sos', 'sos_unacknowledged', 'incident_high', 'incident_filed', 'patrol_not_started', 'sla_missed', 'absent', 'late_clock_in', 'attendance_review', 'defect_opened', 'device_pending', 'device_unhealthy']
const PUSH_HOSTS = /^(fcm\.googleapis\.com|updates\.push\.services\.mozilla\.com|[\w.-]+\.notify\.windows\.com|web\.push\.apple\.com|[\w.-]+\.push\.apple\.com|demo\.push\.invalid)$/
const pushPrefs: Record<string, boolean> = {}
const pushSubs: PushSubscriptionRow[] = [
  {
    id: uid(), kind: 'webpush', label: 'Chrome on Android', endpoint: 'https://fcm.googleapis.com/fcm/send/demo-android-phone',
    created_at: iso(new Date(Date.now() - 3 * 86_400_000)), last_success_at: iso(new Date(Date.now() - 2 * 3600_000)), last_failure_at: null, last_error: null,
  },
  {
    id: uid(), kind: 'webpush', label: 'Firefox on Windows', endpoint: 'https://updates.push.services.mozilla.com/wpush/v2/demo-office-pc',
    created_at: iso(new Date(Date.now() - 20 * 86_400_000)), last_success_at: iso(new Date(Date.now() - 6 * 86_400_000)),
    last_failure_at: iso(new Date(Date.now() - 86_400_000)), last_error: '429 Too Many Requests',
  },
]
/** Push events a role can receive (backend: by the routes behind each event). */
function pushAvailable(): string[] {
  if (hasRole('admin')) return PUSH_EVENTS
  if (hasRole('supervisor')) return PUSH_EVENTS.filter((e) => e !== 'device_pending' && e !== 'device_unhealthy')
  if (hasRole('hr')) return ['absent', 'late_clock_in']
  if (hasRole('client-readonly')) return ['incident_high', 'patrol_not_started']
  return []
}
function pushPreferences() {
  const client = !hasRole('admin', 'supervisor', 'hr') && hasRole('client-readonly')
  const def = (e: string) => (client ? false : e !== 'incident_filed' && e !== 'late_clock_in')
  const available = pushAvailable()
  return { events: Object.fromEntries(available.map((e) => [e, pushPrefs[e] ?? def(e)])), available }
}
on('GET', '/push/config', () => ({ webpush: { enabled: true, vapid_public_key: DEMO_VAPID_KEY }, fcm: { enabled: true } }))
on('GET', '/push/subscriptions', () => pushSubs)
on('POST', '/push/subscriptions', ({ body }) => {
  const endpoint = String(body.endpoint ?? '')
  let host = ''
  try {
    const u = new URL(endpoint)
    if (u.protocol === 'https:') host = u.hostname
  } catch {
    /* invalid */
  }
  if (body.kind !== 'webpush' || !PUSH_HOSTS.test(host)) throw bad('invalid_endpoint', 'endpoint must be https on a known push service')
  const keys = (body.keys ?? {}) as { p256dh?: unknown; auth?: unknown }
  if (typeof keys.p256dh !== 'string' || !keys.p256dh || typeof keys.auth !== 'string' || !keys.auth) throw bad('invalid_keys', 'keys.p256dh and keys.auth are required')
  const existing = pushSubs.find((s) => s.endpoint === endpoint)
  if (existing) return new WithStatus(200, { id: existing.id })
  if (pushSubs.length >= 20) throw new HttpError(409, 'too_many_subscriptions', 'at most 20 push subscriptions per user')
  const row: PushSubscriptionRow = {
    id: uid(), kind: 'webpush', label: String(body.label ?? '').slice(0, 100), endpoint,
    created_at: iso(now()), last_success_at: null, last_failure_at: null, last_error: null,
  }
  pushSubs.push(row)
  return { id: row.id }
})
on('DELETE', '/push/subscriptions/:id', ({ params }) => {
  const i = pushSubs.findIndex((s) => s.id === params.id)
  if (i < 0) throw notFound()
  pushSubs.splice(i, 1)
  return null
})
on('GET', '/push/preferences', () => pushPreferences())
on('PUT', '/push/preferences', ({ body }) => {
  const events = (body.events ?? {}) as Record<string, unknown>
  const available = pushAvailable()
  for (const [e, v] of Object.entries(events)) {
    if (!available.includes(e)) throw bad('invalid_event', `event ${e} is not available`)
    if (typeof v !== 'boolean') throw bad('invalid_event', `event ${e} needs true or false`)
  }
  for (const [e, v] of Object.entries(events)) pushPrefs[e] = v as boolean
  return pushPreferences()
})
on('POST', '/push/test', () => {
  const at = iso(now())
  for (const s of pushSubs) s.last_success_at = at
  return new WithStatus(200, { sent: pushSubs.length, failed: 0 })
})

on('GET', '/settings/channels', () => (requirePlatform(), w.channels))
on('PUT', '/settings/channels', ({ body }) => {
  requirePlatform()
  const next = body as unknown as World['channels']
  const MASK = '********'
  // D-032: a stored secret may only be kept while the destination is unchanged.
  const smtpMoved = (['host', 'port', 'user'] as const).some((k) => (next.smtp?.[k] ?? '') !== (w.channels.smtp?.[k] ?? ''))
  const waMoved = (['api_url', 'phone_number_id'] as const).some((k) => (next.whatsapp?.[k] ?? '') !== (w.channels.whatsapp?.[k] ?? ''))
  if ((smtpMoved && next.smtp?.password === MASK && w.channels.smtp?.password) || (waMoved && next.whatsapp?.token === MASK && w.channels.whatsapp?.token)) {
    throw new HttpError(400, 'secret_required', 're-enter the secret when changing the destination')
  }
  if (next.whatsapp?.api_url && !next.whatsapp.api_url.startsWith('https://graph.facebook.com/')) {
    throw new HttpError(400, 'whatsapp_url_not_allowed', 'whatsapp api_url not allowed')
  }
  if (next.smtp?.port && !['25', '465', '587', '2525'].includes(String(next.smtp.port))) throw new HttpError(400, 'invalid_smtp_port', 'invalid smtp port')
  const keep = (v: string | undefined, old: string | undefined) => (v === MASK ? old ?? '' : v ?? '')
  w.channels = {
    smtp: { ...next.smtp, password: keep(next.smtp?.password, w.channels.smtp?.password) ? MASK : '' },
    whatsapp: { ...next.whatsapp, token: keep(next.whatsapp?.token, w.channels.whatsapp?.token) ? MASK : '' },
  }
  return w.channels
})
on('POST', '/settings/channels/test', ({ body }) => {
  requirePlatform()
  const configured = body.channel === 'email' ? !!w.channels.smtp?.host : !!w.channels.whatsapp?.token
  const e = new HttpError(502, 'delivery_failed', 'Demo mode: messages are not really sent')
  throw Object.assign(e, { reason: configured ? 'connection_failed' : 'not_configured' })
})

// Install-wide ops alerts (platform-admin, D-027)
on('GET', '/notifications/ops-event-types', () => (requirePlatform(), { event_types: ['ops_backup_failed', 'ops_backup_stale', 'ops_sos_undelivered', 'ops_job_failing'], channels: ['email', 'whatsapp'] }))
on('GET', '/notifications/ops-rules', () => (requirePlatform(), w.opsRules))
on('POST', '/notifications/ops-rules', ({ body }) => {
  requirePlatform()
  if (!String(body.event_type ?? '').startsWith('ops_')) throw bad('invalid_event_type', 'unknown ops event')
  if (w.opsRules.some((r) => r.event_type === body.event_type && r.channel === body.channel && r.recipient === body.recipient)) throw new HttpError(409, 'duplicate', 'rule exists')
  const r = { id: uid(), enabled: true, created_by: 'demo/platform-admin', created_at: iso(now()), ...body } as World['opsRules'][0]
  w.opsRules.push(r)
  return r
})
on('PUT', '/notifications/ops-rules/:id', ({ params, body }) => (requirePlatform(), Object.assign(byId(w.opsRules, params.id), { enabled: !!body.enabled })))
on('DELETE', '/notifications/ops-rules/:id', ({ params }) => {
  requirePlatform()
  w.opsRules = w.opsRules.filter((r) => r.id !== params.id)
  return null
})
on('GET', '/notifications/ops-log', ({ query }) => (requirePlatform(), w.opsLog.filter((l) => !query.status || l.status === query.status)))
on('POST', '/notifications/ops-log/:id/retry', ({ params }) => {
  requirePlatform()
  const l = byId(w.opsLog, params.id)
  if (l.status !== 'failed') throw new HttpError(409, 'not_failed', 'only failed deliveries can be retried')
  Object.assign(l, { status: 'queued', last_error: undefined })
  return { status: 'queued' }
})

// Audit log (admin)
on('GET', '/audit', ({ query }) => {
  requireRoles('admin')
  const from = query.from ? Date.parse(query.from) : -Infinity
  const to = query.to ? Date.parse(query.to) : Infinity
  const limit = Math.min(Math.max(Number(query.limit) || 100, 1), 500)
  const offset = Math.max(Number(query.offset) || 0, 0)
  const actor = (query.actor ?? '').toLowerCase()
  const rt = query.resource_type ?? ''
  const rows = [...w.audit]
    .filter((a) => {
      const at = Date.parse(a.created_at)
      if (at < from || at > to) return false
      if (actor && !(a.actor ?? '').toLowerCase().includes(actor) && a.guard_id !== query.actor) return false
      if (rt && !(a.resource_type === rt || a.resource_type?.startsWith(`${rt}.`))) return false
      return true
    })
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
  return { rows: rows.slice(offset, offset + limit), limit, offset, has_more: rows.length > offset + limit }
})

// Fraud-signal dashboard (TAQ-21): flags of the demo records; review marks are kept apart from the records.
const flagReviews = new Map<string, { by: string; at: string; note?: string }>()
function demoFlags(): FlagRow[] {
  const sites = new Set(visibleSites(w.sites).map((s) => s.id))
  const siteOf = (id: string) => w.sites.find((s) => s.id === id)
  const guardOf = (id: string) => w.guards.find((g) => g.id === id)
  const out: FlagRow[] = []
  const add = (kind: FlagRow['kind'], id: string, siteId: string, guardId: string, at: string, flags: string[] | undefined) => {
    if (!sites.has(siteId)) return
    for (const flag of flags ?? []) {
      if (flag === 'qr_unsigned') continue
      const rv = flagReviews.get(`${kind}:${id}:${flag}`)
      out.push({
        kind, record_id: id, flag, site_id: siteId, site_name: siteOf(siteId)?.name ?? '', guard_id: guardId, guard_name: guardOf(guardId)?.name ?? '',
        event_at: at, ...(rv && { reviewed_by: rv.by, reviewed_at: rv.at, note: rv.note }),
      })
    }
  }
  for (const r of w.attendance) add('attendance', r.id, r.site_id, r.guard_id, r.clock_in_at ?? r.created_at, r.flags)
  for (const r of w.sos) add('sos', r.id, r.site_id, r.guard_id, r.fired_at, r.flags)
  for (const r of w.incidents) add('incident', r.id, r.site_id, r.guard_id, r.occurred_at ?? r.created_at, r.flags)
  for (const r of w.sessions) add('session', r.id, r.site_id, r.guard_id, r.started_at, r.flags)
  for (const r of w.scans) {
    const ses = w.sessions.find((x) => x.id === r.session_id)
    if (ses) add('scan', r.id, ses.site_id, r.guard_id, r.scanned_at, r.flags)
  }
  return out
}
on('GET', '/flags', ({ query }) => {
  requireRoles('admin', 'supervisor')
  const from = query.from ? Date.parse(query.from) : -Infinity
  const to = query.to ? Date.parse(query.to) : Infinity
  const limit = Math.min(Math.max(Number(query.limit) || 50, 1), 200)
  const offset = Math.max(Number(query.offset) || 0, 0)
  const rows = demoFlags()
    .filter((r) => {
      const at = Date.parse(r.event_at)
      if (at < from || at >= to) return false
      if (query.site_id && r.site_id !== query.site_id) return false
      if (query.guard_id && r.guard_id !== query.guard_id) return false
      if (query.flag ? r.flag !== query.flag : false) return false
      if (query.reviewed && !!r.reviewed_at !== (query.reviewed === 'true')) return false
      return true
    })
    .sort((x, y) => y.event_at.localeCompare(x.event_at))
  return { rows: rows.slice(offset, offset + limit), limit, offset, has_more: rows.length > offset + limit }
})
on('POST', '/flags/review', ({ body }) => {
  requireRoles('admin', 'supervisor')
  const key = `${body.kind}:${body.record_id}:${body.flag}`
  const find = () => demoFlags().find((r) => `${r.kind}:${r.record_id}:${r.flag}` === key)
  if (!find()) throw new HttpError(404, 'not_found', 'not found')
  if (!flagReviews.has(key)) flagReviews.set(key, { by: demoMe(w.sites).username, at: iso(now()), note: typeof body.note === 'string' && body.note ? body.note : undefined })
  return find()
})

on('GET', '/system/status', () => {
  requirePlatform()
  const done = [...w.backups].filter((b) => b.finished_at).sort((a, b) => b.finished_at!.localeCompare(a.finished_at!))
  const ok = done.find((b) => b.status === 'succeeded')
  const failed = done[0]?.status === 'failed'
  const age = (ms: number) => iso(new Date(Date.now() - ms))
  const hour = 3_600_000
  return {
    version: { running: 'v1.3.0' },
    update: { state: 'available', latest: 'v1.4.0', checked_at: age(hour) },
    backup: {
      state: failed ? 'failed' : !ok ? 'none' : Date.now() - Date.parse(ok.finished_at!) > 26 * hour ? 'stale' : 'ok',
      last_success_at: ok?.finished_at,
      size_bytes: ok?.size_bytes,
      includes_login_db: !!ok,
      last_failure_at: failed ? done[0].finished_at : undefined,
    },
    offsite: { state: 'ok', last_success_at: age(9 * hour), check_state: 'unknown' },
  }
})

on('GET', '/backups', () => (requirePlatform(), [...w.backups].sort((a, b) => b.created_at.localeCompare(a.created_at))))
on('POST', '/backups', () => {
  requirePlatform()
  const b = { id: uid(), object_key: `postgres/securepatrol-manual-${Date.now()}.dump`, status: 'pending' as const, trigger: 'manual' as const, requested_by: 'demo/admin', created_at: iso(now()) }
  w.backups.push(b)
  setTimeout(() => Object.assign(b, { status: 'succeeded', size_bytes: 18_600_000, started_at: iso(now()), finished_at: iso(now()) }) && persist(), 2500)
  return b
})

// Web-driven update (TAQ-37 Part 2 PR 5, D-118). Demo mode scripts a
// successful plan → apply → applied timeline; the fresh-OTP gate is
// implicit (the demo tab is "just signed in").
const demoUpdateTargets = new Map<string, string>()
on('POST', '/system/update/plan', ({ body }) => {
  requirePlatform()
  const target = String((body as { target?: string }).target ?? '').trim()
  if (!/^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$/.test(target)) throw bad('invalid_target', 'target must match vX.Y.Z[-pre]')
  const requestId = uid()
  demoUpdateTargets.set(requestId, target)
  // Seed the script with the planned event only; apply() extends it.
  registerDemoScript(requestId, {
    cadence: 400,
    events: [{ state: 'planned', target, message: `demo: plan for ${target}` }],
  })
  return new WithStatus(201, { request_id: requestId })
})
on('POST', '/system/update/apply', ({ body }) => {
  requirePlatform()
  const requestId = String((body as { request_id?: string }).request_id ?? '')
  const target = demoUpdateTargets.get(requestId)
  if (!target) throw new HttpError(404, 'not_found', 'unknown request_id')
  // The agent's state machine (D-114 §2.1.5): pulling → verifying → backing_up
  // → applying → applied. Pacing matches a real host-agent: ~400 ms per step.
  registerDemoScript(requestId, {
    cadence: 500,
    events: [
      { state: 'pulling', message: 'demo: docker compose pull' },
      { state: 'verifying', message: 'demo: cosign verify', signer: 'cd-deploy.yml@refs/tags/v1' },
      { state: 'backing_up', message: 'demo: pre-update backup' },
      { state: 'applying', message: 'demo: docker compose up -d --wait' },
      { state: 'applied', target, message: `demo: /health reports ${target}` },
    ],
  })
  return new WithStatus(202, { request_id: requestId })
})

/** A neutral placeholder photo (SVG) so demo photos render offline. */
function photoUrl(key: string): string {
  const kind = key.split('/')[2] ?? 'photo'
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="420"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1e293b"/><stop offset="1" stop-color="#334155"/></linearGradient></defs><rect width="640" height="420" fill="url(#g)"/><text x="320" y="215" fill="#94a3b8" font-family="sans-serif" font-size="26" text-anchor="middle">Demo ${kind} photo</text></svg>`
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
}

// ── be-features (F1, F3, F5, F6, F7, WEB-3, BE-S9): demo shapes ───────────────

type DemoUser = { id: string; username: string; email: string; first_name: string; last_name: string; enabled: boolean; roles: string[]; sites: string[]; otp_configured: boolean; required_actions: string[]; created_at: string }
type DemoDeviceAccount = { id: string; username: string; name: string; enabled: boolean; created_at: string; device?: unknown }
type DemoFloorplan = { id: string; site_id: string; name: string; object_key: string; content_type: string; width: number; height: number; size_bytes: number; created_at: string; url?: string }
type DemoOverride = Record<string, unknown> & { attendance_id: string }
const fx = w as World & { attendance_overrides?: DemoOverride[]; users?: DemoUser[]; device_accounts?: DemoDeviceAccount[]; floorplans?: DemoFloorplan[] }

function mask(v?: string | null) {
  if (!v) return v
  return v.length > 8 ? v.slice(0, 4) + '*'.repeat(v.length - 8) + v.slice(-4) : '*'.repeat(Math.max(0, v.length - 2)) + v.slice(-2)
}

/** Incident with the latest amendment per field applied (F7). */
function effective<T extends { id: string; type: string; severity: string; description?: string | null; location?: string | null }>(i: T) {
  const out: Record<string, unknown> = { ...i, amended: false }
  for (const a of w.amendments.filter((x) => x.incident_id === i.id).sort((x, y) => x.created_at.localeCompare(y.created_at))) {
    out.amended = true
    for (const [k, v] of Object.entries(a.changes)) {
      if (out[`original_${k}`] === undefined && (i as Record<string, unknown>)[k] !== v) out[`original_${k}`] = (i as Record<string, unknown>)[k]
      out[k] = v
    }
  }
  return out as T & { amended: boolean }
}

on('GET', '/sites/:id/floorplans', ({ params }) => (pw.floorplans ?? []).filter((f) => f.site_id === params.id).map((f) => ({ ...f, url: floorplanUrl(f) })))
on('POST', '/sites/:id/floorplans', ({ params, body }) => {
  requireRoles('admin')
  const site = byId(w.sites, params.id)
  const form = body as unknown as { get?: (k: string) => unknown }
  const file = form.get?.('file') as File | null | undefined
  const name = String(form.get?.('name') ?? '').trim()
  if (!file || typeof file !== 'object') throw bad('file_required', 'file is required')
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) throw bad('invalid_file_type', 'only JPEG, PNG or WebP')
  if (file.size > 10 * 1024 * 1024) throw bad('file_too_large', 'file is larger than 10 MB')
  if (!name) throw bad('name_required', 'name is required')
  if ((pw.floorplans ?? []).filter((f) => f.site_id === site.id).length >= 20) throw new HttpError(409, 'too_many_floorplans', 'a site can have at most 20 floor plans')
  const id = newId()
  const ext = file.type === 'image/png' ? 'png' : file.type === 'image/webp' ? 'webp' : 'jpg'
  const f = { id, site_id: site.id, name, object_key: `sites/${site.id}/floorplan/${id}.${ext}`, content_type: file.type, width: 1200, height: 800, size_bytes: file.size, created_by: 'demo/admin', created_at: iso(now()) }
  ;(pw.floorplans ??= []).push(f)
  return { ...f, url: floorplanUrl(f) }
})
on('DELETE', '/sites/:id/floorplans/:floorplanId', ({ params }) => {
  requireRoles('admin')
  if (w.routes.some((r) => r.site_id === params.id && r.checkpoints.some((c) => c.floorplan_id === params.floorplanId))) {
    throw new HttpError(409, 'floorplan_in_use', 'checkpoints are placed on this floor plan; move them first')
  }
  byId(pw.floorplans ?? [], params.floorplanId)
  pw.floorplans = (pw.floorplans ?? []).filter((f) => f.id !== params.floorplanId)
  return null
})

// Users, tablet accounts (F1) — see mockPeople.ts.
registerPeopleMocks({
  on,
  world: w,
  fail: (status, code, msg, field) => {
    throw new HttpError(status, code, msg, field)
  },
  paged: (rows, total) => new Paged(rows, total),
})

// ── Adapter ──────────────────────────────────────────────────────────────────

/** Rows + columns of a JSON answer for CSV / XLSX exports. */
function table(data: unknown): { columns: string[]; rows: unknown[][] } {
  const list = (Array.isArray(data) ? data : ((data as { rows?: unknown[] })?.rows ?? [])) as Record<string, unknown>[]
  const columns = Array.from(new Set(list.flatMap((r) => Object.keys(r)))).filter((k) => !['photo_object_keys', 'selfie_object_key', 'photo_object_key'].includes(k))
  return { columns, rows: list.map((r) => columns.map((k) => r[k])) }
}

/** Paged lists (D-045): default page size per path. */
const PAGED: [RegExp, number, number][] = [
  [/^\/incidents\/?$/, 1000, 1000],
  [/^\/reports\/incidents\/?$/, 1000, 1000],
  [/^\/sos\/?$/, 200, 500],
  [/^\/defects\/?$/, 500, 1000],
  [/^\/visitors\/?$/, 1000, 1000],
]
const EXPORT_MAX = { csv: 50_000, xlsx: 50_000, pdf: 2_000 }

const adapter: AxiosAdapter = async (cfg: InternalAxiosRequestConfig) => {
  await new Promise((r) => setTimeout(r, 120 + Math.random() * 180)) // feel like a network
  const method = (cfg.method ?? 'get').toUpperCase()
  const path = (cfg.url ?? '').split('?')[0]
  const query = Object.fromEntries(Object.entries(cfg.params ?? {}).map(([k, v]) => [k, v == null ? undefined : String(v)])) as Params
  const body = typeof cfg.data === 'string' && cfg.data ? (JSON.parse(cfg.data) as Body) : ((cfg.data as Body) ?? {})
  const respond = (status: number, data: unknown, headers: Record<string, string> = {}): AxiosResponse =>
    ({ data, status, statusText: String(status), headers, config: cfg, request: {} }) as AxiosResponse

  for (const r of routes) {
    if (r.method !== method) continue
    const m = r.re.exec(path)
    if (!m) continue
    const params = Object.fromEntries(r.keys.map((k, i) => [k, decodeURIComponent(m[i + 1])]))
    try {
      const data = r.fn({ params, query, body })
      if (method !== 'GET') {
        recordAudit(method, path, params, body)
        persist()
      }
      if (data instanceof Blob) {
        const file = (data as Blob & { __file?: string }).__file ?? `demo${path.replace(/\//g, '-')}`
        return respond(200, data, { 'content-type': data.type, 'content-disposition': `attachment; filename="${file}"` })
      }
      if (query.format && query.format !== 'json') {
        // Exports (D-045): csv | xlsx on every report, pdf on the incident log only.
        const format = query.format as keyof typeof EXPORT_MAX
        const pdfOk = /^\/reports\/incidents\/?$/.test(path)
        if (!(format in EXPORT_MAX) || (format === 'pdf' && !pdfOk)) throw bad('invalid_format', pdfOk ? 'format must be csv, xlsx or pdf' : 'format must be csv or xlsx')
        const { columns, rows } = table(data)
        if (rows.length > EXPORT_MAX[format]) {
          throw bad('export_too_large', `the export has ${rows.length} rows; the limit for ${format} is ${EXPORT_MAX[format]} — narrow the date range or filters`)
        }
        const base = `demo${path.replace(/\//g, '-')}${query.from ? `-${query.from}` : query.month ? `-${query.month}` : ''}`
        const title = path.split('/').filter(Boolean).join(' ')
        const blob =
          format === 'xlsx'
            ? xlsxBlob(title, columns, rows, Object.entries(query).filter(([k, v]) => k !== 'format' && v) as [string, string][])
            : format === 'pdf'
              ? pdfBlob(`GARDA - ${title}`, rows.map((r) => r.map((v) => (v == null ? '' : String(v))).slice(0, 6).join(' | ')))
              : csvBlob(columns, rows)
        return respond(200, blob, { 'content-type': blob.type, 'content-disposition': `attachment; filename="${base}.${format}"` })
      }
      if (data instanceof WithStatus) return respond(data.status, data.data)
      if (data instanceof Paged) {
        return respond(200, data.rows, { 'x-total-count': String(data.total) })
      }
      if (Array.isArray(data)) {
        const paged = PAGED.find(([re]) => re.test(path))
        if (paged) {
          const [, def, max] = paged
          const limit = query.limit === undefined ? def : Number(query.limit)
          const offset = query.offset === undefined ? 0 : Number(query.offset)
          if (!Number.isInteger(limit) || limit < 1 || limit > max) throw bad('invalid_limit', `limit must be 1–${max}`)
          if (!Number.isInteger(offset) || offset < 0) throw bad('invalid_offset', 'offset must be ≥ 0')
          const page = data.slice(offset, offset + limit)
          return respond(200, page, { 'x-total-count': String(data.length), ...(offset + page.length < data.length ? { 'x-truncated': 'true' } : {}) })
        }
        return respond(200, data, { 'x-total-count': String(data.length) })
      }
      return respond(method === 'POST' && data !== null ? 201 : data === null ? 204 : 200, data)
    } catch (e) {
      if (e instanceof HttpError) {
        const extra = (e as HttpError & { reason?: string }).reason
        const err = Object.assign(new Error(e.msg), {
          isAxiosError: true,
          config: cfg,
          response: respond(e.status, { error: e.msg, code: e.code, ...(e.field ? { field: e.field } : {}), ...(extra ? { reason: extra } : {}) }),
        })
        throw err
      }
      throw e
    }
  }
  const err = Object.assign(new Error('demo: no handler'), { isAxiosError: true, config: cfg, response: respond(404, { error: `Demo mode has no handler for ${method} ${path}`, code: 'not_found' }) })
  throw err
}

const SECRET_KEYS = ['password', 'token', 'secret', 'pin', 'id_number']

function redact(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(redact)
  if (v && typeof v === 'object') {
    return Object.fromEntries(Object.entries(v as Record<string, unknown>).map(([k, x]) => [k, SECRET_KEYS.some((s) => k.toLowerCase().includes(s)) ? '[redacted]' : redact(x)]))
  }
  return v
}

/** Appends an audit row for a successful demo write (like the API's audit middleware). */
function recordAudit(method: string, path: string, params: Record<string, string>, body: Body) {
  const route = '/api/v1' + path.replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g, ':id')
  const segs = path.split('/').filter((s) => s && !/^[0-9a-f-]{36}$/.test(s))
  const roles = getUserRoles()
  const row: AuditRow = {
    id: uid(), user_id: `demo/${roles[0] ?? 'user'}`, realm: 'demo', actor: `demo.${roles[0] ?? 'user'}`, roles, action: `${method} ${route}`, method, route,
    resource_type: segs.slice(0, 2).join('.') || undefined, resource_id: Object.values(params)[0], params: Object.keys(params).length ? params : undefined,
    request_id: uid().slice(-12), summary: Object.keys(body).length ? redact(body) : undefined, ip: '127.0.0.1', user_agent: navigator.userAgent,
    status_code: method === 'POST' ? 201 : 200, created_at: iso(now()),
  }
  w.audit.push(row)
}

export function installDemoApi(client: AxiosInstance) {
  client.defaults.adapter = adapter
}
