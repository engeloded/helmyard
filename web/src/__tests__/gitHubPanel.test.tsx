import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent } from '@testing-library/react'
import { GitHubPanel } from '../components/pulls/GitHubPanel'
import type { Healthz, PullList } from '../api/types'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), connect: vi.fn() }))
vi.mock('../api/client', () => ({ getPulls: api.get, refreshPulls: vi.fn(), connectGitHub: api.connect }))
const shell = vi.hoisted(() => ({ snapshot: null, healthz: null as Healthz | null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const list = (status: PullList['status'], more: Partial<PullList> = {}): PullList => ({ status, stale: false, refreshing: false, truncated: false, partial: false, items: [], ...more })

beforeEach(() => {
  Object.values(api).forEach((call) => call.mockReset())
  shell.healthz = { status: 'ok', github: 'off' }
})

describe('GitHubPanel', () => {
  it('is not there without gh', async () => {
    shell.healthz = { status: 'ok' }
    const { container } = renderInRouter(() => <><p>page</p><GitHubPanel /></>)
    await screen.findByText('page')
    expect(container.querySelector('#github')).toBeNull()
    expect(api.get).not.toHaveBeenCalled()
  })

  it('turns on, says as whom it reads and what is wrong, and turns off', async () => {
    api.get.mockResolvedValue(list('off'))
    api.connect.mockResolvedValueOnce(list('on', { login: 'someone', fetched_at: new Date().toISOString(), error: { reason: 'auth', message: 'gh is not logged in.', since: '' } }))
    api.connect.mockResolvedValueOnce(list('off'))
    renderInRouter(GitHubPanel)
    expect(await screen.findByText(/stores no token/)).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'GitHub pull requests' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByText('someone')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('gh is not logged in.')
    fireEvent.click(screen.getByRole('button', { name: 'Turn off' }))
    expect(await screen.findByText(/stores no token/)).toBeInTheDocument()
    expect(api.connect.mock.calls).toEqual([[true], [false]])
  })

  it('says why it could not be turned on', async () => {
    api.get.mockResolvedValue(list('off'))
    api.connect.mockRejectedValue(new Error('the daemon stops'))
    renderInRouter(GitHubPanel)
    fireEvent.click(await screen.findByRole('button', { name: 'Turn on' }))
    expect((await screen.findAllByRole('alert'))[0]).toHaveTextContent('the daemon stops')
  })
})
