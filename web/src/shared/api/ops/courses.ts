import { api, del, patch, post, put } from '../client'
import type {
  CourseCampaignLinks,
  CourseDetail,
  CourseList,
  EnrollResult,
  Student,
  TeacherOption,
} from '../types'

// Course operations: paths, verbs and payload shapes for the staff course
// surfaces. Query keys and invalidation stay with the screens (qk registry);
// these functions own only the wire conversation.

export function listCourses(params?: {
  page?: number
  limit?: number
  live?: boolean
  q?: string
  includeArchived?: boolean
  status?: 'active' | 'inactive'
  from?: string
  to?: string
}) {
  const qs = new URLSearchParams()
  if (params?.q) qs.set('q', params.q)
  if (params?.page) qs.set('page', String(params.page))
  if (params?.limit) qs.set('limit', String(params.limit))
  if (params?.live) qs.set('live', 'true')
  if (params?.includeArchived) qs.set('include_archived', 'true')
  if (params?.status) qs.set('status', params.status)
  if (params?.from) qs.set('from', params.from)
  if (params?.to) qs.set('to', params.to)
  const suffix = qs.toString() ? `?${qs}` : ''
  return api<CourseList>(`/courses${suffix}`)
}

// getCourse loads one course with its class list (every attendance
// session, in seq order) for the staff course page.
export function getCourse(courseId: number) {
  return api<CourseDetail>(`/courses/${courseId}`)
}

export function createCourse(body: Record<string, unknown>) {
  return post<{ course_id: number }>('/courses', body)
}

export function updateCourse(courseId: number, body: Record<string, unknown>) {
  return put<void>(`/courses/${courseId}`, body)
}

export function setCourseActive(courseId: number, active: boolean) {
  return patch(`/courses/${courseId}`, { is_active: active })
}

export function getCourseCampaigns(courseId: number) {
  return api<CourseCampaignLinks>(`/courses/${courseId}/campaigns`)
}

export function listTeachers() {
  return api<{ teachers: TeacherOption[] }>('/teachers')
}

export function listEnrollments(courseId: number) {
  return api<{ students: Student[] }>(`/courses/${courseId}/enrollments`)
}

export function enrollStudents(courseId: number, studentIds: string[]) {
  return post<EnrollResult>(`/courses/${courseId}/enrollments`, { student_ids: studentIds })
}

export function removeEnrollment(courseId: number, studentId: string) {
  return del(`/courses/${courseId}/enrollments/${studentId}`)
}