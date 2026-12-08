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
  studentRewards: (token: string) => ['checkin', token, 'rewards'] as const,
  studentMe: (token: string, month: string) => ['checkin', token, 'me', month] as const,
  studentSession: (token: string) => ['checkin', token, 'session'] as const,
  studentHome: () => ['student', 'home'] as const,
  audit: (filters: Record<string, string>) => ['audit', filters] as const,
  roles: () => ['roles'] as const,
  mySessions: () => ['account', 'sessions'] as const,
  campaigns: (kind: string) => ['campaigns', { kind }] as const,
  enrolled: (courseId: number) => ['enrolled', courseId] as const,
  staff: () => ['staff'] as const,
}
