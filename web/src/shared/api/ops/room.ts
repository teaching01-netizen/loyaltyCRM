import { api, del, post, put } from '../client'
import type { AbsenceReport, Room } from '../types'

// Room operations: the class screen's reads and actions — open/close, the
// QR cycle, awards, manual check-in and undo, and absence notes. The live
// stream stays transport (EventSource) in the room module itself.

export function getRoom(sessionId: number) {
  return api<Room>(`/sessions/${sessionId}`)
}

export function closeRoom(sessionId: number) {
  return post(`/sessions/${sessionId}/close`)
}

export function openRoom(sessionId: number) {
  return post<Room>(`/sessions/${sessionId}/open`)
}

export function rotateRoomQR(sessionId: number, expiry?: string) {
  return api(`/sessions/${sessionId}/qr/rotate`, {
    method: 'POST',
    headers: expiry ? { 'X-Rotation-Expiry': expiry } : {},
  })
}

// Restart is not rotate: once the cycle is finished the server refuses
// rotate (409 QR_CYCLE_EXHAUSTED) and only restart resets the counter.
export function restartRoomQR(sessionId: number) {
  return post(`/sessions/${sessionId}/qr/restart`)
}

export function awardRoomPoints(sessionId: number, studentId: string, points: number, operationId: string) {
  return post(`/sessions/${sessionId}/awards`, { student_id: studentId, points, operation_id: operationId })
}

export function manualRoomCheckIn(sessionId: number, studentId: string, note: string) {
  return post(`/sessions/${sessionId}/checkins/manual`, { student_id: studentId, note })
}

export function removeRoomCheckIn(sessionId: number, studentId: string) {
  return del(`/sessions/${sessionId}/checkins/${studentId}`)
}

export function getAbsences(sessionId: number) {
  return api<AbsenceReport>(`/sessions/${sessionId}/absences`)
}

export function saveAbsenceNote(sessionId: number, studentId: string, note: string) {
  return put(`/sessions/${sessionId}/absences/${studentId}`, { note })
}