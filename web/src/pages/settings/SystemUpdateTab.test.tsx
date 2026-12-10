import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../../i18n/I18nProvider'

const post = vi.fn()
const openStream = vi.fn()
const close = vi.fn()

vi.mock('../../api/client', async () => ({
  default: { post: (...a: unknown[]) => post(...a) },
  apiErrorStatus: (err: unknown) => (err as { response?: { status?: number } }).response?.status,
  apiErrorCode: (err: unknown) => (err as { response?: { data?: { code?: string } } }).response?.data?.code,
}))
vi.mock('../../api/updateStream', () => ({
  openUpdateStream: (...a: unknown[]) => openStream(...a),
  isTerminal: (s: string) => ['applied', 'rolled_back', 'failed_pull', 'failed_verify', 'failed_backup', 'needs_human'].includes(s),
}))

const { SystemUpdatePanel } = await import('./SystemUpdateTab')

type Handlers = { onEvent: (e: { state: string; message?: string }) => void; onError?: (e: { status: number; code?: string }) => void; onClose?: () => void }

beforeEach(() => {
  post.mockReset()
  openStream.mockReset()
  close.mockReset()
  openStream.mockImplementation((_id: string, _h: Handlers) => close)
  localStorage.setItem('sp.lang', 'en')
})

afterEach(() => vi.useRealTimers())

function show(onClose = () => {}) {
  return render(
    <I18nProvider>
      <SystemUpdatePanel target="v1.4.0" onClose={onClose} />
    </I18nProvider>
  )
}

describe('SystemUpdatePanel', () => {
  it('plans on open, exposes Apply after a planned event, and shows applied on terminal line', async () => {
    let handlers: Handlers | undefined
    openStream.mockImplementation((_id: string, h: Handlers) => {
      handlers = h
      return close
    })
    post.mockResolvedValueOnce({ data: { request_id: 'req-1' } })

    show()
    await waitFor(() => expect(post).toHaveBeenCalledWith('/system/update/plan', { target: 'v1.4.0' }))
    await waitFor(() => expect(openStream).toHaveBeenCalledWith('req-1', expect.any(Object)))

    // Agent emits planned → Apply button appears.
    act(() => handlers!.onEvent({ state: 'planned', message: 'ok' }))
    const apply = await screen.findByRole('button', { name: 'Apply update' })

    // Apply calls /system/update/apply; SSE continues delivering progress.
    post.mockResolvedValueOnce({ data: { request_id: 'req-1' } })
    await userEvent.click(apply)
    await waitFor(() => expect(post).toHaveBeenCalledWith('/system/update/apply', { request_id: 'req-1' }))

    act(() => handlers!.onEvent({ state: 'pulling' }))
    act(() => handlers!.onEvent({ state: 'applied', message: '/health reports v1.4.0' }))
    expect(await screen.findByText('Update applied')).toBeInTheDocument()
  })

  it('renders the 403 forbidden state when PLATFORM_ADMIN_REALMS is empty', async () => {
    post.mockRejectedValueOnce({ isAxiosError: true, response: { status: 403, data: { code: 'platform_admin_required' } } })
    show()
    expect(await screen.findByText(/This install does not accept web-driven updates/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Apply update' })).not.toBeInTheDocument()
  })

  it('renders the stale-OTP state when the backend reports fresh_otp_required', async () => {
    post.mockRejectedValueOnce({ isAxiosError: true, response: { status: 403, data: { code: 'fresh_otp_required' } } })
    show()
    expect(await screen.findByText(/OTP sign-in is older than 10 minutes/i)).toBeInTheDocument()
  })

  it('closes the SSE subscriber on unmount (clean termination)', async () => {
    post.mockResolvedValueOnce({ data: { request_id: 'req-2' } })
    const { unmount } = show()
    await waitFor(() => expect(openStream).toHaveBeenCalled())
    unmount()
    expect(close).toHaveBeenCalled()
  })
})
