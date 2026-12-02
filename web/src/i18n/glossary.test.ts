import { readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

// TAQ-54: terminology rules of docs/glossary.md, enforced over every UI string.
// Any violation fails; ALLOWED is only for a justified exception (TAQ-55 emptied it).
const dir = resolve(__dirname)
const files = readdirSync(dir).filter((f) => /^(?:[\w.]+\.)?(?:id|en)\.ts$/.test(f) && !f.includes('.test.'))

type Rule = { name: string; lang: 'id' | 'en' | 'both'; re: RegExp }
const RULES: Rule[] = [
  { name: 'galat', lang: 'id', re: /\bgalat\b/i },
  { name: 'sinkron', lang: 'id', re: /sinkron/i },
  { name: 'mnt', lang: 'id', re: /\bmnt\b/i },
  { name: 'petugas', lang: 'id', re: /\bpetugas\b/i },
  { name: 'silakan', lang: 'id', re: /\bsilakan\b/i },
  { name: 'e-mail', lang: 'both', re: /\be-mail\b/i },
  { name: 'EMAIL', lang: 'both', re: /\bEMAIL\b/ },
  { name: 'NIK/ID', lang: 'both', re: /NIK\/ID/ },
  { name: 'exclamation', lang: 'both', re: /!/ },
]

/** [file, key, value] of every `'key': 'value'` entry of a dictionary file. */
export function entries(file: string): [string, string, string][] {
  const text = readFileSync(resolve(dir, file), 'utf8')
  const re = /'([\w.-]+)':\s*('(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"|`[^`]*`)/g
  return [...text.matchAll(re)].map((m) => [file, m[1], m[2].slice(1, -1)])
}

export function violations(): string[] {
  const out: string[] = []
  for (const f of files) {
    const lang = /(?:^|\.)id\.ts$/.test(f) ? 'id' : 'en'
    for (const [file, key, value] of entries(f)) {
      for (const r of RULES) {
        if ((r.lang === 'both' || r.lang === lang) && r.re.test(value)) out.push(`${file}::${key}::${r.name}`)
      }
    }
  }
  return out.sort()
}

const ALLOWED: string[] = []

describe('glossary: banned words', () => {
  it('scans the dictionaries', () => {
    expect(files.length).toBeGreaterThan(10)
    expect(entries('id.ts').length).toBeGreaterThan(50)
  })
  it('has no violations outside the allowlist', () => {
    const fresh = violations().filter((v) => !ALLOWED.includes(v))
    expect(fresh).toEqual([])
  })
  it('keeps the allowlist honest (no entry that is already fixed)', () => {
    const now = new Set(violations())
    expect(ALLOWED.filter((a) => !now.has(a))).toEqual([])
  })
})
