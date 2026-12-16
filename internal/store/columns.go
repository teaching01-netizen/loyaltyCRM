package store

// Shared column lists. These queries all scan into the same row shapes
// (scanStudent and friends), so each list lives once: adding a column to a
// scanned row means editing the const and the scanner, in one place each,
// instead of hunting every copy of the list.
const studentColumns = `s.id, s.wcode, s.first_name_en, s.last_name_en,
coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
coalesce(s.phone_hash, ''), coalesce(s.parent_phone_hash, ''), coalesce(s.phone_enc, ''), coalesce(s.parent_phone_enc, ''),
coalesce(s.avatar_url, ''), s.is_active, s.expires_at`

const courseColumns = `c.id, c.name, coalesce(c.detail, ''), coalesce(c.image_url, ''),
c.teacher_id, coalesce(u.full_name, ''),
c.starts_on::timestamptz, c.ends_on::timestamptz,
c.is_active, c.limit_participation_points,
(select count(*) from enrollments e where e.course_id = c.id)::int`

const campaignColumns = `id, coalesce(code, ''), name, kind, points, limit_per_student, is_active`

const redemptionColumns = `rd.id, rd.student_id, s.wcode, s.full_name,
rd.reward_id, rw.name, rd.points, rd.status, coalesce(rd.reason, ''),
rd.created_at, rd.resolved_at, coalesce(u.full_name, ''), coalesce(rw.image_url, '')`

const userColumns = `
	u.id, u.email, u.full_name, u.password_hash, u.is_active, u.must_change_password,
	r.id, r.name, r.permissions`
