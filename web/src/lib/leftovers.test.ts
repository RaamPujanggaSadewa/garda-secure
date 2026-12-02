import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// Visual pass after TAQ-45..49: leftovers of the old look in shared pieces.
const read = (p: string) => readFileSync(resolve(__dirname, '..', p), 'utf8')

describe('no leftovers of the old look', () => {
  it('amended marks are neutral, not violet', () => {
    expect(read('components/AmendedBadge.tsx')).not.toMatch(/violet/)
    expect(read('pages/incidents/IncidentDrawer.tsx')).not.toMatch(/violet/)
  })
  it('page header and push nudge have no icon tile', () => {
    expect(read('components/ui/States.tsx')).not.toMatch(/h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-white/)
    expect(read('components/PushNudge.tsx')).not.toMatch(/bg-red-50|rounded-2xl|shadow-card/)
  })
  it('dashboard actions wrap instead of truncating', () => {
    expect(read('pages/Dashboard.tsx')).not.toMatch(/truncate text-sm font-medium text-gray-900">\{a\.title\}/)
  })
})
