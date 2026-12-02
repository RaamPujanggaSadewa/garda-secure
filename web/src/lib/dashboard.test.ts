import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-49: dashboard = action first, numbers as data (no icon tiles), chart in ink + one status colour.
const read = (p: string) => readFileSync(resolve(__dirname, '..', p), 'utf8')
const dash = read('pages/Dashboard.tsx')
const chart = read('pages/dashboard/WeeklyChart.tsx')
const css = read('index.css')

function rgb(block: string, name: string): [number, number, number] {
  const m = block.match(new RegExp(`--${name}:\\s*(\\d+)\\s+(\\d+)\\s+(\\d+)`))
  if (!m) throw new Error(name)
  return [Number(m[1]), Number(m[2]), Number(m[3])]
}
const lum = ([r, g, b]: [number, number, number]) => {
  const f = (v: number) => ((v / 255) <= 0.03928 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4)
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
}
const ratio = (a: [number, number, number], b: [number, number, number]) => {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

describe('dashboard', () => {
  it('has no icon tiles or tinted tones', () => {
    expect(dash).not.toMatch(/IconTile|kpiTone|actionTone|ring-(primary|emerald|orange|amber|violet)-100/)
    expect(dash).not.toMatch(/shadow-card|rounded-2xl/)
  })
  it('lists what needs action before the totals', () => {
    expect(dash.indexOf("t(canAct ? 'today.needsAction'")).toBeGreaterThan(-1)
    expect(dash.indexOf("t(canAct ? 'today.needsAction'")).toBeLessThan(dash.indexOf('{/* Totals */}'))
  })
  it('shows totals as large mono numbers', () => {
    expect(dash).toMatch(/num [^"]*text-3xl/)
  })
  it('charts in ink plus one status colour, from tokens (no stock hex)', () => {
    expect(chart).not.toMatch(/#10b981|#f59e0b|#ef4444/i)
    for (const v of ['--action', '--border-strong', '--danger']) expect(chart).toContain(v)
  })
  it('chart colours reach 3:1 against the surface in light and dark', () => {
    const light = css.match(/:root\s*\{([^}]*)\}/)![1]
    const dark = css.match(/\.dark\s*\{([^}]*)\}/)![1]
    for (const block of [light, dark]) {
      for (const c of ['action', 'border-strong', 'danger']) expect(ratio(rgb(block, c), rgb(block, 'surface'))).toBeGreaterThanOrEqual(3)
    }
  })
})
