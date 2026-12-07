import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import type { SosAlert } from '../types'
import { SosBanner } from './SosBanner'

// TAQ-61: the banner is compact (one row per alert, the rest behind "+N") without
// losing the announcement or any alert.
const state = vi.hoisted(() => ({ alerts: [] as SosAlert[], post: vi.fn() }))

vi.mock('../hooks/useActiveSos', () => ({ useActiveSos: () => ({ data: state.alerts }) }))
vi.mock('../hooks/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('../context/site', () => ({ useSite: () => ({ sites: [{ id: 's1', name: 'Gudang', timezone: 'Asia/Jakarta' }] }) }))
vi.mock('../api/client', () => ({ default: { post: state.post }, blobErrorBody: vi.fn() }))

const alert = (i: number): SosAlert => ({
  id: `a${i}`,
  guard_id: `g${i}`,
  guard_name: `Satpam ${i}`,
  site_id: 's1',
  fired_at: '2026-12-07T01:00:00Z',
  received_at: '2026-12-07T01:00:00Z',
  flags: [],
})

function show(n: number) {
  state.alerts = Array.from({ length: n }, (_, i) => alert(i + 1))
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nProvider>
        <SosBanner />
      </I18nProvider>
    </QueryClientProvider>
  )
}

const rows = () => within(screen.getByRole('region', { name: 'Peringatan SOS' })).getAllByRole('listitem', { hidden: true })
// jsdom applies no CSS: read the Tailwind classes that hide a row at phone width / everywhere.
const onPhone = () => rows().filter((r) => !/(^| )(hidden|max-sm:hidden)( |$)/.test(r.className)).length
const onDesktop = () => rows().filter((r) => !/(^| )hidden( |$)/.test(r.className)).length

beforeEach(() => state.post.mockReset().mockResolvedValue({}))

describe('SosBanner', () => {
  it.each([1, 2])('shows all %i alerts at once, without a "+N" button', (n) => {
    show(n)
    expect(onPhone()).toBe(n)
    expect(screen.queryByRole('button', { name: /^\+/ })).toBeNull()
  })

  it('collapses 5 alerts to 2 rows on a phone and opens all with one tap', () => {
    show(5)
    expect(onPhone()).toBe(2)
    expect(onDesktop()).toBe(5)
    const more = screen.getByRole('button', { name: /^\+3/ })
    expect(more).toHaveAttribute('aria-expanded', 'false')
    expect(more.className).toContain('sm:hidden') // nothing to expand on desktop
    fireEvent.click(more)
    expect(onPhone()).toBe(5)
    const less = screen.getByRole('button', { name: 'Ringkas' })
    expect(less).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(less)
    expect(onPhone()).toBe(2)
  })

  it('reaches every alert beyond five with one tap, on desktop too', () => {
    show(8)
    expect(onDesktop()).toBe(5)
    fireEvent.click(screen.getByRole('button', { name: /^\+6/ }))
    expect(onDesktop()).toBe(8)
    expect(onPhone()).toBe(8)
  })

  it('keeps the text-only announcement', () => {
    show(5)
    const live = screen.getByRole('alert')
    expect(live).toHaveTextContent('Satpam 1')
    expect(live.querySelector('button, a')).toBeNull()
  })

  it('acknowledges from the row', async () => {
    show(2)
    fireEvent.click(screen.getByRole('button', { name: 'Tanggapi — Satpam 2' }))
    await waitFor(() => expect(state.post).toHaveBeenCalledWith('/sos/a2/acknowledge'))
  })
})
