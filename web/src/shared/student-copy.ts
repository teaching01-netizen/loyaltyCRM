import { formatPoints, plural } from './format'
import type { StudentProfile } from './api/types'
import { ProblemError } from './api/client'

// The student surface writes one language, English, and owns its own copy.
// The server's stable code is what the page branches on; the sentence is ours.
export function studentProblemCopy(error: unknown, fallback: string): string {
  if (!(error instanceof ProblemError)) {
    return fallback
  }

  switch (error.problem.code) {
    case 'INVALID_TOKEN':
      return 'Scan the current Warwick QR code on your teacher’s screen.'
    case 'RATE_LIMITED':
      return 'Wait a moment before trying again.'
    case 'QR_EXPIRED':
      return 'This code expired. Scan the latest QR on your teacher’s screen.'
    case 'QR_CYCLE_EXHAUSTED':
      return 'This code set is finished. Ask your teacher for a new one'
    case 'SESSION_CLOSED':
      return 'Check-in has ended. Please contact your teacher.'
    case 'NOT_ENROLLED':
      return "We couldn’t match your details to this class. Check your number or ask your teacher."
    case 'STUDENT_TERMINATED':
      return 'Your account is closed. Ask at the office'
    case 'ACCOUNT_EXPIRED':
      return 'This student account has expired. Ask at the office'
    case 'ALREADY_CHECKED_IN':
      return "You're already checked in to this class"
    case 'LIMIT_REACHED':
      return 'Class points limit reached. Ask your teacher to check your attendance.'
    case 'ALREADY_AWARDED':
      return 'Class points already awarded. Ask your teacher to check your attendance.'
    case 'FORBIDDEN':
      return 'We couldn’t verify this session. Check who is signed in before continuing.'
    case 'INSUFFICIENT_POINTS':
      return 'Not enough points for this reward'
    case 'UNAUTHENTICATED':
      return 'Session ended. Enter your student number again.'
    case 'VALIDATION':
      if (error.fields.expected_points) return 'The cost changed. Check the new cost before redeeming. No points spent.'
      return 'Invalid details. Try again'
    default:
      return fallback
  }
}

export function rewardDistance(remaining: number, perClass: number) {
  const classes = Math.ceil(remaining / perClass)
  return perClass > 0 && classes <= 5
    ? classes + ' more ' + plural(classes, 'class', 'classes')
    : formatPoints(remaining) + ' more ' + plural(remaining, 'point')
}

export function pickupInstructions(profile?: StudentProfile) {
  const place = profile?.collection_place?.trim()
  const hours = profile?.collection_hours?.trim()
  if (!place && !hours) return 'Ask at the office where and when to pick up your reward.'
  return [place ? 'Pick up at ' + place : 'Ask at the office where to collect.',
    hours || 'Ask at the office for pickup hours.'].join(' · ')
}
