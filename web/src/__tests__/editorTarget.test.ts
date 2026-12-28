import { describe, expect, it } from 'vitest'
import { editorElsewhere, editorPagePath, editorTarget, parseEditorSearch } from '../lib/editor'

describe('what the editor opens', () => {
  const session = { id: 's1', cwd: '/w/app' }

  it('keeps the session, so that the folder is looked up again on a click', () => {
    expect(editorTarget(session)).toEqual({ folder: '/w/app', session: 's1' })
    expect(editorTarget(session, '/w/tree')).toEqual({ folder: '/w/tree', session: 's1' })
    expect(editorPagePath('/w/app', 's1')).toBe('/editor?folder=%2Fw%2Fapp&session=s1')
  })

  it.each([
    [undefined, undefined],
    ['/w/app', undefined],
    ['/w/feat-x', 'feat-x'],
    ['/w/app/.claude/worktrees/app', 'worktrees/app'],
  ])('names %s as %s', (found, name) => {
    expect(editorElsewhere('/w/app', found)).toBe(name)
  })

  it('takes only a session id from the address', () => {
    expect(parseEditorSearch({ session: 'a-1_b' }).session).toBe('a-1_b')
    expect(parseEditorSearch({ session: '../x' }).session).toBeUndefined()
  })
})
