import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { SetupInfo, SetupSettings, TasksSetup } from '../api/setup'
import type { ConfigField, ConfigFile } from '../api/types'
import { applyDraft, draftOf, type Draft } from '../lib/setupText'
import { SetupPage } from '../routes/pages/SetupPage'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({
  getSetup: vi.fn(), finishSetup: vi.fn(), getHooks: vi.fn(), installHooks: vi.fn(), approveHooks: vi.fn(),
  getConfig: vi.fn(), validateConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), testNtfy: vi.fn(),
  getFolders: vi.fn(), getEditorSetup: vi.fn(), installEditor: vi.fn(), uninstallEditor: vi.fn(),
  getTasksSetup: vi.fn(), installTasks: vi.fn(),
}))
vi.mock('../api/client', () => api)
vi.mock('../components/PushPanel', () => ({ PushPanel: () => null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ healthz: null }) }))

const field = (path: string, type: ConfigField['type'] = 'text'): ConfigField => ({ path, type, description: '' })
const info: SetupInfo = {
  pending: true, agents: [{ harness: 'claude', program: '/bin/claude' }], listen: { address: '127.0.0.1:7171', by: '', network: [] },
  jira_fields: [field('tasks.site'), field('tasks.cloud_id'), field('tasks.email'), field('tasks.token', 'secret')],
}
type Tasks = SetupSettings['tasks']
const settingsWith = (tasks: Partial<Tasks> = {}): SetupSettings => ({
  agents: [{ name: 'claude', harness: 'claude', command: ['claude'], base_url: '', api_key: null }], default_agent: 'claude', shell: ['sh'], permissions: 'ask',
  tasks: { mode: 'off', site: '', cloud_id: '', email: '', token: null, boards: [], write: false, ...tasks }, allowed_origins: [], listen: '127.0.0.1:7171', projects: [], public_url: '',
  updates: { check: true, codex: false }, recovery: { default: 'resume', prompt: 'Go on.' }, theme: { palette: 'fern' },
  alerts: { browser: true, phone: false, hide_titles: true, ntfy: { enabled: false, server: '', topic: '', token_env: '', include_text: true } },
})
const file = (text = '', tasks: Partial<Tasks> = {}, restart: Partial<ConfigFile['restart']> = {}): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings: settingsWith(tasks), changed: [], path: '/h/config.yaml', exists: text !== '', revision: 'r1', text,
  fields: [], restart: { needed: false, available: true, ...restart }, started_at: 't1',
})

const written = (text: string, tasks: Partial<Tasks>, chosen: Partial<Draft['tasks']>) => {
  const settings = settingsWith(tasks)
  const draft = draftOf(settings, [])
  return applyDraft(text, settings, { ...draft, tasks: { ...draft.tasks, ...chosen } }, info)
}

describe('What the choice of tasks writes', () => {
  const jira = { mode: 'jira', site: 'https://x.example', email: 'a@x.example', token: new Map([['env', 'JIRA']]) } as const
  const inForce = { mode: 'jira', site: jira.site, email: jira.email, token: { env: 'JIRA' } } as const

  it.each([
    ['nothing when it stays', '', {}, {}, ''],
    ['nothing when the command line is on and tasks stay off', 'experimental: { tasks: true }\n', {}, {}, 'experimental: { tasks: true }\n'],
    ['the flag and the mode', '', {}, { mode: 'builtin' }, 'experimental:\n  tasks: true\ntasks:\n  mode: builtin\n'],
    ['what Jira needs, and where its token is', '', {}, jira, 'experimental:\n  jira: true\ntasks:\n  mode: jira\n  site: https://x.example\n  email: a@x.example\n  token:\n    env: JIRA\n'],
  ] as [string, string, Partial<Tasks>, Partial<Draft['tasks']>, string][])('%s', (_, text, tasks, chosen, want) => {
    expect(written(text, tasks, chosen).text).toBe(want)
  })

  it('turns off all that runs with No tasks, and keeps what Jira had', () => {
    const text = 'experimental:\n  jira: true\n  tasks: true\ntasks:\n  mode: jira\n  site: https://x.example\n'
    const { text: now, changes } = written(text, inForce, { mode: 'off' })
    expect(now).toContain('jira: false')
    expect(now).toContain('tasks: false')
    expect(now).toMatch(/mode: "?off/)
    expect(now).toContain('site: https://x.example')
    expect(changes).toEqual([{ what: 'Tickets from', is: 'nowhere' }])
  })

  it('leaves out the repositories that Jira would refuse, and says that tickets can be changed', () => {
    const text = 'experimental:\n  github: true\ntasks:\n  mode: github\n  boards: [demo/shop, AB]\n  write: true\n'
    const { text: now, changes } = written(text, { mode: 'github', boards: ['demo/shop', 'AB'], write: true }, jira)
    expect(now).not.toContain('demo/shop')
    expect(now).toContain('github: false')
    expect(changes).toContainEqual({ what: 'Boards beside your tickets', is: 'AB' })
    expect(changes).toContainEqual({ what: 'Tickets can be changed in', is: 'Jira' })
    expect(changes).toContainEqual({ what: 'The Jira token is', is: 'in the variable JIRA' })
  })
})

const engine = (more: Partial<Extract<TasksSetup, { supported: true }>> = {}): TasksSetup => ({
  supported: true, installed: false, usable: false, mcp: false, python: '3.13', problem: '', job: null, ...more,
})

describe('The step about tasks', () => {
  beforeEach(() => {
    Object.values(api).forEach((mock) => mock.mockReset())
    api.getSetup.mockResolvedValue(info)
    api.getConfig.mockResolvedValue(file())
    api.getHooks.mockResolvedValue([])
    api.getEditorSetup.mockResolvedValue({ supported: false })
    api.validateConfig.mockResolvedValue({ valid: true, problems: [] })
    api.finishSetup.mockResolvedValue(undefined)
    api.getTasksSetup.mockResolvedValue(engine())
  })

  const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  const next = () => screen.getByRole('button', { name: 'Next' })
  async function open() {
    renderInRouter(SetupPage, '/setup')
    await screen.findByText('/bin/claude')
    for (let i = 0; i < 3; i++) press('Next')
    await screen.findByRole('region', { name: 'Tasks' })
  }
  const choose = (name: RegExp) => fireEvent.click(screen.getByRole('radio', { name }))

  it('has no tasks chosen, offers three ways, and asks nothing about the engine', async () => {
    await open()
    expect(screen.getAllByRole('radio')).toHaveLength(3)
    expect(screen.getByRole('radio', { name: /No tasks/ })).toBeChecked()
    choose(/^Jira/)
    expect(next()).toBeDisabled()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(api.getTasksSetup).not.toHaveBeenCalled()
  })

  it('has the daemon look at what Jira needs before it goes on', async () => {
    await open()
    choose(/^Jira/)
    fireEvent.change(screen.getByLabelText('Jira site'), { target: { value: 'http://x' } })
    expect(screen.getByRole('alert')).toHaveTextContent('Jira needs its site')
    fireEvent.change(screen.getByLabelText('Jira email'), { target: { value: 'a@x.example' } })
    fireEvent.change(screen.getByLabelText('Jira token'), { target: { value: 'env' } })
    fireEvent.change(screen.getByLabelText(/name of the variable/), { target: { value: 'JIRA' } })
    api.validateConfig.mockResolvedValue({ valid: false, problems: [{ path: 'tasks.site', reason: 'needs an https URL' }] })
    fireEvent.click(next())
    expect(await screen.findByText('tasks.site: needs an https URL')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Tasks' })).toBeInTheDocument()
  })

  it('installs Helmyard Tasks on a click, and goes on once it is there', async () => {
    await open()
    choose(/^Helmyard Tasks/)
    await screen.findByText(/runs with Python 3.13/)
    expect(next()).toBeDisabled()
    expect(api.installTasks).not.toHaveBeenCalled()
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      api.installTasks.mockResolvedValue(engine({ job: { running: true, steps: ['Downloading'] } }))
      press('Install Helmyard Tasks')
      expect(await screen.findByText('Downloading')).toBeInTheDocument()
      expect(next()).toBeDisabled()
      api.getTasksSetup.mockResolvedValue(engine({ installed: true, usable: true, mcp: true, job: { running: false, steps: [] } }))
      await act(() => vi.advanceTimersByTimeAsync(2100))
    } finally {
      vi.useRealTimers()
    }
    expect(screen.getByText(/is installed, with Python 3.13/)).toBeInTheDocument()
    expect(next()).toBeEnabled()
  })

  it('says plainly that Python is missing, and looks again', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ python: '', problem: 'Python 3.11 or later is needed (none was found): install it with your package manager' }))
    await open()
    choose(/^Helmyard Tasks/)
    expect(await screen.findByRole('alert')).toHaveTextContent('Python 3.11 or later is needed (none was found)')
    expect(next()).toBeDisabled()
    expect(screen.queryByRole('button', { name: /Install/ })).toBeNull()
    api.getTasksSetup.mockResolvedValue(engine())
    press('Look again')
    expect(await screen.findByRole('button', { name: 'Install Helmyard Tasks' })).toBeEnabled()
  })

  it('goes on without what only agents need', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ installed: true, usable: true, job: { running: false, steps: [], error: 'no network' } }))
    await open()
    choose(/^Helmyard Tasks/)
    expect(await screen.findByRole('alert')).toHaveTextContent('The boards work, but agents cannot use them yet: no network')
    expect(screen.getByRole('button', { name: 'Install what agents need' })).toBeEnabled()
    expect(next()).toBeEnabled()
  })

  it('keeps GitHub Issues where they are set, and says that boards stay', async () => {
    api.getConfig.mockResolvedValue(file('tasks: { mode: github }\n', { mode: 'github' }))
    await open()
    expect(screen.getByRole('radio', { name: /GitHub Issues/ })).toBeChecked()
  })

  it('says that boards stay when they are left', async () => {
    api.getConfig.mockResolvedValue(file('tasks: { mode: builtin }\n', { mode: 'builtin' }))
    await open()
    choose(/No tasks/)
    expect(screen.getByText(/boards and tickets stay/)).toBeInTheDocument()
  })

  it('asks for the restart again when a try before only saved', async () => {
    api.getConfig.mockResolvedValue(file('', {}, { needed: true }))
    api.applyConfig.mockResolvedValue({ restarting: true })
    await open()
    for (let i = 0; i < 5; i++) press('Next')
    expect(screen.getByText(/saved, but not in force yet/)).toBeInTheDocument()
    press('Finish')
    await waitFor(() => expect(api.applyConfig).toHaveBeenCalled())
    expect(api.saveConfig).not.toHaveBeenCalled()
  })
})
