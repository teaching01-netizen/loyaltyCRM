// One registry. A typo in an inline key array is a cache miss that looks like a
// slow endpoint, and nobody finds it.
export const qk = {
  me: () => ['me'] as const,
  courses: (q: string) => ['courses', { q }] as const,
  course: (id: number) => ['course', id] as const,
  room: (id: number) => ['room', id] as const,
  absences: (id: number) => ['absences', id] as const,
  ledger: (studentId: string, month: string) => ['ledger', studentId, month] as const,
  students: (q: string) => ['students', { q }] as const,
  rewards: (q: string) => ['rewards', { q }] as const,
  redemptions: (status: string, q: string) => ['redemptions', { status, q }] as const,
  checkin: (token: string) => ['checkin', token] as const,
  studentHome: (generation: number = studentSessionGeneration()) => ['student', generation, 'home'] as const,
  studentCatalogue: (base: string, generation: number = studentSessionGeneration()) => ['student', generation, base, 'catalogue'] as const,
  studentBag: (base: string, generation: number = studentSessionGeneration()) => ['student', generation, base, 'bag'] as const,
  studentCourse: (id: number, generation: number = studentSessionGeneration()) => ['student', generation, 'course', id] as const,
  studentDevices: (generation: number = studentSessionGeneration()) => ['student', generation, 'devices'] as const,
  audit: (filters: Record<string, string>) => ['audit', filters] as const,
  auditActions: () => ['audit', 'actions'] as const,
  // Prefix keys for invalidateQueries: the bare prefix matches every
  // parameterised key under it (['courses'] invalidates ['courses', {q}]).
  coursesPrefix: () => ['courses'] as const,
  studentsPrefix: () => ['students'] as const,
  campaignsPrefix: () => ['campaigns'] as const,
  rewardsPrefix: () => ['rewards'] as const,
  redemptionsPrefix: () => ['redemptions'] as const,
  ledgerPrefix: (studentId: string) => ['ledger', studentId] as const,
  roles: () => ['roles'] as const,
  mySessions: () => ['account', 'sessions'] as const,
  campaigns: (kind: string) => ['campaigns', { kind }] as const,
  teachers: () => ['teachers'] as const,
  courseCampaigns: (id: number) => ['course-campaigns', id] as const,
  enrolled: (courseId: number) => ['enrolled', courseId] as const,
  staff: () => ['staff'] as const,
  movement: (filters: Record<string, string>) => ['movement', filters] as const,
  balances: (q: string) => ['balances', { q }] as const,
  presets: () => ['presets'] as const,
  migrationJobs: () => ['migration', 'jobs'] as const,
  migrationSync: (jobId: number | null) => ['migration', 'sync', jobId] as const,
}

// --- Signed-in student session generation ---------------------------------
// Every signed-in student query/prefetch key carries the generation of the
// login that minted it. Logout, a new login, and a 401 expiry all advance
// the generation and purge the previous generation's queries from the
// (singleton, production) QueryClient, so student B can never read student
// A's cached identity/bag/history/course/balance within staleTime -- and a
// late response or mutation callback captured under the old generation is
// recognisable as stale (its keys/context gen no longer match).
let studentGeneration = 0
export type StudentTransitionReason = 'begin' | 'end' | 'expire'
const generationListeners = new Set<(reason: StudentTransitionReason) => void>()

export const studentSessionGeneration = (): number => studentGeneration

export function onStudentGenerationChange(
  listener: (reason: StudentTransitionReason) => void,
): () => void {
  generationListeners.add(listener)
  return () => { generationListeners.delete(listener) }
}

export type StudentCacheClient = {
  cancelQueries: (filters?: { queryKey?: readonly unknown[] }) => Promise<unknown>
  removeQueries: (filters?: { queryKey?: readonly unknown[] }) => void
}

// When each student read *began*, keyed by query key. A response that lands
// last may still be the oldest read (its server snapshot predates a fresher
// read or a confirmed mutation), so balance freshness pairs a value with
// the begunAt of the fetch that produced it, not merely dataUpdatedAt.
export const studentFetchBeganAt = new Map<string, number>()
export function noteStudentFetchBegan(queryKey: readonly unknown[]): number {
  const at = Date.now()
  studentFetchBeganAt.set(JSON.stringify(queryKey), at)
  return at
}
export function beganAtFor(queryKey: readonly unknown[]): number {
  return studentFetchBeganAt.get(JSON.stringify(queryKey)) ?? 0
}

// Fetch-start sequence numbers give reads a total order without depending
// on millisecond clocks (two reads begun in the same ms still order).
// The sequence of the fetch that produced a cached payload is recorded
// against the payload object itself, so it survives out-of-order landings
// and in-flight refetches that have not landed yet.
let fetchSeqCounter = 0
const fetchSeqByKey = new Map<string, number>()
const landedSeqByData = new WeakMap<object, number>()
export const studentFetchSeq = (): number => fetchSeqCounter
export function fetchSeqFor(queryKey: readonly unknown[]): number {
  return fetchSeqByKey.get(JSON.stringify(queryKey)) ?? 0
}
export function landedFetchSeq(data: unknown): number {
  if (!data || typeof data !== 'object') return 0
  return landedSeqByData.get(data as object) ?? 0
}
export async function trackedStudentFetch<T>(
  queryKey: readonly unknown[],
  fn: () => Promise<T>,
): Promise<T> {
  const seq = ++fetchSeqCounter
  fetchSeqByKey.set(JSON.stringify(queryKey), seq)
  noteStudentFetchBegan(queryKey)
  const data = await fn()
  if (data && typeof data === 'object') landedSeqByData.set(data as object, seq)
  return data
}

// Advance to a new generation: cancel + remove every signed-in student
// query of the previous generation, then notify mounted providers so they
// re-key and reset gen-tagged local state. Returns the new generation.
export function transitionStudentSession(
  client?: StudentCacheClient,
  reason: StudentTransitionReason = 'end',
): number {
  studentGeneration += 1
  if (client) {
    void client.cancelQueries({ queryKey: ['student'] })
    client.removeQueries({ queryKey: ['student'] })
  }
  for (const key of [...fetchSeqByKey.keys()]) {
    try {
      const parsed = JSON.parse(key) as unknown[]
      if (parsed[0] === 'student') fetchSeqByKey.delete(key)
    } catch { /* foreign key shape: leave it */ }
  }
  for (const key of [...studentFetchBeganAt.keys()]) {
    try {
      const parsed = JSON.parse(key) as unknown[]
      if (parsed[0] === 'student') studentFetchBeganAt.delete(key)
    } catch { /* foreign key shape: leave it */ }
  }
  for (const listener of [...generationListeners]) listener(reason)
  return studentGeneration
}

// A new login: advance the generation and tell mounted providers this is a
// fresh session (an instance that latched an expiry may fetch again).
export function beginStudentSession(client?: StudentCacheClient): number {
  return transitionStudentSession(client, 'begin')
}

// The one 401 expiry path: only the generation that produced the 401 may
// clear the session, and only once -- simultaneous 401s from Home/Bag/
// Rewards/course/writes race here with the same captured generation; the
// first advances it, the rest no-op.
export function expireStudentSession(client: StudentCacheClient, generationAtError: number): boolean {
  if (generationAtError !== studentGeneration) return false
  transitionStudentSession(client, 'expire')
  return true
}

export function isStudent401(error: unknown): boolean {
  return (
    typeof error === 'object' && error !== null &&
    'problem' in error &&
    (error as { problem?: { status?: unknown } }).problem?.status === 401
  )
}
