import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { apiGet } from '../../api/client'
import { Badge, type Tone } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Checkbox, Field, Input, Select } from '../../components/ui/Form'
import { Notice, Toolbar } from '../../components/ui/States'
import { Table, type Column } from '../../components/ui/Table'
import { translateMaybe, useI18n } from '../../i18n/context'
import { formatBytes, formatDateTime, localDateOf } from '../../lib/time'
import { signingLevel, type Level } from '../../lib/exportSigning'
import type { ExportAuditPage, ExportAuditRow, ExportKind, Site } from '../../types'

const PAGE_SIZE = 50
const KINDS: ExportKind[] = ['bundle', 'proof_pack', 'scheduled']

const levelTone: Record<Level, Tone> = { ok: 'green', info: 'gray', warn: 'orange' }
const resultTone: Record<ExportAuditRow['result'], Tone> = { ok: 'green', too_large: 'yellow', failed: 'red' }

/** Audit of what left the system (D-075): who took a chain export or proof pack, and how it was signed. */
export function ExportAuditReport({ site }: { site: Site }) {
  const { t, lang } = useI18n()
  const tz = site.timezone
  const [draft, setDraft] = useState({ actor: '', kind: '', system: false })
  const [applied, setApplied] = useState(draft)
  const [offset, setOffset] = useState(0)

  const { data, isLoading, isFetching, error, refetch } = useQuery({
    queryKey: ['export-audit', site.id, applied, offset],
    queryFn: () =>
      apiGet<ExportAuditPage>(`/sites/${site.id}/chain/exports`, {
        actor: applied.actor.trim(),
        kind: applied.kind,
        include_system: applied.system ? 'true' : undefined,
        limit: PAGE_SIZE,
        offset,
      }),
    placeholderData: keepPreviousData,
  })
  const rows = data?.rows ?? []
  const unsigned = rows.filter((r) => signingLevel(r) === 'warn')
  const label = (r: ExportAuditRow) => translateMaybe(lang, `xl.signing.${r.signing || 'unknown'}`, r.signing)

  const columns: Column<ExportAuditRow>[] = [
    { key: 'when', header: t('xl.when'), cell: (r) => <span className="whitespace-nowrap tabular-nums text-gray-800">{formatDateTime(r.created_at, tz, lang)}</span> },
    { key: 'actor', header: t('xl.actor'), cell: (r) => <span className="font-medium text-gray-900">{r.actor === 'system' ? t('xl.system') : r.actor}</span> },
    { key: 'kind', header: t('xl.kind'), cell: (r) => translateMaybe(lang, `xl.kind.${r.kind}`, r.kind) },
    {
      key: 'range',
      header: t('xl.range'),
      cell: (r) => (
        <span className="whitespace-nowrap font-mono text-xs tabular-nums text-gray-800">
          {localDateOf(r.range_from, tz)} – {localDateOf(new Date(new Date(r.range_to).getTime() - 1), tz)}
        </span>
      ),
    },
    { key: 'size', header: t('xl.size'), numeric: true, cell: (r) => (r.bytes > 0 ? formatBytes(r.bytes) : '—') },
    { key: 'result', header: t('xl.result'), cell: (r) => <Badge tone={resultTone[r.result]}>{translateMaybe(lang, `xl.result.${r.result}`, r.result)}</Badge> },
    {
      key: 'signing',
      header: t('xl.signing'),
      cell: (r) => {
        if (r.result !== 'ok') return <span className="text-gray-500">—</span>
        const level = signingLevel(r)
        const hint = level === 'warn' ? t('xl.signing.hint.warn') : r.signing === 'reused' || r.signing === 'stored' ? t(`xl.signing.hint.${r.signing}`) : ''
        return (
          <span className="block min-w-[10rem]">
            <Badge tone={levelTone[level]} dot>
              {label(r)}
            </Badge>
            {hint && <span className="mt-1 block text-xs text-gray-600">{hint}</span>}
          </span>
        )
      },
    },
  ]

  return (
    <div>
      <p className="mb-4 max-w-3xl text-sm leading-relaxed text-gray-700">{t('xl.intro')}</p>
      <Toolbar>
        <form
          className="flex w-full flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            setApplied(draft)
            setOffset(0)
          }}
        >
          <Field label={t('xl.actor')} className="w-48">
            <Input value={draft.actor} onChange={(e) => setDraft((d) => ({ ...d, actor: e.target.value }))} placeholder={t('xl.actorPh')} autoComplete="off" />
          </Field>
          <Field label={t('xl.kind')} className="w-52">
            <Select value={draft.kind} onChange={(e) => setDraft((d) => ({ ...d, kind: e.target.value }))}>
              <option value="">{t('xl.kindAll')}</option>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {t(`xl.kind.${k}`)}
                </option>
              ))}
            </Select>
          </Field>
          <Checkbox label={t('xl.includeSystem')} checked={draft.system} onChange={(e) => setDraft((d) => ({ ...d, system: e.target.checked }))} />
          <Button type="submit">{t('aud.apply')}</Button>
        </form>
      </Toolbar>
      {!applied.system && applied.kind !== 'scheduled' && <p className="mb-3 text-xs text-gray-600">{t('xl.onlySystem')}</p>}
      {unsigned.length > 0 && (
        <Notice tone="warn">
          <p role="status">{t('xl.warn', { n: unsigned.length, list: Array.from(new Set(unsigned.map(label))).join(', ') })}</p>
        </Notice>
      )}
      <Table
        columns={columns}
        rows={rows}
        rowKey={(r) => String(r.id)}
        isLoading={isLoading}
        error={error}
        onRetry={() => refetch()}
        empty={t('xl.empty')}
        caption={t('xl.title')}
        rowClassName={(r) => (signingLevel(r) === 'warn' ? 'bg-warn-bg/40' : '')}
      />
      {(offset > 0 || data?.has_more) && (
        <nav aria-label={t('aud.pages')} className="mt-4 flex items-center justify-between gap-3">
          <Button variant="secondary" disabled={offset === 0 || isFetching} onClick={() => setOffset((o) => Math.max(0, o - PAGE_SIZE))}>
            <ChevronLeft className="h-4 w-4" aria-hidden="true" />
            {t('aud.prev')}
          </Button>
          <span className="text-sm text-gray-700" aria-live="polite">
            {t('aud.page', { n: Math.floor(offset / PAGE_SIZE) + 1 })}
          </span>
          <Button variant="secondary" disabled={!data?.has_more || isFetching} onClick={() => setOffset((o) => o + PAGE_SIZE)}>
            {t('aud.next')}
            <ChevronRight className="h-4 w-4" aria-hidden="true" />
          </Button>
        </nav>
      )}
    </div>
  )
}
