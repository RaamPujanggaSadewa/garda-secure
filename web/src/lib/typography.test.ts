import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import tailwind from '../../tailwind.config'

// TAQ-44: IBM Plex Sans + Mono, self-hosted (latin subset only), no Inter left.
const css = readFileSync(resolve(__dirname, '../index.css'), 'utf8')
const pkg = JSON.parse(readFileSync(resolve(__dirname, '../../package.json'), 'utf8'))
const fonts = tailwind.theme?.extend?.fontFamily as Record<string, string[]>

describe('typography', () => {
  it('imports only latin Plex files from the bundle', () => {
    const imports = [...css.matchAll(/@import\s+'([^']+)'/g)].map((m) => m[1])
    expect(imports.length).toBeGreaterThan(0)
    for (const i of imports) expect(i).toMatch(/^@fontsource\/ibm-plex-(sans|mono)\/latin-\d{3}\.css$/)
    expect(imports.some((i) => i.includes('ibm-plex-sans'))).toBe(true)
    expect(imports.some((i) => i.includes('ibm-plex-mono'))).toBe(true)
  })

  it('has no Inter left', () => {
    expect(css).not.toMatch(/inter/i)
    expect(css).not.toMatch(/cv11|ss01/)
    expect(JSON.stringify(fonts)).not.toMatch(/inter/i)
    expect(Object.keys({ ...pkg.dependencies, ...pkg.devDependencies }).join()).not.toMatch(/inter\b/)
  })

  it('maps sans and mono to Plex', () => {
    expect(fonts.sans[0]).toBe('"IBM Plex Sans"')
    expect(fonts.mono[0]).toBe('"IBM Plex Mono"')
  })

  it('defines a .num utility for aligned figures', () => {
    expect(css).toMatch(/\.num\s*\{[^}]*font-mono[^}]*tabular-nums/s)
  })
})
