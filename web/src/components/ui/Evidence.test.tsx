import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../../i18n/I18nProvider'
import { Evidence } from './Evidence'

const show = (ui: React.ReactNode) => render(<I18nProvider>{ui}</I18nProvider>)

describe('Evidence', () => {
  it('shows mono ref, time, device, GPS and inline flags', () => {
    show(<Evidence id="3f2a9c10-0000-4000-8000-000000000001" at="2026-12-01 08:05" device="dev-7" gps="-6.2000, 106.8000" flags={['gps_far']} />)
    const ref = screen.getByText('3f2a9c10-0000-4000-8000-000000000001')
    expect(ref.className).toMatch(/\bnum\b/)
    expect(screen.getByText('dev-7')).toBeInTheDocument()
    expect(screen.getByText('-6.2000, 106.8000').className).toMatch(/\bnum\b/)
    expect(screen.getByRole('button', { name: /Jauh dari titik/ })).toBeInTheDocument()
  })

  it('copies the hash to the clipboard', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    show(<Evidence hash="ab12cd34" at="x" />)
    fireEvent.click(screen.getByRole('button', { name: /Salin/ }))
    expect(writeText).toHaveBeenCalledWith('ab12cd34')
    await waitFor(() => expect(screen.getByText(/Tersalin/)).toBeInTheDocument())
  })

  it('shows the verified seal only when verified', () => {
    const { rerender } = show(<Evidence id="a" at="x" verified />)
    expect(screen.getByText('Terverifikasi')).toBeInTheDocument()
    rerender(<I18nProvider><Evidence id="a" at="x" /></I18nProvider>)
    expect(screen.queryByText('Terverifikasi')).toBeNull()
  })
})
