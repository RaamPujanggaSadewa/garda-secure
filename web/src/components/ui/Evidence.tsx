import { useState, type ReactNode } from 'react'
import { Check, Copy, Stamp } from 'lucide-react'
import { useI18n } from '../../i18n/context'
import { FlagBadges } from '../FlagBadges'

function Copyable({ value, what }: { value: string; what: string }) {
  const { t } = useI18n()
  const [done, setDone] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setDone(true)
      window.setTimeout(() => setDone(false), 2000)
    } catch {
      setDone(false)
    }
  }
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <span className="num min-w-0 break-all text-xs text-gray-900">{value}</span>
      <button
        type="button"
        onClick={copy}
        aria-label={t('ev.copy', { what })}
        className="inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-medium text-gray-700 hover:bg-gray-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
      >
        {done ? <Check className="h-3.5 w-3.5" strokeWidth={1.5} aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" strokeWidth={1.5} aria-hidden="true" />}
        <span aria-live="polite">{done ? t('ev.copied') : t('ev.copyShort')}</span>
      </button>
    </span>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 py-1.5">
      <dt className="w-28 shrink-0 text-xs text-gray-500">{label}</dt>
      <dd className="min-w-0 flex-1 text-sm text-gray-900">{children}</dd>
    </div>
  )
}

/**
 * Evidence block of a record (TAQ-48): reference (hash or record id) in mono with copy,
 * time, device, GPS and the plausibility flags inline, plus a "Verified" seal when the
 * record is known to be verified. Shown open in detail drawers; FlagBadges stay in table rows.
 */
export function Evidence({
  hash,
  id,
  at,
  device,
  gps,
  flags,
  verified = false,
}: {
  hash?: string
  id?: string
  at?: string
  device?: string
  gps?: string | null
  flags?: string[] | null
  verified?: boolean
}) {
  const { t } = useI18n()
  const ref = hash ?? id
  return (
    <section aria-label={t('ev.title')} className="rounded-xl border border-gray-200 bg-surface px-4 py-2">
      <div className="flex items-center justify-between gap-2 border-b border-gray-200 py-2">
        <h3 className="text-sm font-semibold text-gray-900">{t('ev.title')}</h3>
        {verified && (
          <span className="inline-flex items-center gap-1 rounded-md bg-ok-bg px-2 py-0.5 text-xs font-medium text-ok ring-1 ring-inset ring-ok/25">
            <Stamp className="h-3.5 w-3.5" strokeWidth={1.5} aria-hidden="true" />
            {t('ev.verified')}
          </span>
        )}
      </div>
      <dl className="divide-y divide-gray-200/70">
        {ref && (
          <Row label={hash ? t('ev.hash') : t('ev.id')}>
            <Copyable value={ref} what={hash ? t('ev.hash') : t('ev.id')} />
          </Row>
        )}
        {at && (
          <Row label={t('ev.time')}>
            <span className="num text-xs">{at}</span>
          </Row>
        )}
        {device && (
          <Row label={t('ev.device')}>
            <span className="num text-xs">{device}</span>
          </Row>
        )}
        {gps && (
          <Row label={t('ev.gps')}>
            <span className="num text-xs">{gps}</span>
          </Row>
        )}
        {flags && flags.length > 0 && (
          <Row label={t('ev.flags')}>
            <FlagBadges flags={flags} />
          </Row>
        )}
      </dl>
    </section>
  )
}
