/**
 * Web-driven system update panel (TAQ-37 Part 2 PR 5, D-118). Visible only
 * when `useAuth().canStartUpdate()` — platform-admin + fresh OTP; the host
 * agent (D-114) runs every step on the server, this page only subscribes to
 * its progress stream.
 *
 * Flow:
 *   1. open     -> POST /system/update/plan {target}
 *   2. SSE line -> state: 'planned'  => surface Apply button
 *   3. Apply    -> POST /system/update/apply {request_id}
 *   4. SSE line -> pulling / verifying / backing_up / applying …
 *   5. SSE line -> terminal (applied, rolled_back, failed_*, needs_human)
 *      stream closes on terminal line, client disconnect, or 30-min timeout.
 */
import { useEffect, useRef, useState } from 'react'
import { AxiosError } from 'axios'
import { AlertTriangle, CheckCircle2, Loader2, ShieldAlert, X } from 'lucide-react'
import apiClient, { apiErrorCode, apiErrorStatus } from '../../api/client'
import { isTerminal, openUpdateStream, type UpdateStreamError } from '../../api/updateStream'
import { Button } from '../../components/ui/Button'
import { useI18n, type Key } from '../../i18n/context'
import type { SystemUpdateApply, SystemUpdateEvent, SystemUpdatePlan, SystemUpdateState } from '../../types'

interface Props {
  target: string
  onClose: () => void
}

type PanelError = { kind: 'forbidden' | 'stale' | 'generic'; detail?: string }

const STATE_TEXT_TONE: Record<string, string> = {
  applied: 'text-emerald-700',
  rolled_back: 'text-amber-700',
  failed_pull: 'text-red-700',
  failed_verify: 'text-red-700',
  failed_backup: 'text-red-700',
  needs_human: 'text-red-700',
  update_in_progress: 'text-amber-700',
}

export function SystemUpdatePanel({ target, onClose }: Props) {
  const { t } = useI18n()
  const [requestId, setRequestId] = useState<string | undefined>()
  const [events, setEvents] = useState<SystemUpdateEvent[]>([])
  const [error, setError] = useState<PanelError | undefined>()
  const [streaming, setStreaming] = useState(false)
  const [closed, setClosed] = useState(false)
  const [applying, setApplying] = useState(false)
  const closeStreamRef = useRef<(() => void) | undefined>(undefined)

  // Plan on open. Close the stream on unmount.
  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const { data } = await apiClient.post<SystemUpdatePlan>('/system/update/plan', { target })
        if (cancelled) return
        setRequestId(data.request_id)
        setStreaming(true)
        closeStreamRef.current = openUpdateStream(data.request_id, {
          onEvent: (ev) => setEvents((prev) => [...prev, ev]),
          onError: (err) => setError(mapStreamError(err)),
          onClose: () => {
            setStreaming(false)
            setClosed(true)
          },
        })
      } catch (err) {
        if (!cancelled) setError(mapAxiosError(err))
      }
    })()
    return () => {
      cancelled = true
      closeStreamRef.current?.()
    }
    // target is stable for the lifetime of the panel.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const last = events[events.length - 1]
  const planned = events.some((e) => e.state === 'planned')
  const terminal = last ? isTerminal(last.state) : false

  const apply = async () => {
    if (!requestId || applying) return
    setApplying(true)
    try {
      await apiClient.post<SystemUpdateApply>('/system/update/apply', { request_id: requestId })
    } catch (err) {
      setError(mapAxiosError(err))
      setApplying(false)
    }
  }

  return (
    <section aria-label={t('sys.up.prepare')} className="mt-6 rounded-2xl border border-gray-200/80 bg-surface p-5 shadow-card">
      <header className="mb-3 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="text-base font-semibold text-gray-900">{t('sys.up.prepare')}</h3>
          <p className="mt-0.5 text-sm text-gray-600">{t('sys.up.prepareBlurb', { target })}</p>
        </div>
        <button
          type="button"
          onClick={() => {
            closeStreamRef.current?.()
            onClose()
          }}
          aria-label={t('common.close')}
          className="rounded-md p-1 text-gray-500 hover:bg-gray-100 hover:text-gray-900"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </header>

      {error && <ErrorBanner err={error} onClose={onClose} />}

      {!error && (
        <>
          <Timeline events={events} streaming={streaming} />
          <footer className="mt-4 flex flex-wrap items-center justify-end gap-2">
            <Button variant="secondary" size="sm" onClick={onClose} disabled={applying && !closed}>
              {t('sys.up.cancel')}
            </Button>
            {planned && !applying && !terminal && (
              <Button variant="primary" size="sm" onClick={apply} loading={applying}>
                {t('sys.up.apply')}
              </Button>
            )}
            {applying && !terminal && (
              <Button variant="primary" size="sm" disabled loading>
                {t('sys.up.applying')}
              </Button>
            )}
          </footer>
        </>
      )}
    </section>
  )
}

function Timeline({ events, streaming }: { events: SystemUpdateEvent[]; streaming: boolean }) {
  const { t } = useI18n()
  if (events.length === 0) {
    return (
      <div className="flex items-center gap-2 rounded-lg bg-gray-50 px-3 py-2 text-sm text-gray-600">
        <Loader2 className="h-4 w-4 animate-spin text-gray-400" aria-hidden="true" />
        <span>{t('sys.up.preparing')}</span>
      </div>
    )
  }
  return (
    <div>
      <p className="mb-2 text-xs font-medium uppercase tracking-wide text-gray-500">{t('sys.up.timeline')}</p>
      <ol aria-live="polite" className="space-y-1.5">
        {events.map((e, i) => (
          <li key={i} className="flex items-start gap-2 text-sm">
            <StateIcon state={e.state} />
            <div className="min-w-0 flex-1">
              <span className={`font-medium ${STATE_TEXT_TONE[e.state] ?? 'text-gray-900'}`}>{t(stateKey(e.state))}</span>
              {e.message && <p className="mt-0.5 break-words text-gray-600">{e.message}</p>}
            </div>
          </li>
        ))}
      </ol>
      {!streaming && <p className="mt-3 text-xs text-gray-500">{t('sys.up.closed')}</p>}
    </div>
  )
}

function StateIcon({ state }: { state: SystemUpdateState }) {
  if (state === 'applied') return <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" aria-hidden="true" />
  if (state === 'needs_human' || state === 'failed_pull' || state === 'failed_verify' || state === 'failed_backup') {
    return <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-red-600" aria-hidden="true" />
  }
  if (state === 'rolled_back' || state === 'update_in_progress') return <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" aria-hidden="true" />
  return <Loader2 className="mt-0.5 h-4 w-4 shrink-0 animate-spin text-gray-400" aria-hidden="true" />
}

function stateKey(state: SystemUpdateState): Key {
  return `sys.up.state.${state}` as Key
}

function ErrorBanner({ err, onClose }: { err: PanelError; onClose: () => void }) {
  const { t } = useI18n()
  const key: Key = err.kind === 'forbidden' ? 'sys.up.err.forbidden' : err.kind === 'stale' ? 'sys.up.err.stale' : 'sys.up.err.generic'
  return (
    <div role="alert" className="flex flex-col gap-3 rounded-lg border border-red-200 bg-red-50/80 px-4 py-3 text-sm text-red-900">
      <p>{t(key)}</p>
      <div className="flex justify-end">
        <Button variant="secondary" size="sm" onClick={onClose}>
          {t('common.close')}
        </Button>
      </div>
    </div>
  )
}

function mapAxiosError(err: unknown): PanelError {
  if (err instanceof AxiosError || (err as { isAxiosError?: boolean })?.isAxiosError) {
    const status = apiErrorStatus(err)
    const code = apiErrorCode(err)
    if (status === 403 && code === 'fresh_otp_required') return { kind: 'stale' }
    if (status === 403) return { kind: 'forbidden' }
  }
  return { kind: 'generic' }
}

function mapStreamError(err: UpdateStreamError): PanelError {
  if (err.status === 403 && err.code === 'fresh_otp_required') return { kind: 'stale' }
  if (err.status === 403) return { kind: 'forbidden' }
  return { kind: 'generic' }
}
