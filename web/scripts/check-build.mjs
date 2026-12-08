// Checks a built app (CI, after `npm run build`):
//   node scripts/check-build.mjs [dist]
// A bundler upgrade can break any of these without failing the build or a test:
// - the React renderer, router and query stay in the `react` chunk, axios in
//   `vendor`, recharts in `charts`, and the entry page does not load charts;
// - the CSS has no media query range syntax: Safari before 16.4 skips such
//   rules, and the build targets (vite.config.ts) still include Safari 16.0.
import { readFileSync, readdirSync } from 'node:fs'
import path from 'node:path'

const dist = process.argv[2] ?? 'dist'
const assets = path.join(dist, 'assets')
const scripts = readdirSync(assets).filter((f) => f.endsWith('.js'))
const errors = []

// Each marker is a string that survives minification and marks one library.
const homes = {
  __reactContainer$: 'react', // react-dom, the renderer
  __reactRouterVersion: 'react', // react-router-dom
  'No QueryClient set': 'react', // @tanstack/react-query
  ERR_BAD_OPTION_VALUE: 'vendor', // axios
  'recharts-wrapper': 'charts',
}
const sources = scripts.map((f) => [f, readFileSync(path.join(assets, f), 'utf8')])
for (const [marker, chunk] of Object.entries(homes)) {
  const found = sources.filter(([, code]) => code.includes(marker)).map(([f]) => f)
  if (found.length !== 1 || !found[0].startsWith(`${chunk}-`)) {
    errors.push(`"${marker}" must be in the ${chunk} chunk only, found in: ${found.join(', ') || 'no file'}`)
  }
}

const html = readFileSync(path.join(dist, 'index.html'), 'utf8')
if (html.includes('/assets/charts-')) errors.push('index.html loads the charts chunk up front')

for (const f of readdirSync(assets).filter((f) => f.endsWith('.css'))) {
  if (/@media[ (][^{]*[<>]/.test(readFileSync(path.join(assets, f), 'utf8'))) {
    errors.push(`${f} has a media query in range syntax`)
  }
}

if (errors.length) {
  console.error(errors.join('\n'))
  process.exit(1)
}
console.log('build ok: chunk split and CSS media queries')
