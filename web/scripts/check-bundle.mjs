// Entry-chunk budget. The dist index.html names the entry script; its
// gzip size is what a first visit pays before any route chunk. The budget
// carries ~9% headroom over the 165KB it was set at -- growing past it is
// a decision to make here, with the new number, not an accident.
import { readFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const BUDGET_BYTES = 180_000

const dist = new URL('../../webui/dist/', import.meta.url)
const index = readFileSync(new URL('index.html', dist), 'utf8')
const match = index.match(/src="(\/assets\/[^"]+\.js)"/)
if (!match) {
  console.error('check-bundle: no entry script in dist/index.html (build first?)')
  process.exit(1)
}
const entry = match[1].replace(/^\//, '')
const size = gzipSync(readFileSync(new URL(entry, dist))).length
console.log(`check-bundle: entry ${entry} = ${size} bytes gzip (budget ${BUDGET_BYTES})`)
if (size > BUDGET_BYTES) {
  console.error('check-bundle: entry chunk over budget. Split a heavy import ' +
    '(lazy route, dynamic import) or raise the budget here with a reason.')
  process.exit(1)
}
