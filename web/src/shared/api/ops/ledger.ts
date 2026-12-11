import { api } from '../client'
import type { Ledger } from '../types'

// The per-student ledger read (staff student page).

export function getStudentLedger(studentId: string, month?: string) {
  return api<Ledger>(`/students/${studentId}/ledger${month ? `?month=${month}` : ''}`)
}