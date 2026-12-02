import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, MapPin, Siren } from 'lucide-react'
import apiClient from '../../api/client'
import { apiGetPage, flattenPages, nextOffset } from '../../api/paging'
import { FlagBadges } from '../../components/FlagBadges'
import { TableSkeleton } from '../../components/LoadingSkeleton'
import { Button } from '../../components/ui/Button'
import { EmptyState, ErrorState, Notice } from '../../components/ui/States'
import { useErrorToast, useToast } from '../../components/toast/context'
import { useI18n } from '../../i18n/context'
import { formatDateTime, formatTime, mapsUrl } from '../../lib/time'
import { fmtDuration, relTime, useNow } from '../patrol/format'
import { Segmented } from '../patrol/kit'
import type { Site, SosAlert } from '../../types'

type Filter = 'all' | 'unack'

/** History shown (WEB-10): the last 30 days; the API pages by 200 (`X-Total-Count`). */
const WINDOW_DAYS = 30
const PAGE = 20
const SERVER_PAGE = 200

export function SosTab({ site }: { site: Site }) {
  const { t, lang } = useI18n()
  const tz = site.timezone
  const qc = useQueryClient()
  const toast = useToast()
  const onError = useErrorToast()
  const now = useNow(15_000)
  const [filter, setFilter] = useState<Filter>('all')
  const [shown, setShown] = useState(PAGE)

  const { data, isLoading, error, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: ['sos', site.id, 'history'],
    queryFn: ({ pageParam }) => apiGetPage<SosAlert>('/sos', { site_id: site.id, limit: SERVER_PAGE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: nextOffset,
    // The banner already polls open alerts every 10 s; the history can be calmer.
    refetchInterval: 30_000,
  })

  const ack = useMutation({
    mutationFn: (id: string) => apiClient.post(`/sos/${id}/acknowledge`),
    onSuccess: () => {
      toast.success(t('sos.ackDone'))
      qc.invalidateQueries({ queryKey: ['sos'] })
      qc.invalidateQueries({ queryKey: ['dashboard', site.id] })
    },
    onError,
  })

  if (isLoading) return <TableSkeleton cols={3} />
  if (error) return <ErrorState error={error} onRetry={() => refetch()} />

  const since = now - WINDOW_DAYS * 86_400_000
  // Open alerts always count, however old; handled ones only within the window.
  const loaded = flattenPages(data?.pages).rows
  const all = loaded.filter((s) => !s.acknowledged_at || Date.parse(s.fired_at) >= since)
  // Older pages only matter while the oldest loaded alert is still inside the window.
  const oldest = loaded[loaded.length - 1]
  const canLoadOlder = !!hasNextPage && !!oldest && Date.parse(oldest.fired_at) >= since
  const unackCount = all.filter((s) => !s.acknowledged_at).length
  const filtered = filter === 'unack' ? all.filter((s) => !s.acknowledged_at) : all
  const rows = filtered.slice(0, shown)

  if (all.length === 0) return <EmptyState icon={Siren} title={t('ops.sos.emptyTitle')} message={t('ops.sos.emptyBody')} />

  return (
    <>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <Segmented<Filter>
          label={t('common.status')}
          hideLabel
          value={filter}
          onChange={(f) => {
            setFilter(f)
            setShown(PAGE)
          }}
          options={[
            { value: 'all', label: t('common.all'), count: all.length },
            { value: 'unack', label: t('ops.sos.filterUnack'), count: unackCount, tone: unackCount ? 'red' : undefined },
          ]}
        />
        <p className="text-xs text-gray-600">{t('sos.windowNote', { n: WINDOW_DAYS })}</p>
      </div>
      {unackCount > 0 && <Notice tone="warn">{t('ops.sos.unackHint')}</Notice>}
      {rows.length === 0 ? (
        <EmptyState icon={CheckCircle2} message={t('ops.sos.allHandled')} />
      ) : (
        <ul className="divide-y divide-gray-100 overflow-hidden rounded-2xl border border-gray-200/80 bg-surface shadow-card">
          {rows.map((s) => {
            const open = !s.acknowledged_at
            return (
              <li key={s.id} className={`flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4 ${open ? 'bg-red-50/60' : ''}`}>
                <span
                  className={`relative flex h-10 w-10 shrink-0 items-center justify-center rounded-xl ring-1 ${
                    open ? 'bg-red-600 text-sos-fg ring-red-600' : 'bg-emerald-50 text-emerald-600 ring-emerald-100'
                  }`}
                  aria-hidden="true"
                >
                  {open && <span className="absolute inset-0 animate-ping2 rounded-xl bg-red-500 opacity-40" />}
                  {open ? <Siren className="relative h-5 w-5" /> : <CheckCircle2 className="h-5 w-5" />}
                </span>
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-semibold text-gray-900">
                    {s.guard_name || '—'} <span className="font-normal text-gray-600">{t('ops.sos.pressed')}</span>
                  </p>
                  {(s.flags?.length ?? 0) > 0 && (
                    <div className="mt-1">
                      <FlagBadges flags={s.flags} />
                    </div>
                  )}
                  <p className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-gray-600">
                    <span>
                      {formatDateTime(s.fired_at, tz, lang)} · {relTime(s.fired_at, lang, now)}
                    </span>
                    {s.gps_lat != null && s.gps_lng != null ? (
                      <a
                        href={mapsUrl(s.gps_lat, s.gps_lng)}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 font-medium text-primary-700 hover:text-primary-800 hover:underline"
                      >
                        <MapPin className="h-3.5 w-3.5" aria-hidden="true" />
                        {t('common.openMap')}
                      </a>
                    ) : (
                      <span>{t('sos.noGps')}</span>
                    )}
                  </p>
                  {open && s.unverified_ack_at && (
                    <p className="mt-1 text-xs font-medium text-amber-800">
                      {t('ops.sos.unverifiedAck', { who: s.unverified_ack_by || '—', time: formatTime(s.unverified_ack_at, tz) })}
                    </p>
                  )}
                </div>
                {open ? (
                  <div className="flex items-center gap-3">
                    <span className="text-xs font-medium text-red-700">{t('ops.sos.waiting', { d: fmtDuration(now - Date.parse(s.fired_at), t) })}</span>
                    <Button variant="danger" size="sm" loading={ack.isPending && ack.variables === s.id} onClick={() => ack.mutate(s.id)}>
                      {t('sos.acknowledge')}
                    </Button>
                  </div>
                ) : (
                  <div className="text-right text-xs text-gray-600">
                    <p className="font-medium text-gray-700">{t('ops.sos.ackedBy', { who: s.acknowledged_by || '—' })}</p>
                    <p>
                      {formatTime(s.acknowledged_at, tz)} · {t('ops.sos.response', { d: fmtDuration(Date.parse(s.acknowledged_at!) - Date.parse(s.fired_at), t) })}
                    </p>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {filtered.length > rows.length ? (
        <div className="mt-4 flex justify-center">
          <Button variant="secondary" onClick={() => setShown((n) => n + PAGE)}>
            {t('common.showMore', { n: filtered.length - rows.length })}
          </Button>
        </div>
      ) : (
        canLoadOlder && (
          <div className="mt-4 flex justify-center">
            <Button variant="secondary" loading={isFetchingNextPage} onClick={() => void fetchNextPage().then(() => setShown((n) => n + PAGE))}>
              {t('p2.page.older')}
            </Button>
          </div>
        )
      )}
    </>
  )
}
