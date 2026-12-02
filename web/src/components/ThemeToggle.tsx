import { Monitor, Moon, Sun } from 'lucide-react'
import { useState } from 'react'
import { useI18n } from '../i18n/context'
import { readThemePref, setThemePref, THEME_PREFS, type ThemePref } from '../lib/theme'

const NAME = { system: 'theme.system', light: 'theme.light', dark: 'theme.dark' } as const
const ICON = { system: Monitor, light: Sun, dark: Moon } as const

/** One compact button (fits 360 px): system, light, dark, back to system. */
export function ThemeToggle() {
  const { t } = useI18n()
  const [pref, setPref] = useState<ThemePref>(readThemePref)
  const next = THEME_PREFS[(THEME_PREFS.indexOf(pref) + 1) % THEME_PREFS.length]
  const Icon = ICON[pref]
  const label = t('theme.label', { mode: t(NAME[pref]) })
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      onClick={() => {
        setThemePref(next)
        setPref(next)
      }}
      className="rounded-lg p-2 text-gray-600 hover:bg-gray-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500"
    >
      <Icon className="h-5 w-5" aria-hidden="true" />
    </button>
  )
}
