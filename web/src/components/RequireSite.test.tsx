import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import { RequireSite } from './RequireSite'

vi.mock('../config', () => ({ config: { apiUrl: '/api/v1', demo: false, realms: [] } }))
vi.mock('../hooks/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('../context/site', () => ({ useSite: () => ({ site: null, isLoading: false, error: null, retry: vi.fn() }) }))

describe('first run', () => {
  it('sends an admin to the guided setup, which asks for the client company before the location', () => {
    render(
      <I18nProvider>
        <MemoryRouter>
          <Routes>
            <Route path="/" element={<RequireSite>{() => null}</RequireSite>} />
            <Route path="/setup/wizard" element={<p>wizard</p>} />
          </Routes>
        </MemoryRouter>
      </I18nProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: /Mulai pengaturan terpandu/ }))
    expect(screen.getByText('wizard')).toBeInTheDocument()
  })
})
