import { afterEach, describe, expect, it } from 'vitest'
import { lostIn, setEdits, withinOf } from '@/lib/workspace/edits'
import type { Workspace } from '@/lib/workspace/state'

const at = (href: string) => ({ panes: { 2: { href } } }) as unknown as Workspace

describe('changes of a page that is told apart by parameters', () => {
  afterEach(() => setEdits(2, null))

  it('are lost with another ticket or board, and not with another view of the same one', () => {
    setEdits(2, withinOf('/tasks?board=owner%2Frepo&ticket=%2212%22&view=tree#x', ['board', 'ticket']))
    expect(lostIn(at('/tasks?ticket=%2212%22&board=owner%2Frepo&q=new'))).toEqual([])
    for (const href of ['/tasks', '/tasks?board=owner%2Frepo', '/tasks?board=other&ticket=%2212%22', '/tasks?board=owner%2Frepo&ticket=%2213%22', '/tasks/settings?board=owner%2Frepo', '/history']) expect(lostIn(at(href)), href).toEqual([2])
    expect(lostIn({ panes: {} } as unknown as Workspace)).toEqual([2])
  })

  it('are of the first board while the address names none', () => {
    setEdits(2, withinOf('/tasks?ticket=A-1', ['board', 'ticket']))
    expect(lostIn(at('/tasks?ticket=A-1'))).toEqual([])
    expect(lostIn(at('/tasks?ticket=A-1&board=b'))).toEqual([2])
  })

  it('of the settings are kept in all sections', () => {
    setEdits(2, '/settings')
    expect(lostIn(at('/settings/file?x=1'))).toEqual([])
    expect(lostIn(at('/setup'))).toEqual([2])
  })
})
