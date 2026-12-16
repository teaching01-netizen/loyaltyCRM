import { describe, expect, it } from 'vitest'

import { safeNextPath } from './login'

// SEC-008: only verified same-origin paths may be followed after sign-in.
// Backslash variants matter because WHATWG URL parsing treats a backslash
// as a path separator for special schemes, so a string-prefix check passes
// cross-origin URLs that the browser then resolves off-site.
const BS = String.fromCharCode(92) // backslash
const ORIGIN = 'https://checkin.test'

describe('safeNextPath', () => {
  it('keeps same-origin paths with query and hash', () => {
    expect(safeNextPath('/courses', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/rooms/3', ORIGIN)).toBe('/rooms/3')
    expect(safeNextPath('/rooms/3?tab=roster#top', ORIGIN)).toBe('/rooms/3?tab=roster#top')
    expect(safeNextPath('/', ORIGIN)).toBe('/')
  })

  it('falls back for missing or absolute off-origin values', () => {
    expect(safeNextPath(null, ORIGIN)).toBe('/courses')
    expect(safeNextPath('', ORIGIN)).toBe('/courses')
    expect(safeNextPath('https://evil.example/phish', ORIGIN)).toBe('/courses')
    expect(safeNextPath('http://evil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath('//evil.example/phish', ORIGIN)).toBe('/courses')
    expect(safeNextPath('///evil.example/phish', ORIGIN)).toBe('/courses')
    expect(safeNextPath('javascript:alert(1)', ORIGIN)).toBe('/courses')
  })

  it('rejects backslash and encoded-backslash bypasses', () => {
    expect(safeNextPath('/' + BS + 'evil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/%5cevil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/%5Cevil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath(BS + BS + 'evil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/rooms' + BS + 'evil.example', ORIGIN)).toBe('/courses')
  })

  it('rejects whitespace and control-character smuggling', () => {
    expect(safeNextPath(' /courses', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/courses ', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/' + String.fromCharCode(9) + 'evil.example', ORIGIN)).toBe('/courses')
    expect(safeNextPath('/courses' + String.fromCharCode(10), ORIGIN)).toBe('/courses')
  })
})

import { staffDestination } from './login'
it('retains next through the forced password change',()=>{
 const target='/rooms/8?tab=all&filter=a%20b#name'
 const next=(path:string)=>new URL(path,ORIGIN).searchParams.get('next')
 const password=staffDestination({must_change_password:true},target)
 expect(password).toContain('/account/password?')
 expect(staffDestination({},next(password))).toBe(target)
})
