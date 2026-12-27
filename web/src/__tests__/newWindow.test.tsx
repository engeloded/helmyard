import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { NewWindowButton } from '@/components/NewWindowButton'
import { SessionMenu } from '@/components/SessionActions'
import { ShellContext, type ShellState } from '@/routes/shellContext'
import { editorPagePath } from '@/lib/editor'
import { pwaManifest } from '@/pwa/pwaConfig'
import type { Session } from '@/api/types'

const session = { id: 'ab 1', state: 'running', cwd: '/srv/my app', tmux_session: 't', resumable: false } as Session
const handlers = { onResume: vi.fn(), onAttach: vi.fn(), onKill: vi.fn(), onDelete: vi.fn() }

/** Answers the media queries named as true. */
const media = (...on: string[]) =>
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: on.some((q) => query.includes(q)), media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() }))

const menu = (installed: boolean) => {
  render(
    <ShellContext.Provider value={{ healthz: { editor: { installed } } } as ShellState}>
      <SessionMenu session={session} name="one" {...handlers} />
    </ShellContext.Provider>,
  )
  fireEvent.keyDown(screen.getByRole('button', { name: 'Actions for one' }), { key: 'Enter' })
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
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
    expect(open).toHaveBeenLastCalledWith('/editor?folder=%2Fsrv%2Fmy+app', '_blank', 'noopener')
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

  it('opens the page in view', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    window.history.pushState({}, '', '/history?q=x')
    render(<NewWindowButton label="Open in new window" />)
    fireEvent.click(screen.getByRole('button', { name: 'Open in new window' }))
    expect(open).toHaveBeenCalledWith('/history?q=x', '_blank', 'noopener')
    window.history.pushState({}, '', '/')
  })

  it('shows the button of the header in the installed app only: a tab has the browser for it', () => {
    render(<NewWindowButton label="Open in new window" installedOnly />)
    expect(screen.queryByRole('button')).toBeNull()
    cleanup()
    media('display-mode: standalone')
    render(<NewWindowButton label="Open in new window" installedOnly />)
    expect(screen.getByRole('button', { name: 'Open in new window' })).toBeTruthy()
  })

  // Any mode but the browser's own would send a launch into a window that is open.
  it('leaves launch_handler to the browser', () => {
    expect(pwaManifest).not.toHaveProperty('launch_handler')
  })
})
