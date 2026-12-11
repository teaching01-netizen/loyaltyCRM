// Initial-JS budget. The dist index.html names the entry script plus any
// modulepreload chunks a first visit pays for before any route chunk.
// The budget carries ~9% headroom over the 165KB it was set at -- growing
// past it is a decision to make here, with the new number, not an
// accident. Counting the preload total (not just the entry file) keeps a
// future vendor split honest: splitting changes caching, not first paint.
import { readFileSync, readdirSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const BUDGET_BYTES = 180_000
const ROUTE_WARN_BYTES = 50_000

const dist = new URL('../../webui/dist/', import.meta.url)
const index = readFileSync(new URL('index.html', dist), 'utf8')
const initial = [
  ...new Set(
    [...index.matchAll(/(?:src|href)="(\/assets\/[^"]+\.js)"/g)].map((m) =>
      m[1].replace(/^\//, ''),
    ),
  ),
]
if (initial.length === 0) {
  console.error('check-bundle: no entry script in dist/index.html (build first?)')
  process.exit(1)
}
const gz = (file) => gzipSync(readFileSync(new URL(file, dist))).length
const entrySize = gz(initial[0])
const initialTotal = initial.reduce((sum, file) => sum + gz(file), 0)
console.log(`check-bundle: entry ${initial[0]} = ${entrySize} bytes gzip (budget ${BUDGET_BYTES})`)
console.log(
  `check-bundle: initial JS (${initial.length} file${initial.length === 1 ? '' : 's'}) = ${initialTotal} bytes gzip (budget ${BUDGET_BYTES})`,
)
if (initialTotal > BUDGET_BYTES) {
  console.error('check-bundle: initial JS over budget. Split a heavy import ' +
    '(lazy route, dynamic import) or raise the budget here with a reason.')
  process.exit(1)
}

// Route chunks are lazy, so they warn instead of failing: a chunk that
// crosses the line is a prompt to check what it imported, not yet a breach.
const assetsDir = new URL('assets/', dist)
for (const file of readdirSync(assetsDir)) {
  if (!file.endsWith('.js') || initial.includes('assets/' + file)) continue
  const size = gz('assets/' + file)
  if (size > ROUTE_WARN_BYTES) {
    console.warn(
      `check-bundle: route chunk assets/${file} = ${size} bytes gzip (warn over ${ROUTE_WARN_BYTES})`,
    )
  }
}