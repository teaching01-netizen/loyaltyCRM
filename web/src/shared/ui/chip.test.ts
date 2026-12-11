import { describe, expect, it } from 'vitest'
import { chipClass } from './chip'

describe('chipClass', () => {
  it('shares the button focus ring and press scale in both states', () => {
    for (const cls of [chipClass(true), chipClass(false)]) {
      expect(cls).toContain('focus-visible:outline-2')
      expect(cls).toContain('focus-visible:outline-offset-2')
      expect(cls).toContain('focus-visible:outline-tealdeep')
      expect(cls).toContain('active:scale-[0.98]')
    }
  })

  it('selected keeps fill, border and weight together', () => {
    expect(chipClass(true)).toContain('bg-tealsoft')
    expect(chipClass(true)).toContain('font-semibold')
    expect(chipClass(false)).toContain('border-line')
  })
})