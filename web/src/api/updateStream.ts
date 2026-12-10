/**
 * SSE subscriber for `GET /system/update/stream` (TAQ-37 Part 2 PR 5, D-118).
 *
 * axios has no streaming response in the browser, so this uses `fetch` with the
 * same bearer token the axios client attaches. In demo mode it synthesises the
 * host-agent's state machine (D-114 §2.1.5) so `npm run e2e` can drive the UI
 * without a backend. Every subscriber returns a `close()` the caller MUST call
 * on unmount; otherwise the underlying ReadableStream (or setTimeout chain)
 * stays open.
 */
import { config } from '../config'
import { freshToken } from '../keycloak'
import type { SystemUpdateEvent, SystemUpdateState } from '../types'

export type UpdateStreamError = { status: number; code?: string }

export interface UpdateStreamHandlers {
  onEvent: (event: SystemUpdateEvent) => void
  /** Non-OK status when the stream could not be opened (e.g. 403). */
  onError?: (err: UpdateStreamError) => void
  /** Called once on normal close (terminal state, server EOF, or caller close). */
  onClose?: () => void
}

/** Terminal states that end the stream — mirrors `terminalStates` in system.go. */
const TERMINAL: ReadonlySet<SystemUpdateState> = new Set<SystemUpdateState>([
  'applied', 'rolled_back', 'failed_pull', 'failed_verify', 'failed_backup', 'needs_human',
])

export function isTerminal(state: SystemUpdateState): boolean {
  return TERMINAL.has(state)
}

export function openUpdateStream(requestId: string, h: UpdateStreamHandlers): () => void {
  if (config.demo) return demoStream(requestId, h)
  return liveStream(requestId, h)
}

function liveStream(requestId: string, h: UpdateStreamHandlers): () => void {
  const controller = new AbortController()
  let closed = false
  const close = () => {
    if (closed) return
    closed = true
    controller.abort()
    h.onClose?.()
  }
  void (async () => {
    try {
      const token = await freshToken()
      const url = `${config.apiUrl}/system/update/stream?id=${encodeURIComponent(requestId)}`
      const res = await fetch(url, {
        method: 'GET',
        headers: { Accept: 'text/event-stream', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
        signal: controller.signal,
      })
      if (!res.ok) {
        let code: string | undefined
        try {
          const body = (await res.json()) as { code?: string }
          code = body.code
        } catch {
          /* non-JSON body */
        }
        if (!closed) h.onError?.({ status: res.status, code })
        close()
        return
      }
      const body = res.body
      if (!body) {
        close()
        return
      }
      const reader = body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      for (;;) {
        if (closed) break
        const { value, done } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        // SSE event frames are separated by a blank line.
        let sep = buffer.indexOf('\n\n')
        while (sep >= 0) {
          const frame = buffer.slice(0, sep)
          buffer = buffer.slice(sep + 2)
          dispatch(frame, h)
          sep = buffer.indexOf('\n\n')
        }
      }
    } catch {
      // AbortError on close is expected; any other error ends the stream.
    } finally {
      close()
    }
  })()
  return close
}

function dispatch(frame: string, h: UpdateStreamHandlers) {
  for (const line of frame.split('\n')) {
    if (!line.startsWith('data:')) continue
    const payload = line.slice(5).trim()
    if (!payload) continue
    try {
      const event = JSON.parse(payload) as SystemUpdateEvent
      if (event && typeof event.state === 'string') h.onEvent(event)
    } catch {
      /* malformed line — ignore */
    }
  }
}

// ── Demo-mode synthesiser ────────────────────────────────────────────────────

/**
 * Per-request event script shared between the mock plan/apply handlers and
 * this helper. The mock axios handler enqueues the script; this helper drains
 * it on a setTimeout chain, mirroring the pacing of a real host-agent.
 */
export interface DemoScript {
  /** Events still to deliver. */
  events: SystemUpdateEvent[]
  /** ms between events. */
  cadence: number
}

const demoScripts = new Map<string, DemoScript>()

/** Mock mode: register a scripted stream for an upcoming `openUpdateStream`. */
export function registerDemoScript(requestId: string, script: DemoScript): void {
  demoScripts.set(requestId, script)
}

function demoStream(requestId: string, h: UpdateStreamHandlers): () => void {
  let closed = false
  let timer: ReturnType<typeof setTimeout> | undefined
  const close = () => {
    if (closed) return
    closed = true
    if (timer) clearTimeout(timer)
    demoScripts.delete(requestId)
    h.onClose?.()
  }
  const pump = () => {
    if (closed) return
    const script = demoScripts.get(requestId)
    if (!script || script.events.length === 0) {
      // No script yet (apply not called) — wait and poll.
      timer = setTimeout(pump, 150)
      return
    }
    const event = script.events.shift()!
    h.onEvent(event)
    if (isTerminal(event.state)) {
      close()
      return
    }
    timer = setTimeout(pump, script.cadence)
  }
  timer = setTimeout(pump, 50)
  return close
}
