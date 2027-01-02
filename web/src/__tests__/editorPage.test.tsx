import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { ThemeProvider, useTheme } from '@/components/ui/theme-provider'
import { getEditorFolder, setEditorTheme } from '../api/client'
import type { Healthz } from '../api/types'
import { parseEditorSearch } from '../lib/editor'
import { PALETTES, setPalette } from '../lib/palette'
import { seasonPalette } from '../lib/seasons'
import { EditorPage } from '../routes/pages/EditorPage'

const shell = { healthz: null as Healthz | null, toast: vi.fn() }

vi.mock('../api/client', () => ({ setEditorTheme: vi.fn(() => Promise.resolve()), getEditorFolder: vi.fn() }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const editor = (running: boolean): Healthz => ({ status: 'ok', editor: { installed: true, running } })

function Toggle() {
  const { setTheme } = useTheme()
  return ['light', 'system'].map((theme) => <button key={theme} onClick={() => setTheme(theme as 'light')}>{theme}</button>)
}

function renderAt(entry: string) {
  const root = createRootRoute({ component: () => <><Toggle /><Outlet /></> })
  const page = createRoute({ getParentRoute: () => root, path: '/editor', validateSearch: parseEditorSearch, component: EditorPage })
  const home = createRoute({ getParentRoute: () => root, path: '/', component: () => <p>home</p> })
  const router = createRouter({ routeTree: root.addChildren([page, home]), history: createMemoryHistory({ initialEntries: [entry] }) })
  render(<ThemeProvider><RouterProvider router={router} /></ThemeProvider>)
}

describe('the editor page', () => {
  beforeEach(() => {
    localStorage.clear()
    shell.healthz = editor(true)
  })
  afterEach(() => {
    act(() => setPalette('bay'))
    delete document.documentElement.dataset.palette
    vi.clearAllMocks()
  })

  it('gives the editor the palette that the page shows, also a new one and that of the season', async () => {
    renderAt('/editor')
    await screen.findByTitle('VS Code')
    act(() => setPalette('lagoon'))
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('dark', 'lagoon'))
    fireEvent.click(screen.getByRole('button', { name: 'light' }))
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('light', 'lagoon'))
    act(() => setPalette('seasons'))
    expect(document.documentElement.dataset.palette).toBe(seasonPalette())
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('light', seasonPalette()))
  })

  it.each(Object.keys(PALETTES))('shows the bay while it does not run, in %s only if that has a scene', async (palette) => {
    act(() => setPalette(palette))
    shell.healthz = editor(false)
    renderAt('/editor')
    await screen.findByText('sessionbay editor status')
    expect(!!document.querySelector('[data-bay]')).toBe(palette !== 'paper' && palette !== 'graphite')
  })

  it('opens on the home folder, or on the folder in the address', async () => {
    renderAt('/editor')
    expect(await screen.findByTitle('VS Code')).toHaveAttribute('src', '/vscode/')
  })

  it.each([
    ['/editor?folder=/home/u/wt', '/vscode/?folder=%2Fhome%2Fu%2Fwt'],
    ['/editor?folder=https://evil.example', '/vscode/'],
  ])('%s opens %s', async (entry, src) => {
    renderAt(entry)
    expect(await screen.findByTitle('VS Code')).toHaveAttribute('src', src)
  })

  it.each([
    ['the folder that the session works in', () => Promise.resolve({ folder: '/w/tree', chosen: false, worktrees: [] }), '%2Fw%2Ftree'],
    ['the folder in the address when that cannot be asked', () => Promise.reject(new Error('gone')), '%2Fw%2Fapp'],
  ])('opens on %s', async (_, answer, folder) => {
    vi.mocked(getEditorFolder).mockImplementationOnce(answer)
    renderAt('/editor?folder=/w/app&session=s1')
    expect(await screen.findByTitle('VS Code')).toHaveAttribute('src', `/vscode/?folder=${folder}`)
    expect(getEditorFolder).toHaveBeenCalledExactlyOnceWith('s1')
  })

  it('shows no editor while the folder is looked for, and does not wait for ever', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(getEditorFolder).mockReturnValueOnce(new Promise(() => {}))
    renderAt('/editor?folder=/w/app&session=s1')
    await waitFor(() => expect(getEditorFolder).toHaveBeenCalled())
    expect(screen.queryByTitle('VS Code')).toBeNull()
    await act(() => vi.advanceTimersByTimeAsync(5_000))
    expect(await screen.findByTitle('VS Code')).toHaveAttribute('src', '/vscode/?folder=%2Fw%2Fapp')
    vi.useRealTimers()
  })

  it("follows the app's day and night mode while it stays open", async () => {
    renderAt('/editor')
    const frame = await screen.findByTitle('VS Code')
    expect(vi.mocked(setEditorTheme).mock.calls).toEqual([['dark', 'bay']])
    fireEvent.click(screen.getByRole('button', { name: 'light' }))
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('light', 'bay'))
    expect(screen.getByTitle('VS Code')).toBe(frame)
  })

  it("follows the system's mode where the app does, also when that changes", async () => {
    let isDark = false
    const listeners = new Set<() => void>()
    vi.stubGlobal('matchMedia', () => ({ get matches() { return isDark }, addEventListener: (_: string, f: () => void) => listeners.add(f), removeEventListener: (_: string, f: () => void) => listeners.delete(f) }))
    renderAt('/editor')
    await screen.findByTitle('VS Code')
    fireEvent.click(screen.getByRole('button', { name: 'system' }))
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('light', 'bay'))
    expect(document.documentElement).toHaveClass('light')
    isDark = true
    act(() => listeners.forEach((changed) => changed()))
    await waitFor(() => expect(setEditorTheme).toHaveBeenLastCalledWith('dark', 'bay'))
    expect(document.documentElement).toHaveClass('dark')
    expect(document.documentElement).not.toHaveClass('light')
    vi.unstubAllGlobals()
  })

  it('opens with its old theme when the new one cannot be set', async () => {
    vi.mocked(setEditorTheme).mockRejectedValueOnce(new Error('has comments'))
    renderAt('/editor')
    expect(await screen.findByTitle('VS Code')).toBeInTheDocument()
    expect(shell.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'The editor keeps its old theme', description: 'has comments' }))
  })

  it('says how to check an editor that does not run', async () => {
    shell.healthz = editor(false)
    renderAt('/editor')
    expect(await screen.findByText('sessionbay editor status')).toBeInTheDocument()
    expect(screen.queryByTitle('VS Code')).not.toBeInTheDocument()
    expect(setEditorTheme).not.toHaveBeenCalled()
  })

  it('does not exist where VS Code is not installed', async () => {
    shell.healthz = { status: 'ok', editor: { installed: false, running: false } }
    renderAt('/editor')
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
    await act(async () => {})
    expect(setEditorTheme).not.toHaveBeenCalled()
  })
})
