import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { render } from '@testing-library/react'
import { ListChecks } from 'lucide-react'
import { describe, expect, it } from 'vitest'
import { ActionStrip } from './ActionStrip'

const read = (p: string) => readFileSync(resolve(__dirname, '../..', p), 'utf8')

describe('ActionStrip', () => {
  it('puts the main action last, after the dismiss, whatever order the props come in', () => {
    const { container } = render(
      <ActionStrip icon={ListChecks} title="Title" action={<a href="/x">Main</a>} dismiss={<button type="button">Later</button>} />,
    )
    const actions = container.querySelector('[data-strip-actions]')!
    expect(Array.from(actions.children).map((c) => c.textContent)).toEqual(['Later', 'Main'])
  })

  it('labels the landmark by its title when rendered as an aside', () => {
    const { getByRole } = render(<ActionStrip as="aside" icon={ListChecks} title="Push hint" action={<a href="/x">Main</a>} />)
    expect(getByRole('complementary', { name: 'Push hint' })).toBeInTheDocument()
  })

  it('Today strips are built from ActionStrip, not hand-rolled', () => {
    const strip = /rounded-xl border border-gray-200 bg-surface px-4 py-2\.5/
    expect(read('pages/Dashboard.tsx')).not.toMatch(strip)
    expect(read('components/PushNudge.tsx')).not.toMatch(strip)
  })
})
