import { ProblemError } from './api/client'

// The student surface writes one language, English, and owns its own copy.
// The server's stable code is what the page branches on; the sentence is ours.
export function studentProblemCopy(error: unknown, fallback: string): string {
  if (!(error instanceof ProblemError)) {
    return fallback
  }

  switch (error.problem.code) {
    case 'QR_EXPIRED':
      return 'This code has expired. Ask your teacher for a new one'
    case 'QR_CYCLE_EXHAUSTED':
      return 'This code set is finished. Ask your teacher for a new one'
    case 'SESSION_CLOSED':
      return 'This class is closed'
    case 'NOT_ENROLLED':
      return "You're not enrolled in this class"
    case 'STUDENT_TERMINATED':
      return 'Your account is closed. Ask at the office'
    case 'ACCOUNT_EXPIRED':
      return 'This student account has expired. Ask at the office'
    case 'ALREADY_CHECKED_IN':
      return "You're already checked in to this class"
    case 'INSUFFICIENT_POINTS':
      return 'Not enough points for this reward'
    case 'UNAUTHENTICATED':
      return 'Session expired. Enter your student number again'
    case 'VALIDATION':
      return 'Invalid details. Try again'
    default:
      return fallback
  }
}
