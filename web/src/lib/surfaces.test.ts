import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-59: surfaces use tokens (`bg-surface`, `text-action-fg`, `border-border`...), so the
// dark theme works. Hard-coded white utilities and hex colours are rejected, except the
// files below, each with a reason.
const SRC = resolve(__dirname, '..')

/** path (relative to src) -> why a fixed colour is correct there. */
export const ALLOWED: Record<string, string> = {
  'components/Layout.tsx': 'sidebar is the always-dark ink shell in both themes (white-on-ink)',
  'components/DemoBar.tsx': 'demo banner sits on bg-ink-900 (always dark)',
  'components/SosBanner.tsx': 'SOS banner is solid red in both themes (white-on-red)',
  'bootstrap/RealmPicker.tsx': 'login hero panel is bg-ink-900; the light variant of the toggle uses tokens',
  'components/RequireSite.tsx': 'hero card is bg-ink-900 (always dark)',
  'components/BrandMark.tsx': 'logo tile ring on the brand colour',
  'pages/patrol/plan/LivePlan.tsx': 'floor-plan markers: solid status colours with a white halo that must stay white on the plan image',
  'pages/dashboard/WeeklyChart.tsx': 'hex fallbacks for recharts when a CSS variable is unreadable (jsdom/SSR)',
}

const WHITE = /(?<![\w-])(?:[a-z-]+:)*(?:bg|text|border|ring|divide|from|to|via|fill|stroke|outline|placeholder|accent|decoration|shadow)-(?:white|black)(?![\w-])/
const HEX = /#[0-9a-fA-F]{3,8}\b/

export function findHardCoded(source: string): string[] {
  return source
    .split('\n')
    .flatMap((line, i) => {
      const hit = line.match(WHITE)?.[0] ?? line.match(HEX)?.[0]
      return hit ? [`${i + 1}: ${hit}`] : []
    })
}

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) return n === 'demo' || n === 'test' ? [] : walk(p)
    return /\.tsx?$/.test(n) && !/\.test\.tsx?$/.test(n) ? [p] : []
  })
}

describe('surfaces use tokens', () => {
  it('detects a planted hard-coded white and hex colour', () => {
    expect(findHardCoded('<div className="rounded-xl bg-white p-4">')).toHaveLength(1)
    expect(findHardCoded('<b className="md:hover:text-white">')).toHaveLength(1)
    expect(findHardCoded('const c = "#ffffff"')).toHaveLength(1)
    expect(findHardCoded('<div className="bg-surface text-action-fg bg-white-ish-not">')).toHaveLength(0)
  })

  it('components and pages have no hard-coded white or hex colours outside the allowlist', () => {
    const offenders: string[] = []
    for (const dir of ['components', 'pages', 'bootstrap']) {
      for (const file of walk(join(SRC, dir))) {
        const rel = relative(SRC, file).split('\\').join('/')
        if (ALLOWED[rel]) continue
        for (const hit of findHardCoded(readFileSync(file, 'utf8'))) offenders.push(`${rel}:${hit}`)
      }
    }
    expect(offenders).toEqual([])
  })

  it('every allowlist entry exists and has a reason', () => {
    for (const [rel, why] of Object.entries(ALLOWED)) {
      expect(why.length, rel).toBeGreaterThan(10)
      expect(() => statSync(join(SRC, rel)), rel).not.toThrow()
    }
  })
})
