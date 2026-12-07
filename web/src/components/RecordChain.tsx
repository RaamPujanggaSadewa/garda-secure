import { useQuery } from '@tanstack/react-query'
import { Clock, HelpCircle, Link2, TriangleAlert, Unlink, type LucideIcon } from 'lucide-react'
import { apiGet } from '../api/client'
import { translateMaybe, useI18n } from '../i18n/context'
import { formatDateTime } from '../lib/time'
import type { ChainState, RecordCheck, RecordChainView } from '../types'
import { Copyable, Row } from './ui/Evidence'

// What the server says about one record's place in the hash chain (D-086). The
// server checks its own data, so nothing here is worded or styled as proof:
// "signed" is neutral, and says so when the server has no pinned key.
const NEUTRAL = 'bg-gray-100 text-gray-800 ring-gray-300'
const STATES: Record<ChainState, { icon: LucideIcon; cls: string }> = {
  signed: { icon: Link2, cls: NEUTRAL },
  unsigned: { icon: Clock, cls: NEUTRAL },
  not_checked: { icon: HelpCircle, cls: 'bg-amber-50 text-amber-800 ring-amber-300' },
  no_entry: { icon: Unlink, cls: 'bg-amber-50 text-amber-800 ring-amber-300' },
  mismatch: { icon: TriangleAlert, cls: 'bg-red-50 text-red-800 ring-red-600' },
}

const known = (s: string): ChainState => (s in STATES ? (s as ChainState) : 'not_checked')

const labelKey = (state: ChainState, trust?: RecordChainView['trust']) =>
  state === 'signed' && trust !== 'pinned' ? ('ev.chain.state.signed_unpinned' as const) : (`ev.chain.state.${state}` as const)

function StateLine({ state, trust }: { state: ChainState; trust?: RecordChainView['trust'] }) {
  const { t } = useI18n()
  const { icon: Icon, cls } = STATES[state]
  return (
    <p className={`inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-sm ring-1 ring-inset ${cls} ${state === 'mismatch' ? 'font-bold' : 'font-medium'}`}>
      <Icon className="h-4 w-4 shrink-0" strokeWidth={1.5} aria-hidden="true" />
      {t(labelKey(state, trust))}
    </p>
  )
}

function Reason({ check }: { check: RecordCheck }) {
  const { lang } = useI18n()
  const reason = check.reason ?? (check.state === 'no_entry' ? 'no_entry' : undefined)
  const keys = [reason && `ev.chain.reason.${reason}`, check.origin === 'backfill' && 'ev.chain.backfill']
  return keys.map((key) => {
    const text = key ? translateMaybe(lang, key, '') : ''
    return text ? (
      <p key={String(key)} className="mt-1 text-xs text-gray-700">
        {text}
      </p>
    ) : null
  })
}

function EntryRows({ check, tz }: { check: RecordCheck; tz: string }) {
  const { t, lang } = useI18n()
  if (!check.entry_hash) return null
  const time = (iso: string) => <span className="num text-xs">{formatDateTime(iso, tz, lang)}</span>
  return (
    <dl className="mt-1 divide-y divide-gray-200/70">
      <Row label={t('ev.chain.hash')}>
        <Copyable value={check.entry_hash} what={t('ev.chain.hash')} />
      </Row>
      <Row label={t('ev.chain.seq')}>
        <span className="num text-xs">{check.seq}</span>
      </Row>
      {check.chained_at && <Row label={t('ev.chain.at')}>{time(check.chained_at)}</Row>}
      {check.signed_at && <Row label={t('ev.chain.signedAt')}>{time(check.signed_at)}</Row>}
      <Row label={t('ev.chain.entries')}>
        <span className="num text-xs">{check.entries}</span>
        {(check.entries ?? 0) > 1 && <span className="mt-0.5 block text-xs text-gray-700">{t('ev.chain.rechained')}</span>}
      </Row>
    </dl>
  )
}

/** The chain check of one record, shown inside its Evidence block. */
export function RecordChain({ path, timezone, version }: { path: string; timezone: string; version?: string }) {
  const { t, lang } = useI18n()
  const { data, isFetching, isError, refetch } = useQuery({
    queryKey: ['record-chain', path, version],
    queryFn: () => apiGet<RecordChainView>(path),
    // Never show an earlier answer as the current one: no cache, "checking" while fetching.
    gcTime: 0,
    staleTime: 0,
    refetchOnMount: 'always',
  })

  let body
  if (isFetching) {
    body = <p className="text-sm text-gray-600">{t('ev.chain.checking')}</p>
  } else if (isError || !data) {
    body = (
      <>
        <StateLine state="not_checked" />
        <p className="mt-1 text-xs text-gray-700">
          {t('ev.chain.unavailable')}{' '}
          <button type="button" className="font-medium underline" onClick={() => refetch()}>
            {t('app.retry')}
          </button>
        </p>
      </>
    )
  } else {
    const state = known(data.state)
    const worst = [data.record, ...data.amendments].find((c) => known(c.state) === state) ?? data.record
    body = (
      <>
        <div role={state === 'mismatch' ? 'alert' : undefined}>
          <StateLine state={state} trust={data.trust} />
          <Reason check={worst} />
        </div>
        <EntryRows check={data.record} tz={timezone} />
        <dl>
          <Row label={t('ev.chain.checkedAt')}>
            <span className="num text-xs">{formatDateTime(data.checked_at, timezone, lang)}</span>
          </Row>
        </dl>
        {data.amendments.length > 0 && (
          <ul className="mt-2 space-y-2">
            {data.amendments.map((a, i) => (
              <li key={a.record_id} className="border-t border-gray-200 pt-2">
                <p className="text-xs font-semibold text-gray-900">{t('ev.chain.amendment', { n: i + 1 })}</p>
                <p className={`text-xs ${a.state === 'mismatch' ? 'font-bold text-red-800' : 'text-gray-700'}`}>{t(labelKey(known(a.state), data.trust))}</p>
                <EntryRows check={a} tz={timezone} />
              </li>
            ))}
          </ul>
        )}
      </>
    )
  }

  return (
    <div className="border-t border-gray-200 py-2">
      <h4 className="mb-1.5 text-xs font-semibold text-gray-900">{t('ev.chain.title')}</h4>
      {body}
      <p className="mt-2 text-xs text-gray-600">{t('ev.chain.note')}</p>
    </div>
  )
}
