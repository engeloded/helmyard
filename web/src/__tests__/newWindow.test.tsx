import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { NewWindowButton } from '@/components/NewWindowButton'
import { NewWindowMenu } from '@/components/NewWindowMenu'
import { SessionMenu } from '@/components/SessionActions'
import { ShellContext, type ShellState } from '@/routes/shellContext'
import { editorPagePath } from '@/lib/editor'
import { pwaManifest } from '@/pwa/pwaConfig'
import type { Session } from '@/api/types'

const session = { id: 'ab 1', state: 'running', cwd: '/srv/my app', tmux_session: 't', resumable: false } as Session
const handlers = { onResume: vi.fn(), onAttach: vi.fn(), onEnd: vi.fn(), onDelete: vi.fn(), onRename: vi.fn(), onRestart: vi.fn() }

/** Answers the media queries named as true. */
const media = (...on: string[]) =>
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: on.some((q) => query.includes(q)), media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }))

const menu = (installed: boolean, row = session) => {
  render(
    <ShellContext.Provider value={{ healthz: { editor: { installed } } } as ShellState}>
      <SessionMenu session={row} name="one" {...handlers} />
    </ShellContext.Provider>,
  )
  fireEvent.keyDown(screen.getByRole('button', { name: 'Actions for one' }), { key: 'Enter' })
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('offers Rename and End session, with Restart only when the server offers it', () => {
  menu(false, { ...session, restart_run_id: 'run' })
  expect(screen.getByRole('menuitem', { name: 'Rename' })).toBeInTheDocument()
  expect(screen.getByRole('menuitem', { name: 'Restart' })).toBeInTheDocument()
  expect(screen.getByRole('menuitem', { name: 'End session' })).toBeInTheDocument()
  cleanup()
  menu(false, { ...session, state: 'dead' })
  expect(screen.getByRole('menuitem', { name: 'Rename' })).toBeInTheDocument()
  expect(screen.getByRole('menuitem', { name: 'Delete' })).toBeInTheDocument()
  expect(screen.queryByRole('menuitem', { name: 'Restart' })).toBeNull()
  expect(screen.queryByRole('menuitem', { name: 'End session' })).toBeNull()
})

describe('open in a new window', () => {
  it('opens a session and its editor from the menu of its row, inside the scope of the app', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    menu(true)
    fireEvent.click(screen.getByRole('menuitem', { name: 'Open in new window' }))
    expect(open).toHaveBeenLastCalledWith('/sessions/ab%201', '_blank', 'noopener')
    cleanup()
    menu(true)
    fireEvent.click(screen.getByRole('menuitem', { name: 'Open editor in new window' }))
    // The app's editor page, which logs in as every page does: not /vscode/ itself.
    expect(open).toHaveBeenLastCalledWith('/editor?folder=%2Fsrv%2Fmy+app&session=ab+1', '_blank', 'noopener')
    expect(editorPagePath()).toBe('/editor')
  })

  it('offers no editor where none is installed, and nothing on a phone', () => {
    menu(false)
    expect(screen.queryByRole('menuitem', { name: 'Open editor in new window' })).toBeNull()
    cleanup()
    media('max-width')
    menu(true)
    expect(screen.queryByRole('menuitem', { name: /new window/ })).toBeNull()
    render(<NewWindowButton label="Open in new window" />)
    expect(screen.queryByRole('button', { name: 'Open in new window' })).toBeNull()
  })

  it('has no button of its own where the page has a Split menu', () => {
    render(<NewWindowButton unlessSplit label="Open in new window" />)
    expect(screen.queryByRole('button', { name: 'Open in new window' })).toBeNull()
  })

  it('opens the page in view', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    window.history.pushState({}, '', '/history?q=x')
    render(<NewWindowButton label="Open in new window" />)
    fireEvent.click(screen.getByRole('button', { name: 'Open in new window' }))
    expect(open).toHaveBeenCalledWith('/history?q=x', '_blank', 'noopener')
    window.history.pushState({}, '', '/')
  })

  const header = (installed: boolean) => {
    render(
      <ShellContext.Provider value={{ healthz: { editor: { installed }, default_cwd: '/home/me' } } as ShellState}>
        <NewWindowMenu />
      </ShellContext.Provider>,
    )
  }
  const pick = (name: string) => {
    fireEvent.keyDown(screen.getByRole('button', { name: 'New window' }), { key: 'Enter' })
    fireEvent.click(screen.getByRole('menuitem', { name }))
  }

  it('opens the app or the editor from the header, with no session to pick', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    media('display-mode: standalone')
    header(true)
    // The icon alone.
    expect(screen.getByRole('button', { name: 'New window' }).textContent).toBe('')
    pick('Helmyard')
    expect(open).toHaveBeenLastCalledWith('/', '_blank', 'noopener')
    pick('Editor')
    expect(open).toHaveBeenLastCalledWith('/editor?folder=%2Fhome%2Fme', '_blank', 'noopener')
  })

  it('offers no editor in the header where none is installed', () => {
    media('display-mode: standalone')
    header(false)
    fireEvent.keyDown(screen.getByRole('button', { name: 'New window' }), { key: 'Enter' })
    expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['Helmyard'])
  })

  it.each(['browser', 'standalone', 'fullscreen'])('has the control in the header of a window whose display mode is %s', (mode) => {
    media(`display-mode: ${mode}`)
    header(true)
    expect(screen.getByRole('button', { name: 'New window' })).toBeTruthy()
  })

  it('has no control in the header on a phone', () => {
    media('display-mode: standalone', 'max-width')
    header(true)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('offers both on the icon of the installed app', () => {
    expect(pwaManifest.shortcuts?.map(({ name, url }) => [name, url])).toEqual([
      ['New window', '/'],
      ['Editor', '/editor'],
    ])
  })

  // Any mode but the browser's own would send a launch into a window that is open.
  it('leaves launch_handler to the browser', () => {
    expect(pwaManifest).not.toHaveProperty('launch_handler')
  })
})
