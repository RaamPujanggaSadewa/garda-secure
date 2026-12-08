import type { Config } from 'tailwindcss'
import colors from 'tailwindcss/colors'
import plugin from 'tailwindcss/plugin'

/**
 * GARDA design tokens (Buku Jaga, TAQ-42): warm paper, ink actions, flat cards.
 * Colours read CSS variables from src/index.css (light + `.dark`), so a theme
 * switch needs no class changes. `gray-*` is the warm neutral scale, `primary-*`
 * the ink action scale (600 = button), `ink-*` the always-dark app shell, and
 * ok/warn/overdue/danger/sos are the muted status pairs (text + `-bg` tint).
 */
const rgb = (name: string) => `rgb(var(--${name}) / <alpha-value>)`

const SHADES = ['50', '100', '200', '300', '400', '500', '600', '700', '800', '900', '950'] as const
/** Palettes the app still uses for status tints and dots; they flip in dark mode (below). */
const FLIP = ['red', 'amber', 'emerald', 'orange', 'violet', 'indigo', 'sky', 'teal', 'cyan', 'rose', 'green'] as const
/** Dark mode shade for a light-mode shade: tints become deep, dark text becomes light; 400/500 (dots, bars) stay. */
const MIRROR: Record<string, string> = { '50': '950', '100': '900', '200': '800', '300': '700', '400': '400', '500': '500', '600': '400', '700': '300', '800': '200', '900': '100', '950': '50' }
const channels = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(' ')
const palette = (p: (typeof FLIP)[number]) => colors[p] as Record<string, string>
const flipColors = Object.fromEntries(FLIP.map((p) => [p, Object.fromEntries(SHADES.map((n) => [n, rgb(`c-${p}-${n}`)]))]))
const flipVars = (dark: boolean) =>
  Object.fromEntries(FLIP.flatMap((p) => SHADES.map((n) => [`--c-${p}-${n}`, channels(palette(p)[dark ? MIRROR[n] : n])])))

const config: Config = {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['"IBM Plex Sans"', 'ui-sans-serif', 'system-ui', 'Segoe UI', 'Roboto', 'sans-serif'],
        mono: ['"IBM Plex Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'Consolas', 'monospace'],
      },
      colors: {
        ...flipColors,
        gray: {
          50: rgb('gray-50'),
          100: rgb('gray-100'),
          200: rgb('gray-200'),
          300: rgb('gray-300'),
          400: rgb('gray-400'),
          500: rgb('gray-500'),
          600: rgb('gray-600'),
          700: rgb('gray-700'),
          800: rgb('gray-800'),
          900: rgb('gray-900'),
          950: rgb('gray-950'),
        },
        primary: {
          50: rgb('primary-50'),
          100: rgb('primary-100'),
          200: rgb('primary-200'),
          300: rgb('primary-300'),
          400: rgb('primary-400'),
          500: rgb('primary-500'),
          600: rgb('primary-600'),
          700: rgb('primary-700'),
          800: rgb('primary-800'),
          900: rgb('primary-900'),
          950: rgb('primary-950'),
        },
        // App shell (always dark, both themes).
        ink: {
          700: rgb('ink-700'),
          800: rgb('ink-800'),
          900: rgb('ink-900'),
          950: rgb('ink-950'),
        },
        paper: rgb('paper'),
        surface: rgb('surface'),
        action: rgb('action'),
        'action-fg': rgb('action-fg'),
        strong: rgb('border-strong'),
        ok: { DEFAULT: rgb('ok'), bg: rgb('ok-bg') },
        warn: { DEFAULT: rgb('warn'), bg: rgb('warn-bg') },
        overdue: { DEFAULT: rgb('overdue'), bg: rgb('overdue-bg') },
        danger: { DEFAULT: rgb('danger'), bg: rgb('danger-bg') },
        sos: { DEFAULT: rgb('sos'), fg: rgb('sos-fg') },
      },
      // Flat cards: 1px border, no shadow except overlays.
      boxShadow: {
        card: 'none',
        raised: '0 2px 8px -2px rgb(21 24 30 / 0.12)',
        overlay: '0 20px 48px -12px rgb(21 24 30 / 0.28)',
      },
      // 4pt grid: 6 for inputs/chips, 10 for cards.
      // Variables so the Graphite example scope (.theme-graphite) can make every corner sharp.
      borderRadius: {
        sm: 'var(--r-sm, 0.125rem)',
        DEFAULT: 'var(--r-sm, 0.25rem)',
        md: 'var(--r-md, 0.375rem)',
        lg: 'var(--r-md, 0.375rem)',
        xl: 'var(--r-xl, 0.625rem)',
        '2xl': 'var(--r-xl, 0.625rem)',
        '3xl': 'var(--r-xl, 1.5rem)',
        full: 'var(--r-full, 9999px)',
      },
      keyframes: {
        'fade-in': { from: { opacity: '0' }, to: { opacity: '1' } },
        'slide-up': { from: { opacity: '0', transform: 'translateY(6px)' }, to: { opacity: '1', transform: 'none' } },
        'slide-in-right': { from: { transform: 'translateX(24px)', opacity: '0' }, to: { transform: 'none', opacity: '1' } },
        ping2: { '75%, 100%': { transform: 'scale(2.2)', opacity: '0' } },
      },
      animation: {
        'fade-in': 'fade-in 150ms ease-out',
        'slide-up': 'slide-up 200ms ease-out',
        'slide-in-right': 'slide-in-right 220ms ease-out',
        ping2: 'ping2 1.6s cubic-bezier(0, 0, 0.2, 1) infinite',
      },
    },
  },
  plugins: [
    // Tailwind's own status palettes read variables so they flip with the theme.
    // `.keep-light` restores the light values for fixed solid fills (map markers, ink shell).
    plugin(({ addBase }) => {
      addBase({ ':root, .keep-light': flipVars(false), ':root.dark': flipVars(true) })
    }),
  ],
}

export default config
