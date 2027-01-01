import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { make, resetWorld, world } from '../homeWorld'
import { stubScreen } from '../screen'

vi.mock('@/routes/shellContext', async () => {
  const { world } = await import('../homeWorld')
  return { useShell: () => ({ healthz: world.healthz }) }
})

import { SplitMenu } from '@/components/workspace/SplitMenu'
import { takeDesk } from '@/lib/workspace/ask'

const desk = { open: vi.fn(), command: vi.fn(), action: vi.fn(), ended: vi.fn(), isIdle: vi.fn() }
let leave = () => {}

const items = () => screen.getAllByRole('menuitem').map((item) => item.textContent)
const openMenu = () => fireEvent.pointerDown(screen.getByRole('button', { name: 'Split' }), { button: 0 })
const choose = (name: string) => fireEvent.click(screen.getByRole('menuitem', { name }))

beforeEach(() => {
  resetWorld()
  stubScreen(1440)
  Object.values(desk).forEach((call) => call.mockReset())
  leave = takeDesk(desk)
  world.healthz = { ...world.healthz!, editor: { installed: true, running: true } }
})
afterEach(() => {
  leave()
  vi.unstubAllGlobals()
})

describe('the Split menu', () => {
  it('puts the editor, the other view or something else on the side that is chosen', () => {
    render(<SplitMenu session={make({ id: 'a', cwd: '/home/u/w' })} view="terminal" />)
    openMenu()
    // One page alone has no tab to leave.
    expect(items()).toEqual(['Editor in this folder', 'Chat of this session', 'Something else…', 'To a new window'])
    choose('Editor in this folder')
    expect(desk.open).toHaveBeenCalledWith({ href: `/editor?folder=${encodeURIComponent('/home/u/w')}&session=a`, place: 'right' })
    openMenu()
    fireEvent.click(screen.getByRole('menuitemradio', { name: /Below/ }))
    choose('Chat of this session')
    expect(desk.open).toHaveBeenLastCalledWith({ href: '/sessions/a?view=chat', place: 'down', alongside: true })
    openMenu()
    choose('Something else…')
    expect(desk.command).toHaveBeenCalledWith('split down')
    openMenu()
    choose('To a new window')
    expect(desk.command).toHaveBeenLastCalledWith('to a new window')
  })

  it('names the worktree that the session works in, and opens it', () => {
    render(<SplitMenu session={make({ id: 'a', cwd: '/home/u/app' })} editorFolder="/home/u/app-fix" view="chat" />)
    openMenu()
    choose('Editor in app-fix')
    expect(desk.open).toHaveBeenCalledWith({ href: `/editor?folder=${encodeURIComponent('/home/u/app-fix')}&session=a`, place: 'right' })
  })

  it('has no editor without VS Code, nor for a session on another machine', () => {
    const { rerender } = render(<SplitMenu session={make({ id: 'boxone~a' })} view={null} />)
    openMenu()
    expect(items()).toEqual(['Something else…', 'To a new window'])
    world.healthz = { ...world.healthz!, editor: undefined }
    rerender(<SplitMenu session={make({ id: 'a' })} view={null} />)
    expect(items()).toEqual(['Something else…', 'To a new window'])
  })

  it('is not there in a narrow window', () => {
    stubScreen(600)
    render(<SplitMenu session={make({ id: 'a' })} view="chat" />)
    expect(screen.queryByRole('button', { name: 'Split' })).toBeNull()
  })
})
