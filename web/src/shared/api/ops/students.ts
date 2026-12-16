import { api, post, put } from '../client'
import type { Student } from '../types'

// Student operations for staff surfaces: search (shared by enrolment and
// campaign award pickers), create/edit, terminate/reactivate.

export function searchStudents(query: string, limit?: number, page?: number) {
  return api<{ students: Student[]; total?: number }>(
    `/students?q=${encodeURIComponent(query)}${limit ? `&limit=${limit}` : ''}${page ? `&page=${page}` : ''}`,
  )
}

export function createStudent(body: Record<string, unknown>) {
  return post('/students', body)
}

export function updateStudent(studentId: string, body: Record<string, unknown>) {
  return put(`/students/${studentId}`, body)
}

export function terminateStudent(studentId: string) {
  return post(`/students/${studentId}/terminate`)
}

export function reactivateStudent(studentId: string) {
  return post(`/students/${studentId}/reactivate`)
}