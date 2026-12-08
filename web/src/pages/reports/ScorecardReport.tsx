import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Printer, Target } from 'lucide-react'
import apiClient, { apiGet } from '../../api/client'
import { TableSkeleton } from '../../components/LoadingSkeleton'
import { useToast } from '../../components/toast/context'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Field, FormError, Input } from '../../components/ui/Form'
import { Modal } from '../../components/ui/Modal'
import { Card, ErrorState, Notice, Toolbar } from '../../components/ui/States'
import { Table, type Column } from '../../components/ui/Table'
import { useI18n, type Key } from '../../i18n/context'
import { errorText } from '../../i18n/errors'
import { formatNumber, monthIn } from '../../lib/time'
import { addMonths, formatMonth } from './format'
import { MonthPicker } from './ReportKit'
import type { Scorecard, ScorecardSite, ScorecardTargets, Site } from '../../types'

type Measure = keyof ScorecardTargets

const MEASURES: { key: Measure; label: Key; hint: Key }[] = [
  { key: 'patrol_completion_pct', label: 'sc.patrolCompletion', hint: 'sc.patrolCompletionHint' },
  { key: 'schedule_compliance_pct', label: 'sc.scheduleCompliance', hint: 'sc.scheduleComplianceHint' },
  { key: 'attendance_pct', label: 'sc.attendance', hint: 'sc.attendanceHint' },
  { key: 'on_time_pct', label: 'sc.onTime', hint: 'sc.onTimeHint' },
  { key: 'sos_response_minutes', label: 'sc.sosResponse', hint: 'sc.sosResponseHint' },
]

const isTime = (m: Measure) => m === 'sos_response_minutes'

function useFormat() {
  const { t, lang } = useI18n()
  return (m: Measure, v: number | null) => {
    if (v === null) return '—'
    const n = formatNumber(v, lang, 1)
    return isTime(m) ? t('sc.minutes', { n }) : `${n}%`
  }
}

/** Difference to the month before; green when it moved the good way. */
function Change({ measure, current, previous }: { measure: Measure; current: number | null; previous: number | null }) {
  const { lang } = useI18n()
  if (current === null || previous === null) return <span className="text-gray-500">—</span>
  const d = Math.round((current - previous) * 10) / 10
  const good = isTime(measure) ? d < 0 : d > 0
  const tone = d === 0 ? 'text-gray-500' : good ? 'text-emerald-700' : 'text-red-700'
  return <span className={`tabular-nums ${tone}`}>{`${d > 0 ? '+' : ''}${formatNumber(d, lang, 1)}`}</span>
}

/** The response time covers answered alerts only: any unanswered one means not met. */
function Verdict({ measure, value, target, unanswered }: { measure: Measure; value: number | null; target: number | null; unanswered: number }) {
  const { t } = useI18n()
  if (target === null || (value === null && unanswered === 0)) return null
  const met = unanswered === 0 && value !== null && (isTime(measure) ? value <= target : value >= target)
  return (
    <>
      <Badge tone={met ? 'green' : 'red'}>{met ? t('sc.met') : t('sc.notMet')}</Badge>
      {unanswered > 0 && <span className="mt-1 block whitespace-nowrap text-xs text-red-700">{t('sc.unanswered', { n: unanswered })}</span>}
    </>
  )
}

function TargetsForm({ site, targets, onClose }: { site: Site; targets: ScorecardTargets; onClose: () => void }) {
  const { t, lang } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(MEASURES.map((m) => [m.key, String(targets[m.key] ?? '')])))
  const save = useMutation({
    mutationFn: () => {
      const body = Object.fromEntries(MEASURES.map((m) => [m.key, values[m.key] === '' ? null : Number(values[m.key])]))
      return apiClient.put('/reports/scorecard/targets', body, { params: { site_id: site.id } })
    },
    onSuccess: () => {
      toast.success(t('sc.saved'))
      qc.invalidateQueries({ queryKey: ['report-scorecard'] })
      onClose()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  return (
    <Modal
      open
      onClose={onClose}
      title={t('sc.targetsTitle')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form="sc-targets" disabled={save.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <form id="sc-targets" onSubmit={submit} className="space-y-4">
        <p className="text-sm text-gray-600">{t('sc.targetsIntro')}</p>
        {MEASURES.map((m) => (
          <Field key={m.key} label={t(isTime(m.key) ? 'sc.targetMax' : 'sc.targetMin', { measure: t(m.label) })}>
            <Input
              type="number"
              inputMode="decimal"
              step="0.1"
              min={isTime(m.key) ? 0.1 : 0}
              max={isTime(m.key) ? 1440 : 100}
              value={values[m.key]}
              onChange={(e) => setValues((v) => ({ ...v, [m.key]: e.target.value }))}
            />
          </Field>
        ))}
        <FormError message={save.error ? errorText(save.error, lang) : null} />
      </form>
    </Modal>
  )
}

/** Per-client SLA and compliance scorecard (TAQ-28): counts only, no guard is named. */
export function ScorecardReport({ site }: { site: Site }) {
  const { t, lang } = useI18n()
  const format = useFormat()
  const current = monthIn(site.timezone)
  const [month, setMonth] = useState(() => addMonths(current, -1))
  const [editing, setEditing] = useState(false)
  const valid = /^\d{4}-\d{2}$/.test(month)
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ['report-scorecard', site.id, month],
    queryFn: () => apiGet<Scorecard>('/reports/scorecard', { site_id: site.id, month }),
    enabled: valid,
  })

  const siteColumns: Column<ScorecardSite>[] = [
    { key: 'site', header: t('sc.location'), cell: (r) => <span className="font-medium text-gray-900">{r.site_name}</span> },
    ...MEASURES.map(
      (m): Column<ScorecardSite> => ({
        key: m.key,
        header: t(m.label),
        numeric: true,
        cell: (r) => (
          <span className="whitespace-nowrap">
            {format(m.key, r.current[m.key])}{' '}
            <span className="text-xs">
              <Change measure={m.key} current={r.current[m.key]} previous={r.previous[m.key]} />
            </span>
          </span>
        ),
      }),
    ),
  ]

  const head = 'px-4 py-2.5 text-xs font-semibold text-gray-600'
  const cell = 'px-4 py-3 text-right tabular-nums text-gray-800'
  const now = data?.total.current

  return (
    <div className="space-y-4">
      <Toolbar>
        <MonthPicker value={month} onChange={setMonth} current={current} />
        <div className="flex w-full flex-wrap gap-2 sm:ml-auto sm:w-auto">
          {data?.can_edit_targets && (
            <Button onClick={() => setEditing(true)}>
              <Target className="h-4 w-4" aria-hidden="true" />
              {t('sc.setTargets')}
            </Button>
          )}
          <Button variant="secondary" onClick={() => window.print()}>
            <Printer className="h-4 w-4" aria-hidden="true" />
            {t('p2.exp.print')}
          </Button>
        </div>
      </Toolbar>

      {error ? (
        <ErrorState error={error} onRetry={() => refetch()} />
      ) : isLoading || !data || !now ? (
        <TableSkeleton />
      ) : (
        <>
          <Card flush title={data.client?.name ?? t('sc.noClient')} description={t('sc.scope', { n: data.sites.length, month: formatMonth(data.month, lang) })}>
            <div className="overflow-x-auto" role="region" aria-label={t('sc.title')} tabIndex={0}>
              <table className="w-full text-sm">
                <thead className="bg-gray-50">
                  <tr>
                    <th scope="col" className={`${head} text-left`}>{t('sc.measure')}</th>
                    <th scope="col" className={`${head} text-right`}>{formatMonth(data.month, lang)}</th>
                    <th scope="col" className={`${head} text-right`}>{formatMonth(data.previous_month, lang)}</th>
                    <th scope="col" className={`${head} text-right`}>{t('sc.change')}</th>
                    <th scope="col" className={`${head} text-right`}>{t('sc.target')}</th>
                    <th scope="col" className={`${head} text-left`}>{t('sc.result')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-gray-100">
                  {MEASURES.map((m) => {
                    const value = now[m.key]
                    const previous = data.total.previous[m.key]
                    const target = data.targets[m.key]
                    return (
                      <tr key={m.key}>
                        <th scope="row" className="px-4 py-3 text-left font-medium text-gray-900">
                          {t(m.label)}
                          <span className="block text-xs font-normal text-gray-500">{t(m.hint)}</span>
                        </th>
                        <td className={`${cell} font-semibold`}>{format(m.key, value)}</td>
                        <td className={cell}>{format(m.key, previous)}</td>
                        <td className={cell}>
                          <Change measure={m.key} current={value} previous={previous} />
                        </td>
                        <td className={`${cell} whitespace-nowrap`}>{target === null ? '—' : `${isTime(m.key) ? '≤' : '≥'} ${format(m.key, target)}`}</td>
                        <td className="px-4 py-3">
                          <Verdict measure={m.key} value={value} target={target} unanswered={isTime(m.key) ? now.sos_alerts - now.sos_acknowledged : 0} />
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </Card>
          <p className="text-sm text-gray-600">{t('sc.counts', { sos: now.sos_alerts, answered: now.sos_acknowledged, breaches: now.sla_breaches })}</p>
          {MEASURES.every((m) => data.targets[m.key] === null) && <Notice>{t('sc.noTargets')}</Notice>}
          {data.sites.length > 1 && <Table columns={siteColumns} rows={data.sites} rowKey={(r) => r.site_id} caption={t('sc.perLocation')} />}
        </>
      )}
      {editing && data && <TargetsForm site={site} targets={data.targets} onClose={() => setEditing(false)} />}
    </div>
  )
}
