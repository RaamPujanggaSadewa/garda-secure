import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nProvider } from '../../i18n/I18nProvider'
import { ExportAuditReport } from './ExportAuditReport'
import { signingLevel } from '../../lib/exportSigning'
import type { Site } from '../../types'

const apiGet = vi.fn()
vi.mock('../../api/client', () => ({ apiGet: (...a: unknown[]) => apiGet(...a) }))
vi.mock('../../config', () => ({ config: { apiUrl: '/api/v1', demo: false, realms: [] } }))

const site = { id: 's1', name: 'Gate A', timezone: 'Asia/Jakarta', active: true, created_at: '' } as Site
const row = (id: number, signing: string, result = 'ok') => ({
  id, created_at: '2026-11-27T08:10:00Z', site_id: 's1', actor: 'Admin', kind: 'proof_pack', range_from: '2026-10-31T17:00:00Z',
  range_to: '2026-11-30T17:00:00Z', bytes: 2048, result, signing, detail: '',
})

function setup() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <I18nProvider>
        <ExportAuditReport site={site} />
      </I18nProvider>
    </QueryClientProvider>,
  )
}

describe('ExportAuditReport', () => {
  it('only a fresh signature is quiet; reused and stored are explained; the rest warns', () => {
    expect(signingLevel({ result: 'ok', signing: 'signed' })).toBe('ok')
    expect(signingLevel({ result: 'ok', signing: 'reused' })).toBe('info')
    expect(signingLevel({ result: 'ok', signing: 'stored' })).toBe('info')
    for (const s of ['unreachable', 'refused', 'not_configured', '']) expect(signingLevel({ result: 'ok', signing: s })).toBe('warn')
    expect(signingLevel({ result: 'failed', signing: '' })).toBe('ok')
  })

  it('lists the exports and warns about the unsigned one', async () => {
    apiGet.mockResolvedValue({ rows: [row(2, 'signed'), row(1, 'unreachable')], limit: 50, offset: 0, has_more: false })
    setup()
    expect(await screen.findByRole('status')).toHaveTextContent(/1 .*(not signed|belum ditandatangani)/i)
    expect(apiGet).toHaveBeenCalledWith('/sites/s1/chain/exports', expect.objectContaining({ limit: 50, offset: 0 }))
    expect(screen.getAllByText(/Signed|Ditandatangani/).length).toBeGreaterThan(0)
  })

  it('shows no warning when everything is signed', async () => {
    apiGet.mockResolvedValue({ rows: [row(1, 'signed')], limit: 50, offset: 0, has_more: false })
    setup()
    await screen.findAllByText(/Signed|Ditandatangani/)
    expect(screen.queryByRole('status')).toBeNull()
  })
})
