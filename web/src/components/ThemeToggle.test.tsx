import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import { ThemeToggle } from './ThemeToggle'

describe('ThemeToggle', () => {
  it('cycles system, light, dark and remembers it', () => {
    render(
      <I18nProvider>
        <ThemeToggle />
      </I18nProvider>
    )
    const btn = () => screen.getByRole('button', { name: /tema|theme/i })
    expect(btn().getAttribute('aria-label')).toMatch(/sistem|system/i)
    fireEvent.click(btn())
    expect(window.localStorage.getItem('sp.theme')).toBe('light')
    fireEvent.click(btn())
    expect(window.localStorage.getItem('sp.theme')).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')
    fireEvent.click(btn())
    expect(window.localStorage.getItem('sp.theme')).toBeNull()
    expect(btn().getAttribute('aria-label')).toMatch(/sistem|system/i)
    document.documentElement.classList.remove('dark')
  })
})
