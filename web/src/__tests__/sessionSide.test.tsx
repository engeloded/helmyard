import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { APIError, type About, type FolderChanges, type Repository } from '../api/types'
import { renderInRouter } from './renderInRouter'
import { make } from './sessionFixture'

const mocks = vi.hoisted(() => ({ about: vi.fn(), repository: vi.fn(), diff: vi.fn(), pull: vi.fn() }))
vi.mock('../api/client', () => ({ getAbout: mocks.about, getFolderChanges: mocks.repository, getFileDiff: mocks.diff }))
vi.mock('../api/sessionPull', () => ({ getSessionPull: mocks.pull }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: vi.fn(), healthz: { editor: { installed: true } } }) }))

import { SessionSide } from '../components/session/SessionSide'

const at = '2026-06-27T12:00:00Z'
const repository: Repository = {
  root: '/w/app', branch: 'fix-it', commit: 'abcdef0123', upstream: 'origin/fix-it', ahead: 2, behind: 0, added: 3, removed: 1,
  files: [
    { path: 'src/deep/one.ts', change: 'modified', added: 3, removed: 1 },
    { path: 'photo.png', change: 'untracked' },
  ],
  commits: [{ id: 'abcdef0123', subject: 'Begin', at }],
}
const changes: FolderChanges = { repository, folder: '/w/app', folders: ['/w/app'] }
const about: About = {
  timeline: [{ at, what: 'started', name: 's' }],
  helpers: [{ id: 'h', name: 'a helper', agent: 'codex', harness: 'codex', state: 'dead', agent_exited: false, created_at: at, end: { outcome: 'crashed', at } }],
  same_work: [{ id: 'w', name: 'its sibling', agent: 'claude', harness: 'claude', state: 'running', agent_exited: false, created_at: at }],
  nearby: [],
  ticket: { key: 'PROJ-1', title: 'Mend it', url: 'https://x.example/PROJ-1' },
}
const onCount = vi.fn()
const show = (unfolds = false) => renderInRouter(() => <SessionSide session={make({ id: 's', cwd: '/w/app' })} stamp="1" onCount={onCount} unfolds={unfolds} />)

beforeEach(() => {
  mocks.about.mockReset().mockResolvedValue(about)
  mocks.pull.mockReset().mockResolvedValue({})
  mocks.repository.mockReset().mockResolvedValue(changes)
  mocks.diff.mockReset()
  onCount.mockReset()
})

describe('SessionSide', () => {
  it('keeps one PR read while activity updates the open Git panel', async () => {
    const session = make({ id: 's', cwd: '/w/app' })
    function Panel() {
      const [activity, setActivity] = useState(0)
      return <>
        <button onClick={() => setActivity((n) => n + 1)}>Stream update</button>
        <SessionSide session={session} stamp={String(activity)} />
      </>
    }
    renderInRouter(Panel)
    await screen.findByRole('button', { name: 'Attach PR' })
    await waitFor(() => expect(mocks.about).toHaveBeenCalledTimes(1))
    fireEvent.click(screen.getByRole('button', { name: 'Stream update' }))
    await waitFor(() => expect(mocks.about).toHaveBeenCalledTimes(2))
    expect(mocks.pull).toHaveBeenCalledTimes(1)
  })

  it('says which folder the editor opens where that is another one', async () => {
    renderInRouter(() => <SessionSide session={make({ id: 's', cwd: '/w/app' })} stamp="1" editor={{ data: { folder: '/w/feat-x', chosen: false, worktrees: [] }, choose: vi.fn() }} />)
    expect(await screen.findByText('Editor opens feat-x')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open feat-x in VS Code' })).toHaveAttribute('href', '/editor?folder=%2Fw%2Ffeat-x&session=s')
  })

  it('tells the branch, what changed, what happened and who belongs with it', async () => {
    show()
    expect(await screen.findByText('fix-it')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: '2 changed files' })).toHaveTextContent('one.ts')
    expect(await screen.findByRole('link', { name: /PROJ-1 Mend it/ })).toHaveAttribute('href', 'https://x.example/PROJ-1')
    expect(within(screen.getByRole('region', { name: 'Timeline' })).getByText('Started')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Helpers' })).getByRole('link')).toHaveTextContent('crashed')
    expect(within(screen.getByRole('region', { name: 'Same ticket or epic' })).getByRole('link', { name: /its sibling/ })).toHaveAttribute('href', '/sessions/w')
  })

  it('names all that started it, the outermost first, and the one that an older server names', async () => {
    const above = (id: string) => ({ id, name: `the ${id}`, agent: 'claude', harness: 'claude' as const, state: 'running' as const, agent_exited: false, created_at: at })
    mocks.about.mockResolvedValue({ ...about, parent: above('worker'), started_by: [above('orchestrator'), above('worker')] })
    const first = show()
    const links = async () => within(await screen.findByRole('region', { name: 'Started by' })).getAllByRole('link').map((link) => link.getAttribute('href'))
    expect(await links()).toEqual(['/sessions/orchestrator', '/sessions/worker'])
    first.unmount()
    mocks.about.mockResolvedValue({ ...about, parent: above('worker') })
    show()
    expect(await links()).toEqual(['/sessions/worker'])
  })

  it('shows how a file changed, and goes on to the next', async () => {
    mocks.diff.mockImplementation((_: string, path: string) =>
      Promise.resolve(path === 'photo.png' ? { path, text: '', why: 'binary' } : { path, text: '@@ -1 +1 @@\n-old\n+new\n' }),
    )
    show()
    fireEvent.click(await screen.findByRole('button', { name: /one\.ts/ }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText('new')).toBeInTheDocument()
    expect(mocks.diff).toHaveBeenCalledWith('s', 'src/deep/one.ts', '', '/w/app')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Next file' }))
    expect(await within(dialog).findByText('This file: binary.')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Next file' })).toBeDisabled()
  })

  it('says when no folder has a repository, and says when it cannot be read', async () => {
    mocks.repository.mockResolvedValue({ folders: [] } satisfies FolderChanges)
    mocks.about.mockRejectedValue(new Error('no answer'))
    show()
    expect(await screen.findByRole('alert')).toHaveTextContent('no answer')
    expect(await screen.findByText('No folder that this session works in has a git repository.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Branch' })).toBeNull()
    expect(screen.getByRole('heading', { name: 'app' })).toBeInTheDocument()
  })

  it('compares with where the branch began, and asks for the diffs with the same', async () => {
    mocks.repository.mockImplementation((_: string, since: string) => Promise.resolve(since === 'branch' ? { ...changes, repository: { ...repository, base: 'main' } } : changes))
    mocks.diff.mockResolvedValue({ path: 'src/deep/one.ts', text: '@@ -1 +1 @@\n-old\n+new\n' })
    show()
    await screen.findByRole('button', { name: /one\.ts/ })
    expect(onCount).toHaveBeenLastCalledWith(2)
    fireEvent.click(screen.getByRole('button', { name: 'Branch' }))
    expect(await screen.findByText('Since fix-it left main, with what is not committed.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /one\.ts/ }))
    await screen.findByRole('dialog')
    expect(mocks.diff).toHaveBeenCalledWith('s', 'src/deep/one.ts', 'branch', '/w/app')
  })

  it('says when git knows no main branch', async () => {
    show()
    fireEvent.click(await screen.findByRole('button', { name: 'Branch' }))
    expect(await screen.findByText('Git knows no main branch here to compare with.')).toBeInTheDocument()
  })

  it('goes to another folder of the session, and back when that is gone', async () => {
    const folders = ['/w/app', '/w/other']
    let isGone = false
    mocks.repository.mockImplementation((_: string, _since: string, folder: string) => {
      if (folder && isGone) return Promise.reject(new APIError('the folder is no longer there', 404, { reason: 'no_folder' }))
      return Promise.resolve(folder ? { folders, folder, repository: { ...repository, root: folder, branch: 'elsewhere', files: [] } } : { ...changes, folders })
    })
    show()
    const choice = await screen.findByRole('combobox', { name: 'Folder of the changes' })
    expect(choice).toHaveValue('/w/app')
    fireEvent.change(choice, { target: { value: '/w/other' } })
    expect(await screen.findByText('elsewhere')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Folder' })).queryByText('elsewhere')).toBeNull()
    isGone = true
    fireEvent.click(screen.getByRole('button', { name: 'Branch' }))
    expect(await screen.findByText('/w/other is no longer there.')).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: /one\.ts/ })).toBeInTheDocument()
  })

  it('tells only the name of a file that can hold a password', async () => {
    const files = [{ path: '.env', change: 'untracked' as const, secret: true }, ...repository.files]
    mocks.repository.mockResolvedValue({ ...changes, repository: { ...repository, files } })
    mocks.diff.mockResolvedValue({ path: 'src/deep/one.ts', text: '@@ -1 +1 @@\n-old\n+new\n' })
    show()
    const row = await screen.findByRole('button', { name: /\.env/ })
    expect(row).toBeDisabled()
    expect(row).toHaveTextContent('may hold a secret, not shown')
    fireEvent.click(screen.getByRole('button', { name: /one\.ts/ }))
    expect(await screen.findByText('1 of 2')).toBeInTheDocument()
  })

  it('says why a file has no diff, and names a repository in this one', async () => {
    const files = [
      { path: 'deep/nested/', change: 'untracked' as const, why: 'repository' as const },
      { path: 'run.sh', change: 'modified' as const, why: 'mode' as const },
    ]
    mocks.repository.mockResolvedValue({ ...changes, repository: { ...repository, files } })
    show()
    const row = await screen.findByRole('button', { name: /nested/ })
    expect(row).toBeDisabled()
    expect([...row.querySelectorAll('span')].map((e) => e.textContent)).toEqual(['U', 'New, not yet in git: ', 'nested', 'deep', 'a repository of its own'])
    expect(screen.getByRole('button', { name: /run\.sh/ })).toHaveTextContent('only its rights')
  })

  it('counts the files that are too many to be listed', async () => {
    mocks.repository.mockResolvedValue({ ...changes, repository: { ...repository, truncated: true, more: 1200 } })
    show()
    expect(await screen.findByRole('region', { name: '1,202 changed files' })).toHaveTextContent('1200 files more changed than are listed here.')
    expect(onCount).toHaveBeenLastCalledWith(1202)
  })

  it('refreshes when asked, and says when that failed', async () => {
    show()
    await screen.findByRole('button', { name: /one\.ts/ })
    expect(mocks.repository).toHaveBeenLastCalledWith('s', '', '', false)
    mocks.repository.mockRejectedValueOnce(new Error('git took too long'))
    fireEvent.click(screen.getByRole('button', { name: 'Refresh the changes' }))
    expect(mocks.repository).toHaveBeenLastCalledWith('s', '', '', true)
    expect(await screen.findByRole('alert')).toHaveTextContent('This is from before. Reading it again failed: git took too long')
    expect(screen.getByRole('button', { name: /one\.ts/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Refresh the changes' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })

  it('unfolds several diffs where there is room, and stays with that folder', async () => {
    const files = [...repository.files, { path: 'two.ts', change: 'modified' as const, added: 1, removed: 0 }]
    mocks.repository.mockResolvedValue({ ...changes, repository: { ...repository, files } })
    mocks.diff.mockImplementation((_: string, path: string) => Promise.resolve({ path, text: `@@ -1 +1 @@\n-old\n+new ${path}\n` }))
    show(true)
    fireEvent.click(await screen.findByRole('button', { name: /one\.ts/ }))
    fireEvent.click(screen.getByRole('button', { name: /two\.ts/ }))
    expect(await screen.findByText('new src/deep/one.ts')).toBeInTheDocument()
    expect(await screen.findByText('new two.ts')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).toBeNull()
    // The agent can go elsewhere meanwhile.
    fireEvent.click(screen.getByRole('button', { name: 'Refresh the changes' }))
    expect(mocks.repository).toHaveBeenLastCalledWith('s', '', '/w/app', true)
    await waitFor(() => expect(mocks.diff).toHaveBeenCalledTimes(4))
    fireEvent.click(screen.getByRole('button', { name: /one\.ts/ }))
    expect(screen.queryByText('new src/deep/one.ts')).toBeNull()
    expect(screen.getByText('new two.ts')).toBeInTheDocument()
  })

  it('stays with the folder of the open file when an earlier question is answered with another', async () => {
    const folders = ['/w/app', '/w/other']
    const other = { folders, folder: '/w/other', repository: { ...repository, root: '/w/other', branch: 'elsewhere', files: [] } }
    mocks.repository.mockResolvedValue({ ...changes, folders })
    mocks.diff.mockResolvedValue({ path: 'src/deep/one.ts', text: '@@ -1 +1 @@\n-old\n+new\n' })
    show(true)
    const file = await screen.findByRole('button', { name: /one\.ts/ })
    let answer: (late: FolderChanges) => void = () => {}
    mocks.repository.mockReturnValueOnce(new Promise((done) => (answer = done)))
    fireEvent.click(screen.getByRole('button', { name: 'Refresh the changes' }))
    fireEvent.click(file)
    await screen.findByText('new')
    onCount.mockReset()
    await act(async () => answer(other))
    expect(mocks.repository).toHaveBeenLastCalledWith('s', '', '/w/app', true)
    expect(screen.queryByText('elsewhere')).toBeNull()
    expect(screen.getByText('new')).toBeInTheDocument()
    expect(onCount.mock.calls).toEqual([[2]])
  })

  it('offers the folders also when the first answer is an error', async () => {
    const folders = ['/w/app', '/w/other']
    mocks.repository.mockImplementation((_: string, _since: string, folder: string) =>
      folder ? Promise.resolve({ ...changes, folder, folders }) : Promise.reject(new APIError('git failed', 500, { folders })),
    )
    show()
    expect(await screen.findByRole('alert')).toHaveTextContent('git failed')
    const choice = screen.getByRole('combobox', { name: 'Folder of the changes' })
    expect(choice).toHaveValue('')
    fireEvent.change(choice, { target: { value: '/w/app' } })
    expect(await screen.findByRole('button', { name: /one\.ts/ })).toBeInTheDocument()
  })
})
