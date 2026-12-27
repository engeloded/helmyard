import { describe, expect, it } from 'vitest'
import { matching } from '@/components/chat/chatCommands'

const names = (all: string[], name: string) => matching(all.map((n) => ({ name: n })), name).map((c) => c.name)

describe('the commands for what is written', () => {
  it('begin with the one that is named, then those that start so', () => {
    expect(names(['/pre-review', '/review-pr', '/review', '$review'], '/review')).toEqual(['/review', '/review-pr', '/pre-review'])
    expect(names(['/zeta', '/alpha'], '/')).toEqual(['/zeta', '/alpha'])
  })
})
