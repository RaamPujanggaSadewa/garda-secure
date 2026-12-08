import { fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nProvider } from '../../i18n/I18nProvider'
import { ToastProvider } from '../../components/toast/ToastProvider'
import { ScorecardReport } from './ScorecardReport'
import type { ScorecardMetrics, Site } from '../../types'

const apiGet = vi.fn()
const put = vi.fn()
vi.mock('../../api/client', () => ({ apiGet: (...a: unknown[]) => apiGet(...a), default: { put: (...a: unknown[]) => put(...a) } }))
vi.mock('../../config', () => ({ config: { apiUrl: '/api/v1', demo: false, realms: [] } }))

const site = { id: 's1', name: 'Gate A', timezone: 'Asia/Jakarta', active: true, created_at: '' } as Site
const metrics = (over: Partial<ScorecardMetrics>): ScorecardMetrics => ({
  patrol_completion_pct: null, schedule_compliance_pct: null, attendance_pct: null, on_time_pct: null, sos_response_minutes: null,
  patrol_sessions: 0, scheduled_patrols: 0, shifts: 0, sla_breaches: 0, sos_alerts: 0, sos_acknowledged: 0, ...over,
})
const card = (canEdit: boolean) => ({
  site_id: 's1', month: '2026-11', previous_month: '2026-10', client: { id: 'c1', name: 'Acme' }, can_edit_targets: canEdit,
  targets: { patrol_completion_pct: null, schedule_compliance_pct: null, attendance_pct: 90, on_time_pct: null, sos_response_minutes: 5 },
  total: { current: metrics({ attendance_pct: 75, sos_response_minutes: 4 }), previous: metrics({ attendance_pct: 100 }) },
  sites: [{ site_id: 's1', site_name: 'Gate A', current: metrics({ attendance_pct: 75 }), previous: metrics({}) }],
})

function setup(canEdit: boolean, data = card(canEdit)) {
  apiGet.mockResolvedValue(data)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <I18nProvider>
        <ToastProvider>
          <MemoryRouter>
            <ScorecardReport site={site} />
          </MemoryRouter>
        </ToastProvider>
      </I18nProvider>
    </QueryClientProvider>,
  )
}

const rowOf = async (name: RegExp) => (await screen.findByRole('rowheader', { name })).closest('tr') as HTMLElement

describe('ScorecardReport', () => {
  it('shows each measure against its target and the month before', async () => {
    setup(false)
    const attendance = await rowOf(/^(Attendance|Kehadiran)/)
    expect(attendance).toHaveTextContent(/75[.,]0%/)
    expect(attendance).toHaveTextContent(/100[.,]0%/)
    expect(attendance).toHaveTextContent(/-25[.,]0/)
    expect(within(attendance).getByText(/^(Not met|Belum tercapai)$/)).toBeInTheDocument()
    expect(within(await rowOf(/SOS/)).getByText(/^(Met|Tercapai)$/)).toBeInTheDocument()
    expect(await rowOf(/Patrol completion|Kelengkapan patroli/)).toHaveTextContent('—')
    expect(screen.queryByRole('button', { name: /target/i })).toBeNull()
  })

  it.each([
    ['one of ten answered', { sos_response_minutes: 1, sos_alerts: 10, sos_acknowledged: 1 }, 9],
    ['none answered', { sos_response_minutes: null, sos_alerts: 2, sos_acknowledged: 0 }, 2],
  ])('never reads unanswered alerts as met: %s', async (_name, sos, n) => {
    const c = card(false)
    c.total.current = metrics(sos)
    setup(false, c)
    const row = await rowOf(/SOS/)
    expect(within(row).getByText(/^(Not met|Belum tercapai)$/)).toBeInTheDocument()
    expect(within(row).queryByText(/^(Met|Tercapai)$/)).toBeNull()
    expect(row).toHaveTextContent(new RegExp(`${n} (unanswered|belum ditanggapi)`))
  })

  it('lets an admin replace the targets, an empty field meaning no target', async () => {
    put.mockResolvedValue({ data: {} })
    setup(true)
    fireEvent.click(await screen.findByRole('button', { name: /(Set targets|Atur target)/ }))
    fireEvent.change(screen.getByLabelText(/(SOS response|Respons SOS)/i), { target: { value: '' } })
    fireEvent.change(screen.getByLabelText(/(Patrol completion|Kelengkapan patroli)/i), { target: { value: '95' } })
    fireEvent.click(screen.getByRole('button', { name: /^(Save|Simpan)$/ }))
    await vi.waitFor(() => expect(put).toHaveBeenCalled())
    expect(put).toHaveBeenCalledWith(
      '/reports/scorecard/targets',
      { patrol_completion_pct: 95, schedule_compliance_pct: null, attendance_pct: 90, on_time_pct: null, sos_response_minutes: null },
      { params: { site_id: 's1' } },
    )
  })
})
