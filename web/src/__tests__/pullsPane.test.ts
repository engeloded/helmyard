import { describe, expect, it } from 'vitest'
import { pageOf } from '@/lib/workspace/names'

describe('a tab on the pull requests', () => {
  it('is called by its page', () => {
    expect(pageOf('/pulls').name).toBe('Pull requests')
    expect(pageOf('/pulls?pr=PR_abc').name).toBe('Pull requests')
  })
})
