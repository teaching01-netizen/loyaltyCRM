import { describe, expect, it } from 'vitest'
import { tokenFromQrText } from './qr-token'

describe('tokenFromQrText', () => {
  it('takes the raw token the teacher QR carries', () => {
    expect(tokenFromQrText('Ab3dEf9hIjKlMnOpQrStUv')).toBe('Ab3dEf9hIjKlMnOpQrStUv')
  })

  it('takes the token out of a full check-in URL', () => {
    expect(tokenFromQrText('https://app.example/checkin/Ab3dEf9')).toBe('Ab3dEf9')
    expect(tokenFromQrText('http://localhost:5173/checkin/Ab3dEf9?x=1#top')).toBe('Ab3dEf9')
  })

  it('trims surrounding whitespace', () => {
    expect(tokenFromQrText('  Ab3dEf9 \n')).toBe('Ab3dEf9')
  })

  it('refuses junk that is not a code', () => {
    expect(tokenFromQrText('')).toBeNull()
    expect(tokenFromQrText('   ')).toBeNull()
    expect(tokenFromQrText('not a token')).toBeNull()
    expect(tokenFromQrText('not-warwick')).toBeNull()
    expect(tokenFromQrText('0123456789012')).toBeNull()
    expect(tokenFromQrText('WIFI:T:WPA;S:school;;')).toBeNull()
    expect(tokenFromQrText('https://example.com/checkin/../admin')).toBeNull()
    expect(tokenFromQrText('some/other/path')).toBeNull()
    expect(tokenFromQrText('https://app.example/checkin/')).toBeNull()
  })
})
