// The wire types. Each one mirrors docs/architecture/04-api.md, which mirrors
// what the Go handlers encode. snake_case on both sides of the wire.

export type CycleState = 'in_cycle' | 'upcoming' | 'ended'
export type SessionStatus = 'scheduled' | 'live' | 'closed' | 'cancelled'
export type CampaignKind = 'attendance' | 'enrollment' | 'normal' | 'specify_course'
export type RewardState = 'live' | 'upcoming' | 'ended' | 'inactive'
export type RedemptionStatus = 'awaiting' | 'delivered' | 'rejected' | 'cancelled'
export type Permission =
  | 'home'
  | 'class_attendance'
  | 'course'
  | 'campaign'
  | 'student'
  | 'reward'
  | 'redemption'
  | 'point'
  | 'role_permission'
  | 'administrator'

export type Me = {
  user_id: string
  email: string
  full_name: string
  role: string
  csrf_token: string
  permissions: Permission[]
  // Present (true) only while an initial password is still in place; the
  // shell routes such a session to the password change and nothing else.
  must_change_password?: boolean
  // SEC-012: present while this session still owes the second factor,
  // and once a factor is enrolled.
}

export type Campaign = {
  campaign_id: number
  code?: string
  name: string
  kind: CampaignKind
  points: number
  limit_per_student?: number
  is_active: boolean
}

export type Session = {
  session_id: number
  course_id: number
  seq: number
  name: string
  status: SessionStatus
  starts_at?: string
  ends_at?: string
  enrolled: number
  checked_in: number
  campaign: Campaign
  limit_participation_points?: number
}

export type CourseRow = {
  course_id: number
  name: string
  detail?: string
  image_url?: string
  cycle_start: string
  cycle_end: string
  cycle_state: CycleState
  enrolled: number
  is_active: boolean
  teacher?: string
  teacher_id?: string
  live_session_id?: number
  next_session_id?: number
  limit_participation_points?: number
}

export type CourseList = {
  courses: CourseRow[]
  total: number
  truncated: boolean
}

// One course with its full class list (GET /courses/{id}): the page a
// course row opens, so a teacher sees every Class Attendance session
// before choosing the room.
export type CourseDetail = {
  course_id: number
  name: string
  detail: string
  image_url: string
  cycle_start: string
  cycle_end: string
  cycle_state: CycleState
  teacher: string
  teacher_id?: string
  enrolled: number
  limit_participation_points?: number
  sessions: Session[]
}

export type TeacherOption = {
  user_id: string
  full_name: string
}

export type CourseCampaignLinks = {
  attendance_campaign_id?: number
  enrollment_campaign_id?: number
  other_campaign_ids: number[]
  link_revision?: string
}

export type QR = {
  paused?: boolean
  rotation: number
  svg: string
  token: string
  issued_at: string
  expires_at: string
  rotations_remaining: number
  cycle_exhausted: boolean
}

export type RosterEntry = {
  student_id: string
  wcode: string
  full_name: string
  nickname?: string
  school?: string
  avatar_url?: string
  checked_in: boolean
  checked_in_at?: string
  checkin_source?: string
  added_by?: string
  correctable_awards?: { entry_id: number; points: number; created_at: string }[]
  points_awarded: number
  can_award: boolean
}

export type Room = { session: Session; qr: QR; roster: RosterEntry[] }

export type Student = {
  student_id: string
  wcode: string
  full_name: string
  first_name_en?: string
  last_name_en?: string
  nickname?: string
  school?: string
  avatar_url?: string
  phone?: string
  parent_phone?: string
  is_active: boolean
  expires_at?: string
  balance: number
}



export type Reward = {
  reward_id: number
  name: string
  description?: string
  points: number
  image_url?: string
  starts_on: string
  ends_on: string
  is_active: boolean
  ordering: number
  redeemed: number
  state: RewardState
}

export type Redemption = {
  redemption_id: number
  at: string
  student: { student_id: string; wcode: string; full_name: string }
  reward: { reward_id: number; name: string; image_url?: string }
  points: number
  status: RedemptionStatus
  age_hours: number
  reason?: string
}

// Problem is RFC 9457 plus the stable code the client branches on. `detail` is
// the sentence the UI shows inline, written by the backend for a person.
export type Problem = {
  type: string
  title: string
  status: number
  code: string
  detail: string
  instance?: string
  fields?: Record<string, string>
}



export type RedemptionsPage = { total?: number; redemptions: Redemption[]; next_cursor: number | null }

// One row that did not move in a bulk action, with the sentence to show under it.
// The id is the row the action named: a redemption id, a student id, a wcode.
export type BulkFailure = { id: string; code: string; detail: string }

export type BulkOutcome = { delivered: string[]; failed: BulkFailure[] }


// --- Admin -----------------------------------------------------------------

export type CampaignDraft = {
  code: string
  name: string
  kind: CampaignKind
  points: number
  limit_per_student?: number | null
  is_active: boolean
}

export type StudentDraft = {
  wcode: string
  first_name_en: string
  last_name_en: string
  nickname: string
  school: string
  phone: string
  parent_phone: string
  avatar_url: string
}

// --- Staff ------------------------------------------------------------------

export type StaffRow = {
  user_id: string
  email: string
  full_name: string
  role_id: number
  role: string
  permissions: Permission[]
  is_active: boolean
  created_at: string
}

// --- Ledger ----------------------------------------------------------------

export type LedgerEntry = {
  balance_after?: number
  entry_id: number
  student_id: string
  points: number
  origin: 'class' | 'campaign' | 'adjustment' | 'redemption'
  campaign_id?: number
  campaign_name?: string
  course_id?: number
  course_name?: string
  session_id?: number
  reward_id?: number
  redemption_id?: number
  reward_name?: string
  description: string
  corrects_entry_id?: number
  corrects_month?: string
  actor_id?: string
  actor_name?: string
  at: string
}

export type Ledger = {
  student_id: string
  wcode: string
  full_name: string
  balance: number
  month: string
  months: string[]
  entries: LedgerEntry[]
  total: number
}

// --- Absences --------------------------------------------------------------

export type Absence = {
  student_id: string
  wcode: string
  full_name: string
  school?: string
  note?: string
  note_by?: string
  noted_at?: string
}

export type AbsenceReport = {
  session_id: number
  enrolled: number
  checked_in: number
  attendance_rate: number
  absent: Absence[]
}

// --- Public check-in -------------------------------------------------------

export type CheckInInfo = {
  valid: boolean
  course_name: string
  session_name: string
  expires_at: string
  student: { wcode: string; full_name: string } | null
}

export type PublicCheckIn = {
  checked_in: boolean
  already: boolean
  student: { wcode: string; full_name: string }
  points: { awarded: number; balance: number; campaign_name: string } | null
}




// The student surface. A student proves a number once, then browses and spends.
export type StudentIdentity = {
  student_id: string
  wcode: string
  full_name: string
  nickname?: string
  school?: string
  balance: number
}

export type StudentReward = {
  reward_id: number
  name: string
  description?: string
  image_url?: string
  points: number
  ends_on: string
  redeemed: boolean
  insufficient_point: boolean
}

export type StudentCatalogue = {
  student_id?: string
  balance: number
  rewards: StudentReward[]
  // What one more attended class earns this student (0/absent when unknown
  // or their courses disagree), so distance can read in classes.
  per_class_points?: number
}

// One enrolled course as the signed-in student sees it on the course page:
// every session (past and future, closed and cancelled included) and
// progress counted by the server. The page renders; it never recounts.
export type StudentCourseSession = {
  session_id: number
  seq: number
  session_name: string
  status: 'scheduled' | 'live' | 'closed' | 'cancelled'
  starts_at?: string
  ends_at?: string
  points: number
  checked_in: boolean
  points_earned: number
}

export type StudentCourseDetail = {
  course: {
    course_id: number
    course_name: string
    teacher_name: string
    starts_on: string
    ends_on: string
    detail: string
    image_url: string
  }
  progress: { attended: number; held: number; points_earned: number; upcoming: number }
  sessions: StudentCourseSession[]
}

export type StudentBagRow = {
  redemption_id: number
  reward: { reward_id: number; name: string; image_url?: string }
  points: number
  status: 'awaiting' | 'delivered' | 'rejected' | 'cancelled'
  at: string
  reason?: string
}

// StudentSessionState is this student in the class the token points at. It is what
// a reload reads and what a duplicate scan answers with.
export type StudentSessionState = {
  scan_points?: number
  scan_reason?: string
  session_id: number
  session_name: string
  course_id: number
  course_name: string
  checked_in: boolean
  checked_in_at?: string
  source?: string
  points_earned: number
}

export type StudentProfile = {
  signed_in?: boolean
  student: StudentIdentity
  // The school's pickup words from operator config. Absent until the
  // school confirms them; the bag then asks instead of inventing hours.
  collection_place?: string
  collection_hours?: string
  you?: StudentSessionState
  months: string[]
  month: string
  entries: {
    entry_id: number
    points: number
    origin: string
    description: string
    at: string
    corrects_entry_id?: number
  }[]
  bag: StudentBagRow[]
}

export type AuditEntry = {
  wcode?: string
  entry_id: number
  actor_id?: string
  actor_name?: string
  action: string
  entity: string
  entity_id: string
  before?: unknown
  after?: unknown
  at: string
}

export type RoleRow = { role_id: number; name: string; permissions: Permission[] }
export type RoleList = { roles: RoleRow[]; all_permissions: string[] }
export type MySession = {
  session_id: string
  ip: string
  user_agent: string
  created_at: string
  last_seen_at: string
  expires_at: string
  this_session: boolean
}


// The signed-in student's own page: their classes, live first.
export type StudentClass = {
  session_id: number
  session_name: string
  course_id: number
  course_name: string
  status: 'scheduled' | 'live' | 'closed' | 'cancelled'
  starts_at?: string
  points: number
  checked_in: boolean
  points_earned: number
}

export type StudentHomeAttendanceState = 'attended' | 'missed' | 'upcoming' | 'live'

export type StudentHomeCourse = {
  course_id: number
  course_name: string
  teacher_name: string
  starts_on: string
  ends_on: string
  attended: number
  held: number
  upcoming: number
  points_earned: number
  attendance: { seq: number; state: StudentHomeAttendanceState }[]
  next: {
    session_id: number
    seq?: number
    session_name: string
    starts_at?: string
    points: number
    status: StudentClass['status']
    checked_in: boolean
  } | null
}

export type StudentHome = { student: StudentIdentity; classes: StudentClass[]; courses?: StudentHomeCourse[] }

export type StudentDevice = {
  session_id: string
  ip: string
  user_agent: string
  created_at: string
  last_seen_at: string
  expires_at: string
  this_session: boolean
}


// --- Parity surfaces: movement, balances, presets, imports, media ----------


export type EnrollResult = {
  added: number
  awarded: number
  award_failures: BulkFailure[]
}

export type MovementEntry = {
  entry_id: number
  student_id: string
  wcode: string
  full_name: string
  points: number
  origin: string
  campaign_id?: number
  campaign_name: string
  course_id?: number
  course_name: string
  description: string
  adjusted: boolean
  actor_name: string
  created_at: string
}

export type MovementList = { total?: number; entries: MovementEntry[]; next_cursor?: number }

export type AdjustmentPreset = {
  preset_id: number
  reason: string
  points: number
  is_active: boolean
  created_at: string
}

export type ImportFailure = { row: number; message: string }

export type ImportResult = {
  batch_id: number
  kind: string
  total: number
  succeeded: number
  failures: ImportFailure[]
  enrolled?: number
  awarded?: number
  award_refused?: number
  already_paid?: number
  already_enrolled?: number
  no_campaign?: number
}

export type MediaUpload = { id: string; url: string; content_type: string; byte_size: number }

export type MigrationEntityCount = {
  entity: string
  total: number
  new_count: number
  changed_count: number
  conflict_count: number
  quarantined_count: number
}

export type MigrationQuarantine = {
  entity: string
  key: string
  reason: string
}

export type HarvestStats = {
  requests: number
  retries: number
  cache_hits: number
  details_fetched: number
  media_fetched: number
  media_cache_hits: number
  deleted_keys: number
  elapsed_seconds: number
}

export type MigrationReport = {
  balance_differences?: { student: string; legacy: number; rebuilt: number }[]
  entities: MigrationEntityCount[]
  quarantine: MigrationQuarantine[]
  summary?: string
  harvest?: HarvestStats
}

export type MigrationUpload = {
  upload_id: string
  entities: MigrationEntityCount[]
  quarantine: MigrationQuarantine[]
}

export type MigrationApplyEntity = {
  entity: string
  applied: number
  failed: boolean
}

export type MigrationApply = {
  batch_id: number
  entities: MigrationApplyEntity[]
  failures: string[]
}

export type SyncJob = {
  applied_at?: string
  apply_ready?: boolean
  job_id: number
  kind: string
  status: string
  stage: string
  started_at: string
  finished_at?: string
  error: string
  report?: MigrationReport
}

export type MigrationJob = {
  kind: string
  id: number
  status: string
  actor_name: string
  at: string
  summary: string
}

export type MigrationJobs = {
  total?: number
  jobs: MigrationJob[]
  sync_configured: boolean
  rebuild_configured: boolean
}

