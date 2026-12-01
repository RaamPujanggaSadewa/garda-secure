import { readFileSync, readdirSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-46: radius scale 6 / 10 / full-for-dots; flat cards; overlay shadow only on Modal and Popover.
const dir = resolve(__dirname, '../components/ui')
const files = readdirSync(dir).filter((f) => /\.tsx?$/.test(f) && !/\.test\./.test(f))
const read = (f: string) => readFileSync(join(dir, f), 'utf8')

describe('components/ui shape', () => {
  it('does not use rounded-2xl or rounded-3xl', () => {
    expect(files.filter((f) => /rounded-(2xl|3xl)/.test(read(f)))).toEqual([])
  })
  it('uses shadows only for overlays (Modal, Popover) and the sticky-column cue', () => {
    const hits = files.filter((f) => /shadow-(card|sm|lg|md|raised|primary|\[)/.test(read(f).replace(/shadow-\[-10px[^\]]*\]/g, '')))
    expect(hits).toEqual([])
    for (const f of files.filter((f) => /shadow-overlay/.test(read(f)))) expect(['Modal.tsx', 'Popover.tsx']).toContain(f)
  })
  it('keeps rounded-full for dots, bars, avatars and the switch only', () => {
    for (const f of ['Badge.tsx', 'FilterChips.tsx', 'Tabs.tsx']) {
      const withoutDots = read(f).replace(/h-2 w-2 rounded-full|absolute inline-flex h-full w-full animate-ping2 rounded-full/g, '')
      expect(withoutDots, f).not.toMatch(/rounded-full/)
    }
  })
  it('every button, tab and chip shows a 2px focus ring', () => {
    for (const f of ['styles.ts', 'Tabs.tsx', 'FilterChips.tsx', 'Switch.tsx', 'PeriodStepper.tsx']) expect(read(f), f).toMatch(/focus-visible:ring-2/)
  })
})
