import { render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../../i18n/I18nProvider'
import type { SystemStatus } from '../../types'

const get = vi.fn()
vi.mock('../../api/client', () => ({ apiGet: (...a: unknown[]) => get(...a) }))
vi.mock('../../context/site', () => ({ useSite: () => ({ site: undefined }) }))

const { SystemStatusTab } = await import('./SystemStatusTab')

const ok: SystemStatus = {
  version: { running: 'v1.3.0' },
  update: { state: 'available', latest: 'v1.4.0', checked_at: '2026-12-08T04:00:00Z' },
  backup: { state: 'ok', last_success_at: '2026-12-07T19:00:00Z', size_bytes: 4096, includes_login_db: true },
  offsite: { state: 'ok', last_success_at: '2026-12-07T20:30:00Z', check_state: 'ok', check_last_success_at: '2026-12-01T22:15:00Z' },
}

const unknown: SystemStatus = {
  version: {},
  update: { state: 'unknown', reason: 'unreachable' },
  backup: { state: 'none', includes_login_db: false },
  offsite: { state: 'unknown', check_state: 'unknown' },
}

async function show(data: SystemStatus) {
  get.mockResolvedValue(data)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <I18nProvider>
        <SystemStatusTab />
      </I18nProvider>
    </QueryClientProvider>
  )
  await screen.findByRole('group', { name: 'Running version' })
}

const card = (name: string) => within(screen.getByRole('group', { name }))

beforeEach(() => {
  get.mockReset()
  localStorage.setItem('sp.lang', 'en')
})

describe('System status', () => {
  it('shows the version, the newer release and both backups', async () => {
    await show(ok)
    expect(get).toHaveBeenCalledWith('/system/status')
    expect(card('Running version').getByText('v1.3.0')).toBeInTheDocument()
    expect(card('Newest release').getByText('v1.4.0')).toBeInTheDocument()
    expect(card('Newest release').getByText('Update available')).toBeInTheDocument()
    expect(card('Database backup').getByText('Up to date')).toBeInTheDocument()
    expect(card('Database backup').getByText(/login database/)).toBeInTheDocument()
    expect(card('Off-site copy').getByText('Up to date')).toBeInTheDocument()
    // It reads only: nothing here starts an update or a restore.
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('says unknown instead of guessing', async () => {
    await show(unknown)
    expect(card('Running version').getByText('Unknown')).toBeInTheDocument()
    expect(card('Newest release').getByText('Unknown')).toBeInTheDocument()
    expect(card('Newest release').getByText(/could not reach/)).toBeInTheDocument()
    expect(card('Database backup').getByText('None yet')).toBeInTheDocument()
    expect(card('Off-site copy').getByText('Unknown')).toBeInTheDocument()
    expect(screen.queryByText('Up to date')).not.toBeInTheDocument()
  })

  it('does not call an old integrity check a pass', async () => {
    await show({ ...ok, offsite: { ...ok.offsite, check_state: 'stale' } })
    expect(card('Off-site copy').getByText(/integrity check is overdue/i)).toBeInTheDocument()
    expect(card('Off-site copy').queryByText(/check passed/i)).not.toBeInTheDocument()
  })

  it('shows a failed run next to the older success', async () => {
    await show({ ...ok, backup: { ...ok.backup, state: 'failed', last_failure_at: '2026-12-08T01:00:00Z' }, offsite: { ...ok.offsite, state: 'stale', check_state: 'failed' } })
    expect(card('Database backup').getByText('Last run failed')).toBeInTheDocument()
    expect(card('Database backup').getByText(/Last success/)).toBeInTheDocument()
    expect(card('Off-site copy').getByText('Overdue')).toBeInTheDocument()
    expect(card('Off-site copy').getByText(/integrity check failed/i)).toBeInTheDocument()
  })
})
