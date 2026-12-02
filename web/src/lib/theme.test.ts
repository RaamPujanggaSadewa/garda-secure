import { afterEach, describe, expect, it, vi } from 'vitest'
import { applyTheme, initTheme, readThemePref, resolveTheme, setThemePref } from './theme'

function mockSystem(dark: boolean) {
  // jsdom has no matchMedia.
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    writable: true,
    value: (q: string) => ({ matches: dark && q.includes('dark'), media: q, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
  })
}

afterEach(() => {
  document.documentElement.classList.remove('dark')
})

describe('theme preference', () => {
  it('defaults to system and follows the OS', () => {
    mockSystem(true)
    expect(readThemePref()).toBe('system')
    expect(resolveTheme('system')).toBe('dark')
    mockSystem(false)
    expect(resolveTheme('system')).toBe('light')
  })

  it('remembers an explicit choice and applies the dark class', () => {
    mockSystem(false)
    setThemePref('dark')
    expect(readThemePref()).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')
    setThemePref('light')
    expect(document.documentElement).not.toHaveClass('dark')
  })

  it('an explicit light wins over a dark OS', () => {
    mockSystem(true)
    setThemePref('light')
    initTheme()
    expect(document.documentElement).not.toHaveClass('dark')
  })

  it('ignores a garbage stored value', () => {
    window.localStorage.setItem('sp.theme', 'purple')
    expect(readThemePref()).toBe('system')
  })

  it('still works when localStorage throws', () => {
    mockSystem(false)
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(readThemePref()).toBe('system')
    expect(() => setThemePref('dark')).not.toThrow()
    expect(document.documentElement).toHaveClass('dark')
  })

  it('applyTheme sets color-scheme for native controls', () => {
    applyTheme('dark')
    expect(document.documentElement.style.colorScheme).toBe('dark')
    applyTheme('light')
    expect(document.documentElement.style.colorScheme).toBe('light')
  })
})
