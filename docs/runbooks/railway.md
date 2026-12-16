# Check-in on Railway

Use one project, one production environment and two services. Keep one app replica and one private PostgreSQL primary in [Singapore](https://docs.railway.com/deployments/regions) (`asia-southeast1-eqsg3a`). No frontend service, public DB port, app volume, custom domain or legacy import. Staff and student browsers must use the same HTTPS origin. The classroom hub and login limits live in memory. Increase CPU or memory vertically until external fan-out and rate limiting are designed.

## Live verification · 16 December 2026

**Minimum tier verified. Synthetic use only.** [Project](https://railway.com/project/e8c52747-d018-46bc-831d-df5a8b7a8c11) → production → [staff login](https://warwickreward.up.railway.app/login). One checkin replica and private Postgres 18.7 in Singapore. Keep Hobby and the shared $40 hard cap. The prior workspace forecast of $35.09 excluded this app. Check usage before further testing. No school records until backups and recovery are verified. Railway refused manual snapshots, schedules and PITR on Hobby. The logical restore below leaves no retained backup.

GitHub source is pinned to `acaf46b07bd4da7f719563c1ebe4cc159cb39c14` on `codex/railway`. Deployment `77e1b1a1-dc0d-4f87-ac2b-af86fa819366` succeeded after renaming the Railway domain and setting CHECKIN_PUBLIC_ORIGIN. Use this SHA for the build in §1. For future releases select the reviewed SHA in the service source and verify its effective settings before deployment. Skip resource creation, CLI upload and bootstrap for this existing installation.

**Rebuild with updated signatures before 20 Dec 2026 06:26 UTC (13:26 Bangkok).** Verify the installed signature timestamp after rebuilding. Daily 28210 dates from 13 Dec 06:26 UTC. Startup and upload checks fail closed after seven days. No automatic refresh. CLI 5.89.3 reports railway.json support through 1 Jan 2027. Move to supported infrastructure configuration and repeat a clean provisioning test before relying on automation.

| Check | Live evidence |
|---|---|
| Build and release | main lacked a Linux amd64 module checksum. fead54b fixed the build. The initial GitHub connection omitted pre-deploy and exposed an empty schema. Took it offline and explicitly configured migrate up, /readyz (600 s), Singapore, one replica, drain 20 s, overlap 0 and five retries. acaf46b also rejects dirty or pre-28 schemas at startup and fixes duplicate logout cookies. Targeted Go tests and readonly Linux amd64 build passed. |
| Runtime | Railway deployment list showed /usr/local/bin/migrate up. Logs showed clean v28 at 09:53:13 UTC and listening at 09:53:32 UTC. This interval excludes build and scheduling. SSH on the same revision showed api PID 1 and clamd running as nobody, container memory 1,137,664,000 bytes. Database size 10 MB on a 5 GB volume. |
| HTTPS and auth | SPA, hashed asset, unknown API route, readiness, one-time admin, forced password gate, CSRF denial, password change, new login, secure session and logout passed. A sampled prior log contained a masked token route and no matches for tested credentials, synthetic identity or PostgreSQL URL prefix. Browser enforcement and distinct network throttle checks remain open. |
| Upload and recovery | Live PNG round trip succeeded. EICAR returned virus-specific 422. Only one asset persisted. PG18 pg_dump -Fc piped into pg_restore --exit-on-error in a temporary DB matched clean v28 and counts for users, encrypted phones, assets, ledger and rooms (1,1,1,0,1). Dropped the scratch DB. Snapshot recovery and live rollback remain untested. |
| QR and continuity | Observed session, QR and heartbeat events, disconnect on redeploy and resync with Last-Event-ID. Student phone login survived redeploy. Decoded fresh SVG to the exact new HTTPS origin and verified 410 after restart. QA verification course 1 has a closed room and zero awards. Reuse it for §6 with the operator. Human phone scan, roster and single-award proof remain open. |

## 1. Freeze and prove the release

The evidence table in section 8 records the tested candidate. The CLI upload path is an alternative for an unconnected project. Do not run `railway up` from the working directory. Railway uploads files before Docker filters the context. Export only the exact build inputs from a reviewed commit. No Git history, documentation, lakes, logs, captures or operator configuration travel with it.

```sh
set -euo pipefail
sha=$(git rev-parse "${RELEASE_REV:-HEAD}^{commit}")
release=$(mktemp -d)
git archive "$sha" Dockerfile .dockerignore railway.json go.mod go.sum deploy \
  cmd/api cmd/migrate cmd/seed db internal webui/embed.go \
  web/package.json web/package-lock.json web/tsconfig.json web/vite.config.ts \
  web/index.html web/public web/scripts/check-bundle.mjs web/src | tar -xf - -C "$release"
test ! -e "$release/webui/dist" && test ! -e "$release/web/node_modules"
find "$release" -type f | sort
docker build --pull --no-cache --progress=plain -t "checkin:$sha" "$release"
(cd web && npm ci)
# Run the harness from the same trusted checkout with web dependencies installed.
node scripts/railway-smoke.mjs "checkin:$sha"
```

Keep the upload export pristine. On macOS with Homebrew Docker, point the CLI at a running engine with the Buildx plugin enabled. Use Node 22, Python 3 and a free loopback port 19437 for the tests. Run npm and the smoke script from a separate clean checkout. Inspect the context using a temporary Dockerfile on stdin and a destination outside the source tree.

```sh
context=$(mktemp -d)
printf 'FROM scratch\nCOPY . /\n' | docker build -f - --output "type=local,dest=$context" "$release"
find "$context" -type f | sort
docker image inspect "checkin:$sha" --format '{{.Id}} {{.Size}} {{.Config.User}}'
docker history --no-trunc "checkin:$sha"
python3 scripts/railway-layers.py "checkin:$sha" "$context"
```

Record the SHA, platform, size, signature version and test results. The Dockerfile makes the dependency on the Vite output explicit and controls the runtime packages, UID and release tools. Railpack or Nixpacks detection alone cannot enforce these requirements. The API has no migration or seed startup action. Keep seed for private SSH bootstrap and recovery, restricted to deploy operators with database access. It has no HTTP endpoint.

## 2. Confirm the account before creating resources

Use Railway CLI 5.89.3 or verify the flags again. Sign in interactively. Confirm the workspace, billing plan, credits, limits and approved spend in the dashboard. Never upgrade automatically. If a project already exists, link it and verify its contents instead of creating a duplicate.

```sh
railway login
railway whoami
railway list
railway init --name checkin --workspace "$workspace"
railway status
railway add --service checkin
railway add --database postgres
railway service list
railway volume list
railway domain --service checkin --environment production
```

Verify production is selected **before** adding services. For an existing project use `railway link --project "$project" --environment production`. Confirm only these two services exist. Copy the project ID to `project` and the exact generated hostname to `host`. In Settings verify both services and the DB volume are in Singapore before writing anything. The app region is in railway.json. Choose the DB region in service settings and verify the attached volume follows. Keep the [official template](https://docs.railway.com/databases/postgresql) intact. Check its selected image major and SQL version before accepting it. Reject versions below 16. Keep public access off and inspect the private host without printing its password.

```sh
railway postgres pitr status -s Postgres -e production
railway ssh -s Postgres -e production
# Inside the private DB container
psql -U "$PGUSER" -d "$PGDATABASE" -Atc 'show server_version; show max_connections; select pg_database_size(current_database());'
exit
```

Replace Postgres throughout with the actual template service name. Record max connections and volume size. Allow headroom for maintenance, two migration sessions, bootstrap and brief old/new pool overlap. The default 10 needs room for at least 22 plus that reserve. Reduce it if necessary.

## 3. Back up before use

In Postgres → Backups enable daily, weekly and monthly [snapshots](https://docs.railway.com/volumes/backups) and verify the first completed backup. Pro/Enterprise new template defaults can differ from an older project. Verify actual schedules. Manual snapshots require usage below the documented volume limit. Take another before every risky release.

[Continuous PITR](https://docs.railway.com/volumes/point-in-time-recovery) uses a billed Railway bucket for the WAL archive. A restore creates another service. Do not silently add either to the two-service scope. Verify eligibility and cost. If separately approved for backup storage, run `railway postgres pitr enable -s Postgres -e production` before data, then recheck status and archive coverage. Never assume continuous coverage from the presence of a schedule.

Rehearse a logical restore in isolation before real data. The harness uses the same commands inside a disposable PostgreSQL 16 container. It verifies row digests, version, phone login, media and ledger preservation with the original key. For a real drill use a private encrypted scratch destination, matching PostgreSQL client major, distinct empty database, no public access or jobs and short-lived restricted credentials. Keep dumps off the workstation and build context.

```sh
set -eo pipefail
# Scratch PostgreSQL only. Never target production for pg_restore.
createdb -U postgres restored
pg_dump -U postgres -Fc scratch | pg_restore -U postgres --exit-on-error -d restored
psql -U postgres -d restored -c 'table schema_migrations; select count(*),sum(points) from points_ledger;'
```

For native recovery freeze writes and preserve the original source. A snapshot Restore stages a volume swap on that service. Review the diff and recovery point before Deploy. Keep the original volume unmounted for reversal. Never wipe it. PITR requires explicit recovery approval for temporary extra resources. Restore to the chosen UTC time, validate the isolated target with the original key, then switch the private reference and redeploy under maintenance. Reconcile any writes after the chosen point with the owner. Do not edit ledger history. No verified restore means no production readiness.

## 4. Set production variables

Set these on **checkin** only. The [reference syntax](https://docs.railway.com/variables) requires the actual case-sensitive DB service name. The example assumes the listing says `Postgres`. Confirm its DATABASE_URL host ends in `.railway.internal` and resolves from the app's private network. Never copy the public URL or append the local sslmode option. Both migration and API use pgx via this same DSN.

| Variable | Value and reason | Apply |
|---|---|---|
| APP_ENV | `prod` for strict checks, JSON API logging, HSTS and Secure cookies | Redeploy |
| DATABASE_URL | `${{Postgres.DATABASE_URL}}` private reference after name verification | Redeploy and check migrations |
| QR_SECRET | Generate once with `openssl rand -base64 32` in a private session. Save in the owner's password manager and Railway. Verify retrieval before first migration. | Never rotate casually. Recovery needs the original key and redeploy |
| PORT / ADDR | Let Railway supply PORT. Unset ADDR, which takes precedence. Listen on all interfaces, default 8080 locally. | Redeploy for changes, verify domain target |
| MEDIA_SCAN_CMD | `checkin-scan` from this image. Verifies DB health before streaming to local clamd | Redeploy. Rebuild for new signatures |
| TRUST_PROXY | `true` only when the sole inbound edge sets X-Real-IP. No direct public container route | Redeploy |
| CHECKIN_PUBLIC_ORIGIN | `https://` plus the exact generated public hostname, no path. This goes into every QR | Redeploy and rescan a live room after any domain change |
| STATIC_DIR | Unset for the embedded SPA | Redeploy |
| QR_TTL_SECONDS / QR_ROTATIONS | Unset for 60 seconds and 5 rotations | Redeploy and retest expiry |
| DB_POOL_MAX_CONNS | Unset for 10 unless SQL capacity requires a lower cap | Redeploy |
| SEED_ADMIN_PASSWORD / SEED_TEACHER_PASSWORD | Both unset. Never put bootstrap passwords here | Redeploy if removing |
| OLD_SITE_* / FULL_SYNC_TARGET_DATABASE_URL / MIGRATION_* / DATA_DIR | All unset. Legacy sync and rebuild return 503. The local lake is ephemeral. Do not run legacy jobs or imports | Separate approval, volume, backup and credential plan before enabling |
| COLLECTION_PLACE / COLLECTION_HOURS | Unset until the school supplies pickup copy | Redeploy |

Verify the origin by decoding a projected QR, including its scheme. The same 32-byte key derives QR capabilities, phone HMACs and encryption keys. Losing or replacing it invalidates QR proofs, breaks phone login and makes stored phones unreadable. Restore it from the vault before starting any recovered database. A deliberate change needs a separately tested re-encryption and rehash migration under both keys.

```sh
railway variable set -s checkin -e production --skip-deploys \
  APP_ENV=prod 'DATABASE_URL=${{Postgres.DATABASE_URL}}' TRUST_PROXY=true \
  MEDIA_SCAN_CMD=checkin-scan "CHECKIN_PUBLIC_ORIGIN=https://$host"
# Pipe the vault's single-line value through stdin or use Railway's dashboard.
# Do not echo secrets or type them as CLI arguments.
# <vault read command> | railway variable set -s checkin -e production --skip-deploys --stdin QR_SECRET
```

## 5. Deploy and bootstrap once

```sh
railway status
railway up "$release" --path-as-root -p "$project" -s checkin -e production -m "$sha"
railway deployment list -s checkin -e production
railway service status -s checkin -e production
railway logs -s checkin -e production --lines 100
railway ssh -s checkin -e production -- migrate version
```

Match the deployment ID to the SHA. Check the [effective configuration](https://docs.railway.com/config-as-code/reference), single replica, region and private DB. [Pre-deploy](https://docs.railway.com/deployments/pre-deploy-command) runs `migrate up` in a separate container with private networking and service variables. Failure must block activation. Budget 600 seconds. Never run it on boot or via local `railway run`, which lacks private DNS. A session advisory lock spans the version read, migration to 23, keyed backfill, migration to 28 and reward sweep. The library's per-call lock alone leaves gaps. An old release can still serve during pre-deploy. Freeze writes for incompatible changes.

The [health gate](https://docs.railway.com/deployments/healthchecks) waits up to 600 seconds for `/readyz` including scanner startup and DB ping. A 200 on `/healthz` alone cannot prove DB access. Railway's deploy check is not ongoing monitoring. Verify the generated domain target matches PORT. Configure independent readiness and upload checks. [Restart on error](https://docs.railway.com/deployments/restart-policy) is capped at five. [Teardown](https://docs.railway.com/deployments/deployment-teardown) sets zero additional overlap and allows 20 seconds after SIGTERM for the API's 15-second drain.

After healthy status and verified backup, open a private, unrecorded operator terminal. Use `railway ssh -s checkin -e production` and run `seed -generate-password` once inside it. The bootstrap password prints on **stderr**. Never put it in a release hook, logs, a ticket or chat. Transfer it directly into the owner's vault with restricted sharing. Confirm the operator receives it. Sign in as `admin@warwick.test`, verify the forced-change screen and denied course access, change it to a fresh vaulted password, sign out, then sign back in. Remove the temporary credential. Re-running with the flag re-mints only while the initial password is still mandatory. After a chosen password exists use another administrator's audited Staff reset and revoke sessions. Arrange a second authorized admin before accepting data.

### Scanner operations

The app container starts clamd under the application UID on a mode-0600 Unix socket. It waits for a ping and a clean scan, then execs the API as PID 1. No scanner network service. A dead daemon blocks uploads until restart. The wrapper validates the three CVD files against build-time SHA-256 hashes and rejects a daily database aged seven days or more, even if the daemon still holds an older copy in memory. Exit 0 permits decoding, 1 rejects infection, other errors block storage. A failed upload check requires investigation even when readiness passes.

The [upstream signature image](https://docs.clamav.net/manual/Installing/Docker.html) supplies data only. Its amd64 stage is intentional on ARM hosts. Rebuild **daily** with a refreshed upstream digest and verify `clamdscan --version` and `checkin-scan --check-db` over SSH. A restart alone cannot refresh it. Check the signed daily timestamp and alert at five days. If a cached build keeps the old version, force a fresh pull or advance to a verified upstream digest before re-running the release. No scheduler has been provisioned. Boot downloads risk rate limits and a dependency on the update CDN. A running freshclam updater needs supervised updates, reload memory and writable state. Standalone clamscan exceeded the upload deadline locally. A third service violates scope. Reserve at least 2 GiB for the app until measured under real upload load. Test the actual plan ceiling.

## 6. Production acceptance

```sh
base="https://$host"
curl -fsSi "$base/healthz"
curl -fsSi "$base/readyz"
curl -fsSi "$base/"
curl -fsSi "$base/courses"
curl -isS "$base/api/v1/unknown"
curl -isS "$base/assets/missing.js"
asset=$(curl -fsS "$base/" | grep -oE '/assets/[^"]+\.js' | head -1)
curl -fsSi "$base$asset" -o /dev/null -D -
```

Compare these responses with the evidence below. In a private browser session inspect Secure, Path=/, no Domain and HttpOnly for the `__Host-sid` session. The CSRF cookie must remain script-readable. Test a protected action with and without its CSRF header. Logout must expire both cookies and clear cookies and storage. Compare two authorized client networks against stored login IPs without copying IPs into the report. Verify the [edge header](https://docs.railway.com/networking/public-networking/specs-and-limits) and account/IP throttling using controlled test accounts. Avoid locking out real staff.

Upload a small PNG and JPEG through the editor and GET both media URLs. In the approved test window submit a standard EICAR test file as the multipart file and verify a virus-specific 422 and unchanged media count. Do not corrupt live signatures. Inspect API logs privately for structured route names, shutdown and leaked identifiers, credentials, phones or tokens. Inspect edge logs separately for URL tokens and restrict their access. Re-run with the same key after a second release, verify version and existing phone login. Record actual memory, DB size, cost and elapsed times.

### Human phone checklist

1. With the school operator, create a dedicated QA attendance campaign worth 10 points, a current QA course, one class and a synthetic enrolled student with a reserved unused W-code and test phone. Keep the fixture separate from live reporting. Do not load a demo term.
2. Open the room on the projector. Use a fresh mobile browser on cellular data. Scan the projected code and verify the exact HTTPS hostname, course and class before identifying the student.
3. Confirm one check-in, live roster update and exactly one 10-point award. Scan again and verify the ledger count and balance do not change.
4. Capture a test rotation privately. Restart the cycle or wait beyond the previous rotation and grace. Confirm the old code expires. Destroy the captured code.
5. Observe the authenticated session stream, 20-second heartbeats and a real event. Disconnect and reconnect. A replayable gap can replay directly. During redeploy verify the old connection closes and a fresh hub returns `resync` for a prior positive Last-Event-ID. Check roster convergence. Railway documents [HTTP duration limits](https://docs.railway.com/networking/public-networking/specs-and-limits), so test across the 15-minute boundary too.
6. Verify student phone login again, close and archive the QA class and terminate the synthetic account under school policy. Preserve audit and ledger history. Record tester and time without credentials or photos of usable codes.

## 7. Rollback and dirty migrations

Keep the previous successful deployment ID and a snapshot before every release. Verify old binaries can read the current schema, the key, reference, domain and scanner database are still valid, and the [rollback retention window](https://docs.railway.com/deployments/deployment-actions) is open. Rollback restores image **and variables**. It cannot revert DB changes. Verify the [mutation](https://docs.railway.com/integrations/api/api-cookbook) against the current schema first.

```sh
railway deployment list -s checkin -e production
railway api describe deploymentRollback
railway api 'mutation Rollback($id: String!) { deploymentRollback(id: $id) { id } }' --raw-var "id=$previous_successful_id"
railway service status -s checkin -e production
railway ssh -s checkin -e production -- migrate version
curl -fsS "https://$host/readyz"
```

Alternatively use Deployments → previous successful release → Rollback. A redeploy of the latest deployment is not an image rollback. If the previous scanner is stale or its code incompatible, forward-fix or build a compatible previous SHA with fresh signatures and repeat all gates. Recheck session, phone, QR, SSE, media and ledger totals.

On dirty version stop releases and writes. Preserve a backup. Inspect the failing SQL and actual catalog in a restored scratch DB. `migrate force N` changes metadata only. Use it solely after confirming every object and data invariant corresponds to clean N. For example, a refused 28 down with the entire receipt table intact and schema verified at 28 permits `migrate force 28` followed by `migrate version` and `migrate up`. Rehearse `migrate down` (one step) only on a verified compatible empty scratch copy. Never erase receipts or change ledger rows to get past a guard. Down 24 creates empty plaintext columns, down 23 discards protected phones, and reversing 27 cannot restore lost MFA secrets. Prefer forward repair. Escalate ambiguous state for recovery from a verified backup.

## 8. Historical local release evidence · 16 December 2026

**Local rehearsal before Railway sign-in. See the live results above for current status.** The starting branch was main at `24c926c` with 283 status entries, no remote and only 18 migration pairs tracked. The application snapshot on `codex/railway` includes all 28 pairs. Local captures, audit workspaces, raw data, local secrets and unrelated drafts were excluded. No remote was created. To reproduce that rehearsal set `RELEASE_REV=7497b155d803af07f88ac54b2f3553a4ce4ab35e` before section 1. The later documentation and test scripts do not enter the image. The cloud rows below describe that earlier rehearsal only.

The no-cache build used the clean archive of `9bbf1025a5ac0cea38d299b02af966f76da2a0fb`. The candidate changes only the Railway health timeout to 600 seconds. Its filtered context, Dockerfile and ignore file matched byte for byte. The candidate rebuild reused 21 build steps and produced identical eight root filesystem layer digests. The two build attestations differ. Local Linux arm64, Docker Engine 29.5.2, two GiB Colima VM. The [smoke script](../../scripts/railway-smoke.mjs) runs only against disposable Docker resources. HTTP tests manually carry cookies, so browser enforcement over Railway HTTPS remains open.

| Check | Command or request | Expected | Observed | Result |
|---|---|---|---|---|
| Railway account | `railway whoami`, `railway status`, `railway login` | Signed-in workspace and plan | Unauthorized. Browser callback timed out after 5 minutes | Blocked |
| Configuration | Validate railway.json with Ajv 8 draft 2020 against [live schema](https://railway.com/railway.schema.json) | Valid single-region settings | Valid, Singapore 1, no sleep, /readyz, pre-deploy up, drain 20 s | Pass locally |
| Source containment | Section 1 export and `python3 scripts/railway-layers.py checkin:clamd "$context"` | Zero excluded paths or local secret matches | 306 context files, 651 files across 8 layers. No matches. 397 files in reviewed source archive before Docker filtering | Pass |
| Build | `docker build --no-cache --progress plain -t checkin:clamd .` | CI frontend before Go, no maps | 87.14 s. Node 22, npm ci, Vite, initial 153,711 of 180,000 gzip bytes, no maps, Go 1.26.12 | Pass |
| Frontend suite | `cd web && npm test -- --maxWorkers=1` | All pass | 348 tests across 50 files, Node 26 host. jsdom logged unsupported scroll/navigation calls | Pass |
| Go with scratch PG | `./scripts/go.sh test ./... -timeout 15m -count=1` with TEST_DATABASE_URL, `./scripts/go.sh vet ./...` | Successful exit | Both exited 0 on PostgreSQL 16 | Pass |
| Runtime | `node scripts/railway-smoke.mjs checkin:clamd`, `cat /proc/1/comm`, `id -u` | Non-root API, writable temp, Bangkok zone, CA roots, arbitrary port | UID 65534, API PID 1. PORT=19437 reached through Docker IPv4 mapping. No static directory mounted | Pass |
| Release | `migrate up` twice, `migrate version` | Fresh to 28, second no-op | 28 dirty=false, zero descriptions rewritten on repeat, private Docker DSN without sslmode override | Pass |
| Race | Empty scratch only, `migrate down` five times, insert synthetic phone pair and run two simultaneous `migrate up` | Both exit cleanly, protected phones only | Both exited 0. Hashes and ciphertext populated, plaintext columns absent, version 28 clean | Pass |
| Liveness / readiness | `GET /healthz`, `GET /readyz` | 200, status ok and database ok | Both matched | Pass |
| SPA | `GET /`, `GET /courses`, `GET /assets/index-CpWBer-o.js` | Identical index, no-cache root, immutable JS | 200 and headers matched. CSP and HSTS emitted | Pass |
| Routing | `GET /api/v1/unknown`, `GET /assets/missing.js` | Problem JSON and missing asset | 404 problem+json and 404 | Pass |
| Bootstrap | `seed -generate-password`, `POST /api/v1/auth/login`, `GET /api/v1/courses` | Only admin, forced change | One user, no demo courses, Secure HttpOnly __Host-sid, restricted 403 | Pass |
| CSRF and logout | `POST /api/v1/auth/password/change` without / with token, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me` | 403, 204, site and cookie clearing, 401 | Matched, new password works after restore | Pass |
| Proxy | `POST /api/v1/student/login`, query `host(ip)` in student_login_attempts | Trust only configured X-Real-IP | Synthetic IP recorded, malformed header and untrusted proxy tests passed | Pass locally |
| QR | `POST /api/v1/sessions/1/open`, jsQR decode, twice `POST /api/v1/checkin/{token}`, restart via `POST /api/v1/sessions/1/qr/restart` | Test origin, one award, old token expires | HTTPS class.example.org, 201 then 200 already, 1 ledger entry worth 10, stale 410 | Pass locally |
| AV | `checkin-scan /tmp/fixture`, `POST /api/v1/media`, GET returned URL and `/media/{id}` | Clean 0/201, EICAR 1/422 | ClamAV 1.4.7 DB 28210. Clean PNG and JPEG round-tripped. EICAR produced virus-specific 422. PNG with trailing EICAR also rejected. Two clean rows only | Pass |
| Scanner failure | Move daily.cvd, then substitute corrupt file inside disposable app. Repost clean PNG after each | 503 and no storage | Both blocked. Media count unchanged | Pass |
| Recovery | `pg_dump -U postgres -Fc scratch`, `pg_restore -U postgres -d restored --exit-on-error`, same-key replacement | Equal restored data and valid credentials | Digests matched for ledger, students, users, media, schema. Version clean and student login verified | Pass |
| Shutdown / SSE | `GET /api/v1/sessions/1/stream`, `docker stop -t 20`, reconnect with Last-Event-ID | Drain then resync | Exit 0, event then EOF, resync, previous staff session valid | Pass |
| Logging | `docker logs` for both app containers | Parseable JSON, no fixture secrets | Parsed API lines and shutdown, no matches for tested credentials, token, student code or phone. Release utilities use text logs | Pass locally |
| Cloud | Sections 2–6 on actual project | Two services, one app replica, private PG ≥16, correct plan, snapshots, deploy gate, domain, authentication, edge headers, per-IP throttling, logs, SSE, media, same-key redeploy | No access, no project or production secrets provisioned | Pending |
| Rollback | Section 7 against retained prior image | Previous healthy release with compatible DB | No prior Railway deployment. Scratch down/up and logical restore are separate checks | Pending |
| Phone | Section 6 checklist | Human confirms projected QR and exactly one award over real edge | No live class or human confirmation | Pending |

The layer check matches path patterns, private key markers and known local secret values of at least eight bytes. It cannot classify arbitrary personal data in source text. The source contains test fixtures and development seed examples. No actual lake, SQL backup, temporary credential file, .env, captures or host log was supplied to Docker. The application emits both media URL forms. The session flag comes from non-dev mode, independent of TRUST_PROXY. The API now uses Railway's documented X-Real-IP instead of trusting arbitrary forwarding chains. Outside dev the seed checks the admin password variable, skips the teacher branch and prints generated credentials to stderr.

### Resource measurements and ceilings

Docker image inspect reported 145,917,312 bytes on this engine. The single-shot scans on the initial memory-pressured VM took 317.9 s on Alpine and 202.1 s on Debian. The initial API trial returned 503 on a clean file under the 30-second deadline. Those runtimes were rejected. The resident daemon in the final image reached readiness in 53.28 and 56.99 s on two fresh starts, including container launch and port forwarding. Restored starts took 32.02 and 49.78 s. Idle app readings ranged from 950 MiB to 1.003 GiB. Clean PNG upload took 2.09–3.57 s. PostgreSQL 16.16 reported 100 connections, 34–63 MiB idle, and about 10.7 MB in the synthetic database. These are local observations, not production capacity tests.

Using [published container rates](https://docs.railway.com/pricing/plans), an illustrative monthly average of 1.1 GB RAM across both services, 0.05 vCPU, 1 GB billed volume and 1 GB egress costs about $12.20 before extra backup usage, taxes and the plan minimum. CPU, egress and volume here are assumptions. At these rates a 0.5 GB Free or 1 GB Trial ceiling is inadequate for reliable scanner and login headroom. Verify current limits and billing before provisioning. Actual spend, backup eligibility and storage allocation remain unknown.
