import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import type { SosAlert } from '../types'
import { SosBanner } from './SosBanner'

// TAQ-61: the banner is compact (one row per alert, the rest behind "+N") without
// losing the announcement or any alert.
const state = vi.hoisted(() => ({ alerts: [] as SosAlert[] | undefined, post: vi.fn() }))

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

// Synced from an offline tablet: pressed before every other alert, received after them.
const late = (i: number): SosAlert => ({ ...alert(i), fired_at: '2026-12-06T20:00:00Z', received_at: '2026-12-07T02:00:00Z' })

// Pages outside the Graphite example (D-106) keep the Buku Jaga banner tested here.
/** `n` null: the first response is still on its way. */
function show(n: number | null, path = '/incidents') {
  const client = new QueryClient()
  const ui = () => (
    <MemoryRouter initialEntries={[path]}>
      <QueryClientProvider client={client}>
        <I18nProvider>
          <SosBanner />
        </I18nProvider>
      </QueryClientProvider>
    </MemoryRouter>
  )
  state.alerts = n === null ? undefined : Array.from({ length: n }, (_, i) => alert(i + 1))
  const view = render(ui())
  /** The next poll: the hook lists newest fired_at first, so late arrivals are last. */
  const poll = (...arrived: SosAlert[]) => {
    state.alerts = [...(state.alerts ?? []), ...arrived]
    view.rerender(ui())
  }
  return { poll }
}

const rowOf = (i: number) => rows().find((r) => within(r).queryByText(`Satpam ${i} menekan SOS`))!
const visibleOnPhone = (i: number) => !/(^| )(hidden|max-sm:hidden)( |$)/.test(rowOf(i).className)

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

  it('shows and announces an alert that arrives late with an older time', () => {
    const { poll } = show(5)
    poll(late(6))
    expect(visibleOnPhone(6)).toBe(true)
    expect(rows()[0]).toBe(rowOf(6)) // newest arrival first, so also at the top of a scrolled list
    expect(onPhone()).toBe(2) // one arrival needs no expanding
    expect(screen.getByRole('alert')).toHaveTextContent('Satpam 6')
  })

  it('expands when more alerts arrive at once than the collapsed rows hold', () => {
    const { poll } = show(5)
    poll(late(6), late(7), late(8))
    for (const i of [6, 7, 8]) {
      expect(visibleOnPhone(i)).toBe(true)
      expect(screen.getByRole('alert')).toHaveTextContent(`Satpam ${i}`)
    }
  })

  it('expands for alerts that arrive on a quiet screen', () => {
    const { poll } = show(0)
    poll(alert(1), alert(2), alert(3))
    expect(onPhone()).toBe(3)
  })

  it('scrolls an expanded list back to the top for a new arrival', () => {
    const { poll } = show(5)
    fireEvent.click(screen.getByRole('button', { name: /^\+3/ }))
    const list = within(screen.getByRole('region', { name: 'Peringatan SOS' })).getByRole('list')
    Object.defineProperty(list, 'scrollTop', { value: 120, writable: true }) // jsdom does not scroll
    poll(late(6))
    expect(list.scrollTop).toBe(0)
  })

  it('shows a long guard name in full', () => {
    show(1)
    expect(screen.getByText('Satpam 1 menekan SOS').className).not.toContain('truncate')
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

  describe('Graphite pages (D-106)', () => {
    it('shows every alert on Today, newest arrival first, and folds with one tap', () => {
      const { poll } = show(2, '/')
      poll(late(9))
      const region = screen.getByRole('region', { name: /Peringatan SOS/ })
      const rows = within(region).getAllByRole('listitem')
      expect(rows).toHaveLength(3)
      expect(rows[0]).toHaveTextContent('Satpam 9')
      expect(within(region).getAllByRole('button', { name: /^Tanggapi/ })).toHaveLength(3)
      fireEvent.click(within(region).getByRole('button', { name: 'Sembunyikan SOS' }))
      expect(within(region).queryAllByRole('listitem')).toHaveLength(0)
    })

    it('starts folded on other Graphite pages and opens for a new arrival', () => {
      const { poll } = show(1, '/patrol')
      const region = screen.getByRole('region', { name: /Peringatan SOS/ })
      expect(within(region).queryAllByRole('listitem')).toHaveLength(0)
      expect(within(region).getByRole('button', { name: 'Tampilkan SOS' })).toHaveAttribute('aria-expanded', 'false')
      poll(late(9))
      expect(within(region).getAllByRole('listitem')).toHaveLength(2)
    })

    it('shows and announces the first SOS that arrives on a quiet page', () => {
      const { poll } = show(0, '/patrol')
      poll(alert(1))
      const region = screen.getByRole('region', { name: /Peringatan SOS/ })
      expect(within(region).getAllByRole('listitem')).toHaveLength(1)
      expect(within(region).getByRole('button', { name: 'Sembunyikan SOS' })).toHaveAttribute('aria-expanded', 'true')
      expect(screen.getByRole('alert')).toHaveTextContent('Satpam 1')
    })

    it('keeps an SOS from the first response folded on other Graphite pages', () => {
      const { poll } = show(null, '/patrol')
      poll(alert(1))
      expect(screen.getByRole('button', { name: 'Tampilkan SOS' })).toHaveAttribute('aria-expanded', 'false')
    })
  })
})
