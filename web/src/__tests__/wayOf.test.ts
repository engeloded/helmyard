import { describe, expect, it } from 'vitest'
import { wayOf } from '../lib/remote'

describe('the way that an address names', () => {
  it('is one of the three, and nothing else', () => {
    for (const way of ['tailscale', 'cloudflare', 'other']) expect(wayOf({ way })).toBe(way)
    for (const way of ['', 'Tailscale', 'ssh', 1, ['other'], undefined]) expect(wayOf({ way })).toBeUndefined()
    expect(wayOf({})).toBeUndefined()
  })
})
