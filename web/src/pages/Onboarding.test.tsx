import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import type { Site } from '../types'

const get = vi.fn()
const post = vi.fn()
vi.mock('../api/client', async (load) => ({
  ...(await load<typeof import('../api/client')>()),
  apiGet: (...a: unknown[]) => get(...a),
  default: { post: (...a: unknown[]) => post(...a) },
}))
vi.mock('../config', () => ({ config: { apiUrl: '/api/v1', demo: false, realms: [] } }))
vi.mock('../hooks/useAuth', () => ({ useAuth: () => ({ user: { realm: 'vendor' }, can: () => true }) }))
vi.mock('../components/toast/context', () => ({ useToast: () => ({ success: vi.fn(), error: vi.fn(), info: vi.fn() }), useErrorToast: () => vi.fn() }))
let sites: Site[] = []
vi.mock('../context/site', () => ({
  useSite: () => ({ sites, site: sites[0] ?? null, siteId: sites[0]?.id ?? '', setSiteId: vi.fn(), isLoading: false, error: null, retry: vi.fn() }),
}))

const { default: Onboarding } = await import('./Onboarding')

const apiError = (code: string) => Object.assign(new Error(code), { isAxiosError: true, response: { status: 409, data: { code }, headers: {} } })

let data: Record<string, unknown>
beforeEach(() => {
  sites = []
  data = { '/clients': [], '/patrol/routes': [], '/guards': [], '/devices': [], '/patrol/sessions': [], '/device-accounts': [] }
  get.mockReset().mockImplementation((url: string) => {
    const v = data[url]
    return v instanceof Error ? Promise.reject(v) : Promise.resolve(v)
  })
  post.mockReset()
})

function mount() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nProvider>
        <MemoryRouter>
          <Onboarding />
        </MemoryRouter>
      </I18nProvider>
    </QueryClientProvider>,
  )
}
const heading = (name: RegExp) => screen.findByRole('button', { name })

describe('onboarding wizard', () => {
  it('starts at the location when client companies are not enabled', async () => {
    data['/clients'] = apiError('clients_disabled')
    mount()
    expect(await heading(/Lokasi/)).toHaveAttribute('aria-expanded', 'true')
    expect(screen.queryByRole('button', { name: /Perusahaan klien/ })).toBeNull()
  })

  it('creates the first location under the new client company', async () => {
    post.mockImplementation((url: string, body: { name: string }) =>
      Promise.resolve({ data: url === '/clients' ? { id: 'c1', name: body.name, active: true } : { id: 's1', ...body } }),
    )
    mount()
    fireEvent.change(await screen.findByLabelText(/Nama perusahaan klien baru/), { target: { value: 'PT Maju' } })
    fireEvent.click(screen.getByRole('button', { name: 'Buat klien' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/clients', { name: 'PT Maju' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Buat lokasi' }))
    fireEvent.change(screen.getByLabelText(/Nama lokasi/), { target: { value: 'Gudang' } })
    fireEvent.click(screen.getByRole('button', { name: 'Simpan' }))
    await waitFor(() => expect(post).toHaveBeenCalledWith('/sites', expect.objectContaining({ name: 'Gudang', client_org_id: 'c1' })))
  })

  it('resumes at the first unfinished step from the server data', async () => {
    sites = [{ id: 's1', name: 'Gudang', timezone: 'Asia/Jakarta' } as Site]
    data['/patrol/routes'] = [{ id: 'r1', name: 'Keliling', active: true, checkpoints: [{ id: 'k1' }] }]
    mount()
    expect(await heading(/Satpam dan PIN/)).toHaveAttribute('aria-expanded', 'true')
  })

  it('says the setup is complete once the test patrol arrived', async () => {
    sites = [{ id: 's1', name: 'Gudang', timezone: 'Asia/Jakarta' } as Site]
    data['/patrol/routes'] = [{ id: 'r1', name: 'Keliling', active: true, checkpoints: [{ id: 'k1' }] }]
    data['/guards'] = [{ id: 'g1', name: 'Budi', status: 'active', has_pin: true }]
    data['/devices'] = [{ id: 'd1', name: 'Pos 1', status: 'active', site_id: 's1' }]
    data['/patrol/sessions'] = [{ session_id: 'p1', route_id: 'r1', route_name: 'Keliling', guard_name: 'Budi', status: 'completed', scanned_count: 1, total_checkpoints: 1 }]
    mount()
    expect(await screen.findByText(/Pengaturan selesai/)).toBeInTheDocument()
  })
})
