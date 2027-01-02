import { describe, expect, it } from 'vitest'
import { withPage } from '@/lib/workspace/desk'
import { pageOf } from '@/lib/workspace/names'
import { focusedPane, startWith } from '@/lib/workspace/state'

describe('a tab on the pull requests', () => {
  it('is called by its page', () => {
    expect(pageOf('/pulls').name).toBe('Pull requests')
    expect(pageOf('/pulls?pr=PR_abc').name).toBe('Pull requests')
  })

  it('lets the bare list address replace a saved selection', () => {
    const ws = startWith('/pulls?pr=PR_abc')
    const list = withPage(ws, '/pulls')
    expect(list.panes[focusedPane(list)].href).toBe('/pulls')
  })
})
