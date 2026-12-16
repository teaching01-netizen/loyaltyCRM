// Local Docker only. Uses a private disposable database and prints no credentials.
import assert from 'node:assert/strict'
import { execFile, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { setTimeout as sleep } from 'node:timers/promises'
import { promisify } from 'node:util'

const jsQR = createRequire(new URL('../web/package.json', import.meta.url))('jsqr')
const image = process.argv[2] || 'checkin:clamd'
const net = 'checkin-' + randomBytes(6).toString('hex')
const db = net + '-db', app = net + '-app'
const port = 19437
const origin = 'https://class.example.org'
const qrKey = randomBytes(32).toString('base64')
const env = { ...process.env, QR_SECRET: qrKey, POSTGRES_PASSWORD: randomBytes(24).toString('hex') }
const run = ['run', '--network', net, '-e', 'APP_ENV=prod', '-e', 'DATABASE_URL', '-e', 'QR_SECRET',
  '-e', 'PORT=' + port, '-e', 'CHECKIN_PUBLIC_ORIGIN=' + origin, '-e', 'TRUST_PROXY=true']
function docker(...args) {
  const r = spawnSync('docker', args, { env, encoding: 'utf8', timeout: 120000 })
  if (r.status !== 0) throw Error('Docker ' + args[0] + ' failed: ' + (r.stderr || r.error).toString().replace(/.*password.*/gi, '[redacted]'))
  return (r.stdout + r.stderr).trim()
}
function target(name) {
  env.DATABASE_URL = 'postgres://postgres:' + env.POSTGRES_PASSWORD + '@' + db + ':5432/' + name
}
const sql = (q, name = 'scratch') => docker('exec', db, 'psql', '-U', 'postgres', '-d', name, '-XAtq', '-v', 'ON_ERROR_STOP=1', '-c', q)
const migrate = cmd => docker(...run, '--rm', image, 'migrate', cmd)
const version = () => assert.match(migrate('version'), /version=28 dirty=false/)
const base = 'http://127.0.0.1:' + port
let cookie = '', csrf = ''
async function request(path, status = 200, body, headers = {}) {
  const form = body instanceof FormData
  const r = await fetch(base + path, {
    method: body === undefined ? 'GET' : 'POST', redirect: 'error', signal: AbortSignal.timeout(path.endsWith('/stream') ? 360000 : 40000),
    headers: { cookie, 'X-CSRF-Token': csrf, 'X-Real-IP': '192.0.2.5',
      ...(!form && body !== undefined ? { 'Content-Type': 'application/json' } : {}), ...headers },
    body: form ? body : JSON.stringify(body),
  })
  assert.equal(r.status, status, path.replace(/checkin\/.*/, 'checkin/[token]') + ' returned ' + r.status)
  return r
}
async function start() {
  const t = performance.now()
  docker(...run, '-d', '--name', app, '-p', '127.0.0.1:' + port + ':' + port, image)
  for (let i = 0; i < 1200; i++) {
    try {
      const r = await fetch(base + '/readyz')
      if (r.ok && (await r.json()).database === 'ok') {
        console.log('ready ms', Math.round(performance.now() - t))
        return
      }
    } catch {}
    if (i % 20 === 0 && docker('inspect', '-f', '{{.State.Running}}', app) !== 'true') {
      throw Error('API stopped before readiness: ' + docker('logs', app).slice(-600))
    }
    await sleep(500)
  }
  throw Error('readiness timeout')
}
function stop(secrets = []) {
  docker('stop', '-t', '20', app)
  assert.equal(docker('inspect', '-f', '{{.State.ExitCode}}', app), '0')
  const log = docker('logs', app)
  assert(log.split('\n').map(line => JSON.parse(line)).some(row => row.msg === 'shutting down'))
  for (const secret of [qrKey, env.POSTGRES_PASSWORD, 'admin@warwick.test', 'W999991', '0000000001', ...secrets])
    assert(!log.includes(secret), 'sensitive value in API logs')
  docker('rm', app)
}
function decode(svg) {
  const n = +svg.match(/viewBox="0 0 (\d+)/)[1] * 5
  const data = new Uint8ClampedArray(n * n * 4).fill(255)
  for (const [, x, y, w] of svg.matchAll(/<rect x="(\d+)" y="(\d+)" width="(\d+)"/g))
    for (let j = 0; j < 5; j++) {
      const offset = ((y * 5 + j) * n + x * 5) * 4
      data.fill(0, offset, offset + w * 20)
    }
  return jsQR(data, n, n)?.data
}
const png = readFileSync(new URL('../web/public/apple-touch-icon.png', import.meta.url))
// One grayscale pixel, encoded by Go's image/jpeg.
const jpeg = Buffer.from('/9j/2wCEAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDIBCQkJDAsMGA0NGDIhHCEyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMjIyMv/AAAsIAAEAAQEBEQD/xADSAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+v/aAAgBAQAAPwD5/r//2Q==', 'base64')
const eicar = Buffer.from('WDVPIVAlQEFQWzRcUFpYNTQoUF4pN0NDKTd9JEVJQ0FSLVNUQU5EQVJELUFOVElWSVJVUy1URVNULUZJTEUhJEgrSCo=', 'base64')
async function upload(data, status) {
  const form = new FormData()
  const ext = data === jpeg ? 'jpeg' : 'png'
  form.set('file', new Blob([data], { type: 'image/' + ext }), 'scan.' + ext)
  return (await request('/api/v1/media', status, form)).json()
}

async function verify() {
  docker('network', 'create', net)
  docker('run', '-d', '--name', db, '--network', net, '-e', 'POSTGRES_PASSWORD', '-e', 'POSTGRES_DB=scratch', 'postgres:16-alpine')
  for (let i = 0; i < 60; i++) {
    if (spawnSync('docker', ['exec', db, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres']).status === 0) break
    await sleep(300)
  }
  console.log('PG version, max connections', sql('show server_version; show max_connections'))
  target('scratch')
  console.log(migrate('up'))
  version()
  assert.match(migrate('up'), /sanitized=0/)
  // Return this empty scratch schema to the last version with plaintext phone columns.
  docker(...run, '--rm', image, 'sh', '-ec', 'for i in 1 2 3 4 5; do migrate down; done')
  assert.match(migrate('version'), /version=23 dirty=false/)
  sql("insert into students(wcode,first_name_en,last_name_en,phone,parent_phone) values ('W999991','Test','Only','0000000001','0000000002')")
  await Promise.all([1, 2].map(() => promisify(execFile)('docker', [...run, '--rm', image, 'migrate', 'up'], { env, timeout: 90000 })))
  version()
  assert.equal(sql('select count(*) from students where phone_hash is not null and phone_enc is not null and parent_phone_hash is not null and parent_phone_enc is not null'), '1')
  assert.equal(sql("select count(*) from information_schema.columns where table_name='students' and column_name in ('phone','parent_phone')"), '0')
  console.log('migration race and backfill passed')
  await start()
  assert.equal(docker('exec', app, 'cat', '/proc/1/comm'), 'api')
  assert.notEqual(docker('exec', app, 'id', '-u'), '0')
  console.log(docker('exec', app, 'clamdscan', '--version'))
  console.log(docker('stats', '--no-stream', '--format', '{{.Name}} {{.MemUsage}}', app, db))
  assert.equal((await (await request('/healthz')).json()).status, 'ok')
  const root = await request('/')
  assert.equal(root.headers.get('cache-control'), 'no-cache')
  assert(root.headers.has('strict-transport-security') && root.headers.has('content-security-policy'))
  const html = await root.text()
  assert.equal(await (await request('/courses')).text(), html)
  assert.match((await request(html.match(/src="(\/assets\/[^"]+\.js)"/)[1])).headers.get('cache-control'), /immutable/)
  assert.match((await request('/api/v1/unknown', 404)).headers.get('content-type'), /problem\+json/)
  await request('/assets/missing.js', 404)
  console.log('embedded app, headers and API passed')
  const pw = docker(...run, '--rm', image, 'seed', '-generate-password').match(/initial password .*: (\S+)/)?.[1]
  assert(pw && sql('select count(*) from users') === '1' && sql('select count(*) from courses') === '0')
  const login = await request('/api/v1/auth/login', 200, { email: 'admin@warwick.test', password: pw })
  const me = await login.json()
  assert(me.must_change_password)
  const cookies = login.headers.getSetCookie()
  assert(cookies.some(s => s.startsWith('__Host-sid=') && s.includes('HttpOnly') && s.includes('Secure') && !s.includes('Domain=')))
  cookie = cookies.map(s => s.split(';')[0]).join('; ')
  csrf = me.csrf_token
  await request('/api/v1/courses', 403)
  const change = { current_password: pw, new_password: randomBytes(24).toString('hex') }
  await request('/api/v1/auth/password/change', 403, change, { 'X-CSRF-Token': '' })
  await request('/api/v1/auth/password/change', 204, change)
  await request('/api/v1/courses')
  console.log('forced password and CSRF passed')
  sql(`insert into campaigns(code,name,kind,points,limit_per_student) values ('C9999','QA','attendance',10,1);
    insert into courses(name,teacher_id,starts_on,ends_on,created_by) select 'QA',id,current_date-1,current_date+1,id from users;
    insert into course_campaigns values (1,1,'attendance');
    insert into attendance_sessions(course_id,campaign_id,seq,name) values (1,1,1,'QA');
    insert into enrollments(course_id,student_id) select 1,id from students;`)
  const student = () => request('/api/v1/student/login', 200, { wcode: 'W999991', phone: '0000000001' })
  await student()
  assert.equal(sql('select host(ip) from student_login_attempts limit 1'), '192.0.2.5')
  const room = '/api/v1/sessions/1'
  const stream = await request(room + '/stream')
  assert.match(stream.headers.get('content-type'), /event-stream/)
  const { qr } = await (await request(room + '/open', 200, {})).json()
  assert(decode(qr.svg) === origin + '/checkin/' + qr.token, 'wrong encoded origin or token')
  const scan = status => request('/api/v1/checkin/' + qr.token, status, { wcode: 'W999991' })
  await scan(201)
  assert((await (await scan(200)).json()).already)
  await request(room + '/qr/restart', 200, {})
  await scan(410)
  const ledger = () => sql('select count(*),sum(points) from points_ledger')
  assert.equal(ledger(), '1|10')
  console.log('phone login, projected SVG decode, check-in, duplicate, stale QR passed')
  const t = performance.now()
  const media = await upload(png, 201)
  console.log('clean upload ms', Math.round(performance.now() - t))
  for (const path of [media.url, '/media/' + media.id])
    assert(png.equals(Buffer.from(await (await request(path)).arrayBuffer())))
  const photo = await upload(jpeg, 201)
  assert(jpeg.equals(Buffer.from(await (await request(photo.url)).arrayBuffer())))
  assert.match((await upload(eicar, 422)).detail, /failed the virus check/)
  await upload(Buffer.concat([png, eicar]), 422)
  for (const [bytes, expected] of [[png, 0], [eicar, 1]]) {
    const scan = spawnSync('docker', ['exec', '-i', app, 'sh', '-ec',
      'cat >/tmp/fixture; checkin-scan /tmp/fixture'], { input: bytes })
    assert.equal(scan.status, expected)
  }
  assert.equal(sql('select count(*) from media_assets'), '2')
  console.log('clean and infected uploads passed')
  const size = sql('select pg_database_size(current_database())')
  console.log('DB bytes', size)
  docker('exec', db, 'createdb', '-U', 'postgres', 'restored')
  docker('exec', db, 'sh', '-ec', 'pg_dump -U postgres -Fc scratch > /tmp/test.dump && pg_restore -U postgres -d restored --exit-on-error /tmp/test.dump')
  for (const table of ['points_ledger', 'students', 'media_assets', 'users', 'schema_migrations']) {
    const digest = 'select md5(string_agg(row_to_json(t)::text, chr(10) order by row_to_json(t)::text)) from ' + table + ' t'
    assert(sql(digest) === sql(digest, 'restored'), 'restore mismatch ' + table)
  }
  const secrets = [pw, change.new_password, csrf, qr.token, cookie.split(';')[0].split('=')[1]]
  stop(secrets)
  const frames = await stream.text()
  assert.match(frames, /event: /)
  const last = [...frames.matchAll(/^id: (\d+)/gm)].at(-1)[1]
  target('restored')
  assert.match(migrate('up'), /sanitized=0/)
  version()
  await start()
  await student()
  const resumed = await request(room + '/stream', 200, undefined, { 'Last-Event-ID': last })
  const reader = resumed.body.getReader()
  let received = ''
  while (!received.includes('event: resync')) {
    const chunk = await reader.read()
    assert(!chunk.done)
    received += Buffer.from(chunk.value).toString()
  }
  await reader.cancel()
  assert.equal(ledger(), '1|10')
  console.log('SIGTERM, JSON logs, restore, session, phone login, SSE resync passed')
  // Damage only the throwaway container after startup, leaving the daemon live.
  for (const cmd of ['mv /var/lib/clamav/daily.cvd /tmp/daily', 'echo corrupt > /var/lib/clamav/daily.cvd']) {
    docker('exec', '-u', '0', app, 'sh', '-ec', cmd)
    assert.match((await upload(png, 503)).detail, /virus check unavailable/)
  }
  assert.equal(sql('select count(*) from media_assets', 'restored'), '2')
  const logout = await request('/api/v1/auth/logout', 204, {})
  assert.match(logout.headers.get('clear-site-data'), /"cookies", "storage"/)
  assert(logout.headers.getSetCookie().filter(c => c.includes('Max-Age=0')).length >= 2)
  await request('/api/v1/auth/me', 401)
  cookie = csrf = ''
  const again = await request('/api/v1/auth/login', 200, { email: 'admin@warwick.test', password: change.new_password })
  assert(!(await again.json()).must_change_password)
  stop(secrets)
  console.log('missing and corrupt signatures fail closed, logout passed')
}
try {
  await verify()
} finally {
  spawnSync('docker', ['rm', '-fv', app, db])
  spawnSync('docker', ['network', 'rm', net])
}
