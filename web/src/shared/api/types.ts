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

export type CourseDetail = CourseRow & { sessions: Session[] }

export type CourseList = {
  courses: CourseRow[]
  total: number
  truncated: boolean
}

export type TeacherOption = {
  user_id: string
  full_name: string
}

export type CourseCampaignLinks = {
  attendance_campaign_id?: number
  enrollment_campaign_id?: number
}

export type QR = {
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
  balance: number
}



export type CheckInResult = {
  checked_in: boolean
  already: boolean
  student: { wcode: string; full_name: string }
  points: { awarded: number; balance: number; campaign_name: string } | null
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
  reward: { reward_id: number; name: string }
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



export type RedemptionsPage = { redemptions: Redemption[]; next_cursor: number | null }

// One row that did not move in a bulk action, with the sentence to show under it.
// The id is the row the action named: a redemption id, a student id, a wcode.
export type BulkFailure = { id: string; code: string; detail: string }

export type BulkOutcome = { delivered: string[]; failed: BulkFailure[] }


// --- Admin -----------------------------------------------------------------

export type CourseDraft = {
  name: string
  detail: string
  image_url: string
  teacher_id?: string | null
  cycle_start: string
  cycle_end: string
  is_active: boolean
  limit_participation_points?: number | null
  enrollment_campaign_id?: number | null
  attendance_campaign_id?: number | null
  class_count: number
}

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

export type RewardDraft = {
  name: string
  description: string
  image_url: string
  points: number
  starts_on: string
  ends_on: string
  is_active: boolean
  ordering: number
}

// --- Ledger ----------------------------------------------------------------

export type LedgerEntry = {
  entry_id: number
  at: string
  points: number
  origin: 'class' | 'campaign' | 'adjustment' | 'redemption'
  description: string
  campaign_name?: string
  course_name?: string
  reward_name?: string
  corrects_entry_id?: number
  actor_name?: string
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
  balance: number
  rewards: StudentReward[]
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
  reward: { reward_id: number; name: string }
  points: number
  status: 'awaiting' | 'delivered' | 'rejected' | 'cancelled'
  at: string
  reason?: string
}

// StudentSessionState is this student in the class the token points at. It is what
// a reload reads and what a duplicate scan answers with.
export type StudentSessionState = {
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
  student: StudentIdentity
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

export type StudentHome = { student: StudentIdentity; classes: StudentClass[] }
