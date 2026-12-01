import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-47: badges, dots and the SOS banner use the muted status tokens (contrast pairs are
// verified in tokens.test.ts); a badge always carries a word, StatusBadge also a dot.
const read = (p: string) => readFileSync(resolve(__dirname, '..', p), 'utf8')
const badge = read('components/ui/Badge.tsx')
const sos = read('components/SosBanner.tsx')

describe('status colours', () => {
  it('maps tones to the status tokens, not stock palettes', () => {
    for (const [tone, token] of [['green', 'ok'], ['yellow', 'warn'], ['orange', 'overdue'], ['red', 'danger']]) {
      expect(badge).toMatch(new RegExp(`${tone}: 'bg-${token}-bg text-${token}`))
      expect(badge).toMatch(new RegExp(`${tone}: 'bg-${token}'`))
    }
    expect(badge).not.toMatch(/emerald|amber|violet|orange-\d|red-\d|primary-\d/)
  })
  it('keeps a dot with the word on status badges', () => {
    expect(badge).toMatch(/<Badge tone=\{statusTone\[status\] \?\? 'gray'\} dot>/)
    expect(badge).toMatch(/<Badge tone=\{severityTone\[severity\] \?\? 'gray'\} dot>/)
  })
  it('SosBanner is flat SOS red', () => {
    expect(sos).not.toMatch(/gradient/)
    expect(sos).toMatch(/bg-sos text-sos-fg/)
  })
})
