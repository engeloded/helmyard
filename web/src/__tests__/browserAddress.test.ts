import { describe, expect, it } from 'vitest'
import { navItems } from '@/lib/navigation'
import { enteredWebAddress } from '@/lib/workspace/browser'

describe('Browser addresses', () => {
  it.each([
    [' example.com/path?q=1#anchor ', 'https://example.com/path?q=1#anchor'],
    ['example.com:8080', 'https://example.com:8080/'],
    ['http://example.com', 'http://example.com/'],
    ['localhost:5173', 'http://localhost:5173/'],
    ['app.local', 'http://app.local/'],
    ['127.0.0.1:3000/path', 'http://127.0.0.1:3000/path'],
    ['192.168.10.5:3000', 'http://192.168.10.5:3000/'],
    ['[::1]:3000', 'http://[::1]:3000/'],
  ])('normalizes %s to %s', (input, url) => {
    expect(enteredWebAddress(input)?.href).toBe(url)
  })

  it.each(['', 'https://', 'https://user:pass@example.com', 'user@example.com', 'file:///etc/test', 'javascript:void(0)', 'some words'])('rejects %s', (input) => {
    expect(enteredWebAddress(input)).toBeNull()
  })
})

it('only offers Browser in the shared navigation when the viewer is available', () => {
  expect(navItems(null).map(({ label }) => label)).not.toContain('Browser')
  expect(navItems(null, true).map(({ label }) => label)).toContain('Browser')
})
