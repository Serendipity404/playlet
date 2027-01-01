import { describe, expect, it } from 'vitest'
import { obscuresVisual } from '../src/services/visualPrivacy'
import type { Source } from '../src/services/media'

const sources: Source[] = [
  { id: 'regular', name: '普通', available: true, search: true },
  { id: 'restricted', name: '限制级', available: true, search: true, adult: true },
]

describe('visual privacy', () => {
  it('uses the source of each item in a mixed shelf', () => {
    expect(obscuresVisual(true, 'regular', sources)).toBe(false)
    expect(obscuresVisual(true, 'restricted', sources)).toBe(true)
    expect(obscuresVisual(true, 'playlet', [])).toBe(false)
  })

  it('covers items while source metadata is loading, and respects the explicit off state', () => {
    expect(obscuresVisual(true, 'unknown', [])).toBe(true)
    expect(obscuresVisual(false, 'unknown', [])).toBe(false)
    expect(obscuresVisual(false, 'restricted', sources)).toBe(false)
  })
})
