import { readStored, STORAGE_KEYS, writeStored } from './storage'

/** Theme choice: follow the OS (default), or force light / dark. Remembered per browser. */
export type ThemePref = 'system' | 'light' | 'dark'
export const THEME_PREFS: ThemePref[] = ['system', 'light', 'dark']

const DARK_QUERY = '(prefers-color-scheme: dark)'

export function readThemePref(): ThemePref {
  const v = readStored(STORAGE_KEYS.theme)
  return v === 'light' || v === 'dark' ? v : 'system'
}

export function systemPrefersDark(): boolean {
  return typeof window !== 'undefined' && !!window.matchMedia?.(DARK_QUERY).matches
}

export function resolveTheme(pref: ThemePref): 'light' | 'dark' {
  return pref === 'system' ? (systemPrefersDark() ? 'dark' : 'light') : pref
}

/** `.dark` on <html> switches the tokens in index.css; `color-scheme` themes native controls. */
export function applyTheme(theme: 'light' | 'dark'): void {
  const root = document.documentElement
  root.classList.toggle('dark', theme === 'dark')
  root.style.colorScheme = theme
}

export function setThemePref(pref: ThemePref): void {
  writeStored(STORAGE_KEYS.theme, pref === 'system' ? null : pref)
  applyTheme(resolveTheme(pref))
}

/**
 * Applies the stored choice and keeps following the OS while the choice is "system".
 * public/theme-init.js does the first paint (no flash); this covers later changes.
 */
export function initTheme(): void {
  applyTheme(resolveTheme(readThemePref()))
  try {
    window.matchMedia?.(DARK_QUERY).addEventListener?.('change', () => {
      if (readThemePref() === 'system') applyTheme(resolveTheme('system'))
    })
  } catch {
    // very old browsers: the choice is still applied on load
  }
}
