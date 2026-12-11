import { describe, expect, it } from 'vitest'

import { csrfToken } from './client'

// The two doors use distinct double-submit cookies (staff `csrf`,
// student `student_csrf`) so neither flow can clobber the other's token
// in a shared browser. csrfToken must pick by path.
describe('csrfToken door selection', () => {
  it('reads the staff cookie for staff paths and the student cookie for student/check-in paths', () => {
    document.cookie = 'csrf=staff-token; path=/'
    document.cookie = 'student_csrf=student-token; path=/'
    expect(csrfToken('/migration/sync')).toBe('staff-token')
    expect(csrfToken('/courses')).toBe('staff-token')
    expect(csrfToken('/student/redeem')).toBe('student-token')
    expect(csrfToken('/checkin/abc/scan')).toBe('student-token')
    expect(csrfToken()).toBe('staff-token')
  })
})