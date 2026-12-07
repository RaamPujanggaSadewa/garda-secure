import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiGet } from '../api/client'
import { en } from '../i18n/en'
import { id } from '../i18n/id'
import { I18nProvider } from '../i18n/I18nProvider'
import type { RecordCheck, RecordChainView } from '../types'
import { RecordChain } from './RecordChain'

vi.mock('../api/client', () => ({ apiGet: vi.fn() }))
const get = vi.mocked(apiGet)

const HASH = 'ab'.repeat(32)
const check = (over: Partial<RecordCheck> = {}): RecordCheck => ({
  kind: 'incident', record_id: 'r1', state: 'signed', seq: 7, entry_hash: HASH,
  chained_at: '2026-12-01T01:00:00Z', origin: 'live', entries: 1, signed_seq: 9, signed_at: '2026-12-01T02:00:00Z', ...over,
})
const view = (record: RecordCheck, amendments: RecordCheck[] = [], state = record.state, trust: RecordChainView['trust'] = 'pinned'): RecordChainView => ({
  state, trust, checked_at: '2026-12-01T03:00:00Z', record, amendments,
})

const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
const show = (client = newClient()) =>
  render(
    <QueryClientProvider client={client}>
      <I18nProvider>
        <RecordChain path="/incidents/r1/chain" timezone="Asia/Jakarta" />
      </I18nProvider>
    </QueryClientProvider>,
  )

const NOTE = /bukti independen.*paket bukti atau garda-verify/i

describe('RecordChain', () => {
  beforeEach(() => {
    get.mockReset()
  })

  it.each([
    ['signed', undefined, 'Cocok dengan rantai, sudah ditandatangani'],
    ['unsigned', undefined, 'Cocok dengan rantai, belum ditandatangani'],
    ['mismatch', 'record_changed', 'TIDAK cocok dengan rantai'],
    ['no_entry', undefined, 'Tidak ada entri rantai'],
    ['not_checked', 'key_untrusted', 'Tidak diperiksa'],
    ['something_new', undefined, 'Tidak diperiksa'],
  ])('names the state %s and says it is not independent proof', async (state, reason, label) => {
    get.mockResolvedValue(view(check({ state: state as RecordCheck['state'], reason })))
    const { container } = show()
    expect(await screen.findByText(label)).toBeInTheDocument()
    expect(screen.getByText(NOTE)).toBeInTheDocument()
    expect(container.textContent).not.toMatch(/terverifikasi|\bverified\b/i)
  })

  it('makes a mismatch an alert, never styled as success', async () => {
    get.mockResolvedValue(view(check({ state: 'mismatch', reason: 'record_changed', signed_at: undefined })))
    show()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('TIDAK cocok dengan rantai')
    expect(alert).toHaveTextContent('Catatan ini diubah di luar aplikasi')
    expect(alert.innerHTML).not.toMatch(/\b(bg|text|ring)-ok\b/)
  })

  it('says not checked when the check cannot be read', async () => {
    get.mockRejectedValue(new Error('boom'))
    const { container } = show()
    expect(await screen.findByText('Tidak diperiksa')).toBeInTheDocument()
    expect(container.textContent).not.toMatch(/Cocok/)
  })

  it('shows the entry and copies the hash', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    get.mockResolvedValue(view(check()))
    show()
    expect(await screen.findByText(HASH)).toBeInTheDocument()
    expect(screen.getByText('7')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Salin Hash rantai' }))
    expect(writeText).toHaveBeenCalledWith(HASH)
    await waitFor(() => expect(screen.getByText('Tersalin')).toBeInTheDocument())
  })

  it('leads with a correction that does not match', async () => {
    get.mockResolvedValue(view(check(), [check({ record_id: 'a1', state: 'mismatch', reason: 'record_changed' })], 'mismatch'))
    show()
    expect(await screen.findByRole('alert')).toHaveTextContent('TIDAK cocok dengan rantai')
    expect(screen.getByText('Koreksi 1')).toBeInTheDocument()
    expect(screen.queryByText('Cocok dengan rantai, sudah ditandatangani')).toBeNull()
  })

  it('says when the signature rests on a key the server has not pinned', async () => {
    get.mockResolvedValue(view(check(), [], 'signed', 'unverified_trust'))
    show()
    expect(await screen.findByText('Cocok dengan rantai, sudah ditandatangani (kunci belum ditetapkan di server)')).toBeInTheDocument()
  })

  it.each(['pinned', 'unverified_trust'] as const)('never styles signed as success (%s)', async (trust) => {
    get.mockResolvedValue(view(check(), [], 'signed', trust))
    const { container } = show()
    await screen.findByText(HASH)
    expect(container.innerHTML).not.toMatch(/\b(bg|text|ring)-(ok|green|emerald)\b/)
  })

  it('shows how many entries the record has and when it was checked', async () => {
    get.mockResolvedValue(view(check({ entries: 3 })))
    show()
    expect(await screen.findByText('Entri untuk catatan ini')).toBeInTheDocument()
    expect(screen.getByText('3')).toBeInTheDocument()
    expect(screen.getByText(/berubah setelah pertama kali masuk rantai/)).toBeInTheDocument()
    expect(screen.getByText('Diperiksa')).toBeInTheDocument()
    expect(screen.getByText(/01 Des 2026.*10[.:]00/)).toBeInTheDocument()
  })

  it('tells the reader what to do when there is no chain entry', async () => {
    get.mockResolvedValue(view(check({ state: 'no_entry', entry_hash: undefined, seq: undefined, entries: undefined })))
    show()
    expect(await screen.findByText(/Beri tahu administrator Anda/)).toBeInTheDocument()
  })

  it('does not show the earlier answer while checking again on reopen', async () => {
    const client = newClient()
    get.mockResolvedValueOnce(view(check()))
    const first = show(client)
    await screen.findByText('Cocok dengan rantai, sudah ditandatangani')
    first.unmount()
    get.mockReturnValue(new Promise(() => {}))
    show(client)
    expect(screen.getByText('Memeriksa rantai…')).toBeInTheDocument()
    expect(screen.queryByText(/Cocok dengan rantai/)).toBeNull()
  })

  it('has no "Verified" wording in the evidence strings of either language', () => {
    for (const dict of [en, id]) {
      for (const [k, v] of Object.entries(dict)) {
        if (k.startsWith('ev.')) expect(v, k).not.toMatch(/terverifikasi|\bverified\b/i)
      }
    }
  })
})
