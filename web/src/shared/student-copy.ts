import { ProblemError } from './api/client'

// The student surface writes one language, Thai, and owns its own copy. The
// server's stable code is what the page branches on; the sentence is ours.
export function problemInThai(error: unknown, fallback: string): string {
  if (!(error instanceof ProblemError)) {
    return fallback
  }

  switch (error.problem.code) {
    case 'QR_EXPIRED':
      return 'โค้ดหมดอายุแล้ว ขอโค้ดใหม่จากครู'
    case 'QR_CYCLE_EXHAUSTED':
      return 'โค้ดชุดนี้จบแล้ว ขอโค้ดใหม่จากครู'
    case 'SESSION_CLOSED':
      return 'คลาสนี้ปิดแล้ว'
    case 'NOT_ENROLLED':
      return 'คุณไม่ได้ลงทะเบียนในคลาสนี้'
    case 'STUDENT_TERMINATED':
      return 'บัญชีของคุณปิดอยู่ สอบถามที่ออฟฟิศ'
    case 'ACCOUNT_EXPIRED':
      return 'บัญชีนักเรียนหมดอายุ สอบถามที่ออฟฟิศ'
    case 'ALREADY_CHECKED_IN':
      return 'คุณเช็คอินคลาสนี้แล้ว'
    case 'INSUFFICIENT_POINTS':
      return 'คะแนนไม่พอสำหรับรางวัลนี้'
    case 'UNAUTHENTICATED':
      return 'เซสชันหมดอายุ ใส่เลขนักเรียนอีกครั้ง'
    case 'VALIDATION':
      return 'ข้อมูลไม่ถูกต้อง ลองอีกครั้ง'
    default:
      return fallback
  }
}
