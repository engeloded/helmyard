import { describe, expect, it } from 'vitest'
import { folderOf, isPage, sessionHref, sessionOf } from '@/lib/workspace/address'
import { openPage, paneShowing, sideWithRoom } from '@/lib/workspace/open'
import { addPane, focusedPane, focusPane, startWith, type Workspace } from '@/lib/workspace/state'
import { leavesOf } from '@/lib/workspace/tree'

const ROOM = { beside: true, below: true }
const shape = (ws: Workspace) => ws.tabs.map((tab) => leavesOf(tab.tree))
/** Pane 2 has the terminal of a, pane 3 the Chat of b. */
const base = () => addPane(startWith('/sessions/a?view=terminal'), '/sessions/b?view=chat', 'right', 2)

describe('the address of a pane', () => {
  it('names a session and its view', () => {
    expect(sessionOf('/sessions/box~a%201?view=chat')).toEqual({ ref: 'box~a 1', view: 'chat' })
    expect(sessionOf('/sessions/a')).toEqual({ ref: 'a' })
    expect(sessionOf('/sessions/a/?view=other#x')).toEqual({ ref: 'a' })
    expect(sessionOf('/sessions/%E0%A4%A')).toBeNull()
    expect(sessionOf('/history')).toBeNull()
    expect(sessionOf(sessionHref('box~a 1', 'terminal'))).toEqual({ ref: 'box~a 1', view: 'terminal' })
    expect(folderOf('/editor?folder=%2Fsrv%2Fapp')).toBe('/srv/app')
    expect(folderOf('/history')).toBeUndefined()
  })

  it('is a page of this app, and not the login', () => {
    for (const good of ['/', '/sessions/a?view=chat', '/settings/general#x', '/editor?folder=/x']) expect(isPage(good)).toBe(true)
    for (const bad of ['//evil.example', '/\\evil.example', 'https://evil.example/', 'javascript:alert(1)', '', '/login', '/api/x', '/vscode/', 3, null]) expect(isPage(bad)).toBe(false)
  })
})

describe('opening a page', () => {
  it('takes the place of the page in the pane', () => {
    const { ws, pane, told } = openPage(base(), '/history', 'here', 3, ROOM)
    expect([ws.panes[3].href, pane, told]).toEqual(['/history', 3, undefined])
  })

  it('goes to a session that is open already, and says so', () => {
    const { ws, pane, told } = openPage(base(), '/sessions/a', 'here', 3, ROOM)
    expect([focusedPane(ws), pane, told, shape(ws)]).toEqual([2, 2, 'already open', [[2, 3]]])
    // In the pane that has the focus there is nothing to say.
    expect(openPage(base(), '/sessions/b', 'here', 3, ROOM).told).toBeUndefined()
  })

  it('changes to Chat for a question there', () => {
    expect(openPage(base(), '/sessions/a?view=chat', 'here', 3, ROOM).ws.panes[2].href).toBe('/sessions/a?view=chat')
  })

  it('brings a session that is open for any other choice', () => {
    const tabbed = openPage(base(), '/sessions/a', 'tab', 3, ROOM)
    expect([shape(tabbed.ws), tabbed.told]).toEqual([[[3], [2]], 'moved'])
    const back = openPage(tabbed.ws, '/sessions/a', 'down', 3, ROOM)
    expect(shape(back.ws)).toEqual([[3, 2]])
    expect(openPage(tabbed.ws, '/sessions/a', 'tab', 2, ROOM).told).toBe('already open')
  })

  it('has Chat and the terminal of one session side by side, once each', () => {
    const both = openPage(base(), '/sessions/a?view=chat', 'right', 2, ROOM, true)
    expect(both.told).toBeUndefined()
    expect(shape(both.ws)).toEqual([[2, 4, 3]])
    const again = openPage(focusPane(both.ws, 2), '/sessions/a?view=chat', 'down', 2, ROOM, true)
    expect(Object.keys(again.ws.panes)).toHaveLength(3)
    expect(again.told).toBe('moved')
    expect(paneShowing(both.ws, '/sessions/a')).toBe(2)
    expect(paneShowing(both.ws, '/sessions/a?view=chat')).toBe(4)
    expect(paneShowing(base(), '/sessions/a?view=chat', true)).toBeUndefined()
  })

  it('brings a session into the pane that asks what goes there', () => {
    const asking = addPane(base(), '', 'down', 3)
    const { ws, told } = openPage(asking, '/sessions/a', 'here', 4, ROOM)
    expect([shape(ws), told]).toEqual([[[3, 2]], 'moved'])
  })

  it('goes below where there is no room beside, and the other way round', () => {
    expect(sideWithRoom('right', { beside: false, below: true })).toBe('down')
    expect(sideWithRoom('left', { beside: false, below: true })).toBe('down')
    expect(sideWithRoom('down', { beside: true, below: false })).toBe('right')
    expect(sideWithRoom('up', ROOM)).toBe('up')
    expect(sideWithRoom('tab', { beside: false, below: false })).toBe('tab')
    const full = base()
    expect(openPage(full, '/history', 'right', 3, { beside: false, below: false })).toEqual({ ws: full, told: 'no room' })
  })
})
