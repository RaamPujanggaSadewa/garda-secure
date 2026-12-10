import { useId, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { apiGet } from '../../api/client'
import { TableSkeleton } from '../../components/LoadingSkeleton'
import { Badge, type Tone } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { ErrorState } from '../../components/ui/States'
import { useSite } from '../../context/site'
import { useAuth } from '../../hooks/useAuth'
import { useI18n } from '../../i18n/context'
import { formatBytes, formatDateTime } from '../../lib/time'
import { relativeTime } from './format'
import { SectionHeader } from './kit'
import { SystemUpdatePanel } from './SystemUpdateTab'
import type { SystemStatus } from '../../types'

const TONES: Record<SystemStatus['offsite']['state'], Tone> = { ok: 'green', stale: 'orange', failed: 'red', none: 'yellow', unknown: 'gray' }

function Card({ title, tone, state, value, children }: { title: string; tone?: Tone; state?: string; value: string; children: ReactNode }) {
  const id = useId()
  return (
    <div role="group" aria-labelledby={id} className="rounded-2xl border border-gray-200/80 bg-surface p-5 shadow-card">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={id} className="text-sm font-medium text-gray-700">{title}</h3>
        {state && <Badge tone={tone} dot>{state}</Badge>}
      </div>
      <p className="mt-2 text-lg font-semibold tabular-nums text-gray-900">{value}</p>
      <div className="mt-1 space-y-1 text-sm text-gray-600">{children}</div>
    </div>
  )
}

export function SystemStatusTab() {
  const { t, lang } = useI18n()
  const { site } = useSite()
  const auth = useAuth()
  const tz = site?.timezone ?? 'Asia/Jakarta'
  const { data, isLoading, error, refetch } = useQuery({ queryKey: ['system-status'], queryFn: () => apiGet<SystemStatus>('/system/status') })
  const [updateTarget, setUpdateTarget] = useState<string | undefined>()

  const now = Date.now()
  const ago = (iso: string) => relativeTime(iso, lang, now)
  const at = (iso: string) => `${formatDateTime(iso, tz, lang)} (${ago(iso)})`

  const cards = (s: SystemStatus) => {
    const { version, update, backup, offsite } = s
    return (
      <div className="grid gap-4 md:grid-cols-2">
        <Card title={t('sys.version')} value={version.running ?? t('sys.state.unknown')}>
          {!version.running && <p>{t('sys.versionUnreleased')}</p>}
        </Card>

        <Card
          title={t('sys.update')}
          tone={update.state === 'available' ? 'yellow' : update.state === 'current' ? 'green' : 'gray'}
          state={update.state === 'unknown' ? undefined : t(`sys.up.${update.state}`)}
          value={update.latest ?? t('sys.state.unknown')}
        >
          {update.reason && <p>{t(`sys.why.${update.reason}`)}</p>}
          {update.state === 'available' && <p>{t('sys.howToUpdate')}</p>}
          {update.checked_at && <p>{t('sys.checkedAt', { when: ago(update.checked_at) })}</p>}
        </Card>

        <Card title={t('sys.backup')} tone={TONES[backup.state]} state={t(`sys.state.${backup.state}`)} value={backup.last_success_at ? t('sys.lastSuccess', { when: ago(backup.last_success_at) }) : t('sys.noSuccess')}>
          {backup.last_success_at && <p>{formatDateTime(backup.last_success_at, tz, lang)}</p>}
          {backup.last_success_at && <p>{t(backup.includes_login_db ? 'sys.withLogin' : 'sys.withoutLogin', { size: formatBytes(backup.size_bytes) })}</p>}
          {backup.last_failure_at && <p className="text-danger">{t('sys.lastFailure', { when: at(backup.last_failure_at) })}</p>}
        </Card>

        <Card
          title={t('sys.offsite')}
          tone={TONES[offsite.state]}
          state={offsite.state === 'unknown' ? undefined : t(`sys.state.${offsite.state}`)}
          value={offsite.last_success_at ? t('sys.lastSuccess', { when: ago(offsite.last_success_at) }) : t(offsite.state === 'unknown' ? 'sys.state.unknown' : 'sys.noSuccess')}
        >
          {offsite.state === 'unknown' ? (
            <p>{t('sys.offsiteUnknown')}</p>
          ) : (
            <>
              {offsite.last_success_at && <p>{formatDateTime(offsite.last_success_at, tz, lang)}</p>}
              <p className={offsite.check_state === 'failed' ? 'text-danger' : offsite.check_state === 'stale' ? 'text-overdue' : undefined}>
                {t(`sys.check.${offsite.check_state}`, { when: offsite.check_last_success_at ? ago(offsite.check_last_success_at) : '' })}
              </p>
              <p>{t('sys.offsiteNote')}</p>
            </>
          )}
        </Card>
      </div>
    )
  }

  return (
    <>
      <SectionHeader title={t('sys.title')} description={t('sys.intro')} />
      {isLoading ? (
        <TableSkeleton />
      ) : error || !data ? (
        <ErrorState error={error} onRetry={() => refetch()} />
      ) : (
        <div className="space-y-4">
          {cards(data)}
          {data.update.state === 'available' && data.update.latest && auth.canStartUpdate() && !updateTarget && (
            <div>
              <Button variant="primary" size="sm" onClick={() => setUpdateTarget(data.update.latest)}>
                {t('sys.up.cta', { target: data.update.latest })}
              </Button>
            </div>
          )}
          {updateTarget && <SystemUpdatePanel target={updateTarget} onClose={() => setUpdateTarget(undefined)} />}
          <p className="text-sm text-gray-600">{t('sys.drill')}</p>
        </div>
      )}
    </>
  )
}
