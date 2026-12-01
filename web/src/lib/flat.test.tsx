import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { renderToStaticMarkup } from 'react-dom/server'
import { Building2 } from 'lucide-react'
import { describe, expect, it } from 'vitest'
import { IconTile } from '../components/ui/IconTile'

// TAQ-45: no gradients or tinted icon tiles (Buku Jaga is flat ink on paper).
function files(dir: string): string[] {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    if (statSync(p).isDirectory()) return files(p)
    return /\.(tsx?|css)$/.test(f) && !/\.test\./.test(f) ? [p] : []
  })
}
const src = resolve(__dirname, '..')

describe('flat surfaces', () => {
  it('uses gradients only in SosBanner', () => {
    const hits = files(src).filter((f) => /gradient/.test(readFileSync(f, 'utf8')))
    expect(hits.map((f) => f.slice(src.length + 1))).toEqual(['components/SosBanner.tsx'])
  })

  it.each(['blue', 'green', 'amber', 'red', 'orange', 'gray'] as const)('IconTile %s has no tint or ring', (tone) => {
    const html = renderToStaticMarkup(<IconTile icon={Building2} tone={tone} />)
    expect(html).not.toMatch(/\bbg-|\bring-|violet/)
    expect(html).toContain('stroke-width="1.5"')
  })
})
