import { lazy, Suspense, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation } from 'react-router-dom'
import {
  ArrowRight,
  CalendarX2,
  CheckCircle2,
  ClipboardCheck,
  ListChecks,
  ShieldAlert,
  Tablet,
  TimerOff,
  UserX,
  type LucideIcon,
} from 'lucide-react'
import { RequireSite } from '../components/RequireSite'
import { PushNudge } from '../components/PushNudge'
import { ActionStrip } from '../components/ui/ActionStrip'
import { Card, ErrorState } from '../components/ui/States'
import { Badge, Dot, SeverityBadge, StatusBadge } from '../components/ui/Badge'
import { buttonClass, type Tone } from '../components/ui/styles'
import { SegmentedBar } from './patrol/kit'
import { isGraphiteRoute } from '../lib/graphite'
import { apiGet } from '../api/client'
import { useAuth } from '../hooks/useAuth'
import { useSetupProgress } from '../hooks/useSetupProgress'
import { incidentTypeLabel, useI18n, type Key } from '../i18n/context'
import { addDays, formatDay, formatTime, todayIn } from '../lib/time'
import type { ComplianceReport, DailyAttendance, DashboardSummary, Device, Incident, LivePatrol, Site } from '../types'

// recharts is ~100 KB gzip: keep it out of the landing chunk (WEB-9).
const WeeklyChart = lazy(() => import('./dashboard/WeeklyChart'))

// ── small building blocks ────────────────────────────────────────────────────

interface KpiProps {
  label: string
  value: string | number
  to?: string
  progress?: number
}

/** One total: label, big mono number, a hairline progress bar when it is a ratio. Cells share dividers. */
function Kpi({ label, value, to, progress }: KpiProps) {
  const graphite = isGraphiteRoute(useLocation().pathname)
  const body = (
    <div className="group flex h-full flex-col px-4 py-3.5 sm:px-5">
      <p className="flex items-center justify-between text-sm font-medium text-gray-600">
        {label}
        {to && <ArrowRight className="h-4 w-4 text-gray-400 transition-colors group-hover:text-gray-700" strokeWidth={1.5} aria-hidden="true" />}
      </p>
      <p className="num mt-1 text-3xl font-medium text-gray-900">{value}</p>
      {progress !== undefined && (
        <div className="mt-3 h-1 overflow-hidden rounded-sm bg-gray-200">
          <div className={`h-full transition-[width] duration-700 ${graphite ? 'bg-gray-900' : 'bg-ok'}`} style={{ width: `${Math.min(100, progress)}%` }} />
        </div>
      )}
    </div>
  )
  return to ? (
    <Link to={to} className="block h-full focus:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary-500">
      {body}
    </Link>
  ) : (
    body
  )
}

interface ActionItem {
  id: string
  tone: Tone
  icon: LucideIcon
  title: string
  hint?: string
  to: string
  cta: string
}

// Icon ink per urgency: no tile, no tint (TAQ-49).
const actionInk: Record<string, string> = {
  red: 'text-danger',
  orange: 'text-overdue',
  yellow: 'text-warn',
  blue: 'text-gray-900',
  purple: 'text-gray-900',
  gray: 'text-gray-500',
  green: 'text-ok',
}

function SetupCallout() {
  const { t } = useI18n()
  const s = useSetupProgress()
  if (!s.enabled || s.isLoading || s.complete || !s.next) return null
  const NextIcon = s.next.icon
  // One compact line. The next step is the button itself; the full checklist
  // stays in the sidebar card and /setup.
  return (
    <ActionStrip
      icon={ListChecks}
      title={
        <>
          {t('setup.cardTitle', { site: s.site?.name ?? '' })}{' '}
          <span className="num whitespace-nowrap font-normal text-gray-500">
            {s.done}/{s.total}
          </span>
        </>
      }
      action={
        <Link to={s.next.to} className={buttonClass('secondary', 'sm', 'self-start sm:self-auto')}>
          <NextIcon className="h-3.5 w-3.5" aria-hidden="true" />
          {t(s.next.cta)}
        </Link>
      }
    />
  )
}

/** Buttons in one column of a list share one width, so they line up whatever the label. */
const ROW_ACTION = 'w-24 shrink-0 justify-center'

// ── the page ─────────────────────────────────────────────────────────────────

function Today({ site }: { site: Site }) {
  const { t, lang } = useI18n()
  const { can } = useAuth()
  const tz = site.timezone || 'Asia/Jakarta'
  const today = todayIn(tz)

  const summary = useQuery({
    queryKey: ['dashboard', site.id],
    queryFn: () => apiGet<DashboardSummary>('/dashboard/summary', { site_id: site.id }),
    refetchInterval: 30_000,
  })
  const daily = useQuery({
    queryKey: ['attendance-daily', site.id, today],
    queryFn: () => apiGet<DailyAttendance>('/attendance/daily', { site_id: site.id, date: today }),
    refetchInterval: 60_000,
  })
  // A shift belongs to the day it starts on, so a night shift that is still
  // running after midnight is in yesterday's list.
  const yesterday = addDays(today, -1)
  const dailyBefore = useQuery({
    queryKey: ['attendance-daily', site.id, yesterday],
    queryFn: () => apiGet<DailyAttendance>('/attendance/daily', { site_id: site.id, date: yesterday }),
    refetchInterval: 60_000,
  })
  const live = useQuery({
    queryKey: ['patrol-live', site.id],
    queryFn: () => apiGet<LivePatrol[]>('/patrol/live', { site_id: site.id }),
    enabled: can('viewPatrol'),
    refetchInterval: 10_000,
  })
  const incidents = useQuery({
    queryKey: ['incidents', site.id, 'recent'],
    queryFn: () => apiGet<Incident[]>('/incidents', { site_id: site.id, from: addDays(today, -6), to: today }),
    enabled: can('viewIncidents'),
    refetchInterval: 60_000,
  })
  // Scheduled patrols not started today (D-038): one small report request.
  const compliance = useQuery({
    queryKey: ['report-compliance', site.id, today, today],
    queryFn: () => apiGet<ComplianceReport>('/reports/patrol-compliance', { site_id: site.id, from: today, to: today }),
    enabled: can('manageIncidents'),
    refetchInterval: 120_000,
  })
  const devices = useQuery({
    queryKey: ['devices'],
    queryFn: () => apiGet<Device[]>('/devices'),
    enabled: can('viewSetup'),
  })

  const s = summary.data
  const now = Date.now()

  const onDuty = useMemo(
    () =>
      [...(dailyBefore.data?.rows ?? []), ...(daily.data?.rows ?? [])].filter(
        (r) => Date.parse(r.shift_start) <= now && now < Date.parse(r.shift_end)
      ),
    [dailyBefore.data, daily.data, now]
  )

  const actions: ActionItem[] = []
  for (const p of live.data ?? []) {
    for (const cp of p.progress.checkpoints.filter((c) => c.status === 'overdue')) {
      actions.push({
        id: `overdue-${p.progress.session.id}-${cp.id}`, tone: 'orange', icon: TimerOff,
        title: t('today.act.overdue', { cp: cp.name }), hint: t('today.act.overdueHint', { guard: p.guard_name, route: p.progress.route_name }),
        to: '/patrol', cta: t('today.act.view'),
      })
    }
  }
  const missed = compliance.data?.totals?.missed ?? 0
  if (missed > 0) {
    const routes = Array.from(new Set((compliance.data?.rows ?? []).filter((r) => r.missed > 0).map((r) => r.route_name))).join(', ')
    actions.push({
      id: 'missed-patrols', tone: 'orange', icon: CalendarX2, title: t('p2.dash.missed', { n: missed }), hint: routes,
      to: '/reports?tab=compliance', cta: t('today.act.view'),
    })
  }
  if (s && s.absent_today > 0) {
    actions.push({ id: 'absent', tone: 'red', icon: UserX, title: t('today.act.absent', { n: s.absent_today }), to: '/attendance', cta: t('today.act.view') })
  }
  if (s && s.attendance_pending_review > 0 && can('reviewAttendance')) {
    actions.push({ id: 'review', tone: 'purple', icon: ClipboardCheck, title: t('today.act.review', { n: s.attendance_pending_review }), to: '/attendance?tab=review', cta: t('today.act.review.cta') })
  }
  for (const i of (incidents.data ?? []).filter((x) => x.status !== 'resolved' && (x.severity === 'high' || x.severity === 'critical'))) {
    actions.push({
      id: `inc-${i.id}`, tone: i.severity === 'critical' ? 'red' : 'orange', icon: ShieldAlert,
      title: t('today.act.incident', { severity: t(`severity.${i.severity}` as Key), type: incidentTypeLabel(lang, i.type) }),
      hint: [i.location, i.guard_name].filter(Boolean).join(' · '), to: '/incidents', cta: t('today.act.view'),
    })
  }
  const pendingDevices = (devices.data ?? []).filter((d) => d.status === 'pending').length
  if (pendingDevices > 0) {
    actions.push({ id: 'devices', tone: 'blue', icon: Tablet, title: t('today.act.device', { n: pendingDevices }), to: '/settings?tab=devices', cta: t('today.act.approve') })
  }

  const weekly = (s?.weekly_attendance ?? []).map((d) => ({ ...d, label: formatDay(d.date, lang, false).replace(/ \d{4}$/, '') }))
  // Text alternative of the chart for screen readers.
  const weeklySummary = weekly.map((d) => `${d.label} ${d.present}/${d.late}/${d.absent}`).join(', ')
  const loadingTop = summary.isLoading || !s
  const kpiCount = 1 + Number(can('viewPatrol')) + Number(can('viewIncidents')) + Number(can('viewDefects'))
  const canAct = can('manageIncidents') || can('reviewAttendance') || can('viewSetup')

  if (summary.error) return <ErrorState error={summary.error} onRetry={() => summary.refetch()} />

  return (
    <>
      {/* Header: one line. The site is in the picker above, so only the date. */}
      <div className="mb-4 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h1 className="text-2xl font-semibold tracking-tight text-gray-900">
          {t('nav.today')} <span className="ml-1 text-sm font-normal tracking-normal text-gray-500">{formatDay(today, lang)}</span>
        </h1>
        <span className="inline-flex items-center gap-2 text-xs font-medium text-gray-600">
          <Dot tone="green" pulse />
          {t('today.live')}
        </span>
      </div>

      <SetupCallout />
      <PushNudge />

      {/* Needs attention: first, before any total */}
      <Card className="mb-4 mt-4" title={t(canAct ? 'today.needsAction' : 'today.highlights')} flush>
        {actions.length === 0 ? (
          <div className="flex items-center gap-3 px-5 py-6 text-sm text-gray-600">
            <CheckCircle2 className="h-5 w-5 text-ok" strokeWidth={1.5} aria-hidden="true" />
            {t('today.allClear')}
          </div>
        ) : (
          <ul className="divide-y divide-gray-100">
            {actions.map((a) => (
              <li key={a.id} className="flex items-center gap-3 px-5 py-2.5">
                <a.icon className={`h-4 w-4 shrink-0 ${actionInk[a.tone]}`} strokeWidth={1.5} aria-hidden="true" />
                <p className="min-w-0 flex-1 truncate text-sm text-gray-900">
                  <span className="font-medium">{a.title}</span>
                  {a.hint && <span className="text-gray-500"> · {a.hint}</span>}
                </p>
                <Link to={a.to} className={buttonClass('secondary', 'sm', ROW_ACTION)}>
                  {a.cta}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Card>

      {/* Totals */}
      <div className="overflow-hidden rounded-xl border border-gray-200 bg-surface" role="group" aria-label={t('today.totals')}>
        <div className={`-mb-px -mr-px grid grid-cols-2 [&>*]:border-b [&>*]:border-r [&>*]:border-gray-200 ${kpiCount >= 4 ? 'xl:grid-cols-4' : 'xl:grid-cols-3'}`}>
          {loadingTop ? (
            Array.from({ length: 4 }).map((_, i) => <div key={i} className="h-[92px] animate-pulse bg-gray-100/60" />)
          ) : (
            <>
              <Kpi
                label={t('today.kpi.attendance')}
                value={s.shifts_today ? `${s.attended_today}/${s.shifts_today}` : '—'}
                to="/attendance"
                progress={s.shifts_today ? (s.attended_today / s.shifts_today) * 100 : 0}
              />
              {can('viewPatrol') && (
                <Kpi label={t('today.kpi.patrols')} value={s.active_patrols} to="/patrol" />
              )}
              {can('viewIncidents') && (
                <Kpi
                  label={t('today.kpi.incidents')}
                  value={s.open_incidents}
                  to="/incidents"
                />
              )}
              {can('viewDefects') && (
                <Kpi label={t('today.kpi.defects')} value={s.open_defects} to="/incidents?tab=defects" />
              )}
            </>
          )}
        </div>
      </div>

      <div className="mt-4 grid grid-cols-1 gap-4 xl:grid-cols-3">
        <div className="space-y-4 xl:col-span-2">
          {/* Live patrols */}
          {can('viewPatrol') && (
            <Card
              title={t('today.livePatrols')}
              actions={
                <Link to="/patrol" className="text-sm font-medium text-primary-600 hover:text-primary-700">
                  {t('today.viewAll')}
                </Link>
              }
            >
              {(live.data ?? []).length === 0 ? (
                <p className="text-sm text-gray-500">{t('today.livePatrolsEmpty')}</p>
              ) : (
                <div className="grid gap-3 md:grid-cols-2">
                  {(live.data ?? []).map((p) => {
                    const next = p.progress.next_index !== undefined ? p.progress.checkpoints[p.progress.next_index] : undefined
                    const overdue = p.progress.checkpoints.some((c) => c.status === 'overdue')
                    return (
                      <div key={p.progress.session.id} className="rounded-xl border border-gray-200/80 px-4 py-3">
                        <div className="flex items-center justify-between gap-2">
                          <p className="min-w-0 truncate text-sm">
                            <span className="font-medium text-gray-900">{p.guard_name}</span>
                            <span className="text-gray-500"> · {p.progress.route_name}</span>
                          </p>
                          {overdue && <StatusBadge status="overdue" />}
                        </div>
                        <div className="mt-2.5">
                          <SegmentedBar checkpoints={p.progress.checkpoints} label={t('today.checkpoints', { a: p.progress.scanned, n: p.progress.total })} />
                        </div>
                        <p className="mt-2 truncate text-xs text-gray-500">
                          <span className="num text-gray-700">{p.progress.scanned}/{p.progress.total}</span>
                          {next && <> · {t('today.next', { cp: next.name })}</>}
                        </p>
                      </div>
                    )
                  })}
                </div>
              )}
            </Card>
          )}

          {/* On duty */}
          <Card
            title={t('today.onDuty')}
            flush
            actions={
              <Link to="/attendance" className="text-sm font-medium text-primary-600 hover:text-primary-700">
                {t('today.viewAll')}
              </Link>
            }
          >
            {daily.isLoading ? (
              <div className="p-5">
                <div className="h-24 animate-pulse rounded-xl bg-gray-100" />
              </div>
            ) : onDuty.length === 0 ? (
              <p className="px-5 py-6 text-sm text-gray-500">{t('today.onDutyEmpty')}</p>
            ) : (
              <ul className="divide-y divide-gray-100">
                {onDuty.map((r) => (
                  <li key={r.shift_id} className="flex items-center gap-3 px-5 py-2.5">
                    <p className="min-w-0 flex-1 truncate text-sm font-medium text-gray-900">{r.guard_name}</p>
                    <span className="num shrink-0 text-xs text-gray-500" title={t('today.shift', { start: formatTime(r.shift_start, tz), end: formatTime(r.shift_end, tz) })}>
                      {r.clock_in_at ? formatTime(r.clock_in_at, tz) : `${formatTime(r.shift_start, tz)}–${formatTime(r.shift_end, tz)}`}
                    </span>
                    {r.status === 'pending' ? <Badge tone="gray" dot>{t('today.notIn')}</Badge> : <StatusBadge status={r.status} />}
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>

        <div className="space-y-4">
          {can('viewIncidents') && (
            <Card
              title={t('today.recentIncidents')}
              flush
              actions={
                <Link to="/incidents" className="text-sm font-medium text-primary-600 hover:text-primary-700">
                  {t('today.viewAll')}
                </Link>
              }
            >
              {(incidents.data ?? []).length === 0 ? (
                <p className="px-5 py-6 text-sm text-gray-500">{t('today.recentIncidentsEmpty')}</p>
              ) : (
                <ul className="divide-y divide-gray-100">
                  {(incidents.data ?? []).slice(0, 5).map((i) => (
                    <li key={i.id} className="flex items-center gap-2 px-5 py-2.5">
                      <p className="min-w-0 flex-1 truncate text-sm">
                        <span className="font-medium text-gray-900">{incidentTypeLabel(lang, i.type)}</span>
                        {i.location && <span className="text-gray-500"> · {i.location}</span>}
                      </p>
                      <SeverityBadge severity={i.severity} />
                    </li>
                  ))}
                </ul>
              )}
            </Card>
          )}

          <Card title={t('today.weekly')}>
            <div className="h-44" role="img" aria-label={`${t('today.weekly')}: ${weeklySummary}`}>
              <Suspense fallback={<div className="h-full w-full animate-pulse rounded-xl bg-gray-100" />}>
                <WeeklyChart data={weekly} />
              </Suspense>
            </div>
            <div className="mt-3 flex items-center justify-center gap-4 text-xs text-gray-600">
              <span className="inline-flex items-center gap-1.5"><span className="h-2 w-2 rounded-sm bg-action" aria-hidden="true" />{t('status.present')}</span>
              <span className="inline-flex items-center gap-1.5"><span className="h-2 w-2 rounded-sm bg-strong" aria-hidden="true" />{t('status.late')}</span>
              <span className="inline-flex items-center gap-1.5"><span className="h-2 w-2 rounded-sm bg-danger" aria-hidden="true" />{t('status.absent')}</span>
            </div>
          </Card>
        </div>
      </div>
    </>
  )
}

export default function Dashboard() {
  return <RequireSite>{(site) => <Today site={site} />}</RequireSite>
}
