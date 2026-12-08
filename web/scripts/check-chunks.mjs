// Checks the chunk split of a built app (CI, after `npm run build`):
//   node scripts/check-chunks.mjs [dist]
// The React renderer lives in the `react` chunk only, and the entry page does
// not load the charts chunk (charts are lazy). A bundler upgrade can break
// either one without failing the build or any test.
import { readFileSync, readdirSync } from 'node:fs'
import path from 'node:path'

const dist = process.argv[2] ?? 'dist'
const assets = path.join(dist, 'assets')
const scripts = readdirSync(assets).filter((f) => f.endsWith('.js'))
const errors = []

// A property react-dom puts on its root DOM node; it survives minification.
const renderer = scripts.filter((f) => readFileSync(path.join(assets, f), 'utf8').includes('__reactContainer$'))
if (renderer.length !== 1 || !renderer[0].startsWith('react-')) {
  errors.push(`React renderer must be in the react chunk only, found in: ${renderer.join(', ') || 'no file'}`)
}

const html = readFileSync(path.join(dist, 'index.html'), 'utf8')
if (!scripts.some((f) => f.startsWith('charts-'))) errors.push('no charts chunk')
if (html.includes('/assets/charts-')) errors.push('index.html loads the charts chunk up front')

if (errors.length) {
  console.error(errors.join('\n'))
  process.exit(1)
}
console.log(`chunk split ok: renderer in ${renderer[0]}`)
