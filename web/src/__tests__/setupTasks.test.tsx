import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { ProjectTasks, SetupInfo, SetupSettings, TasksSetup } from '../api/setup'
import type { ConfigField, ConfigFile } from '../api/types'
import { applyDraft, boundToSite, draftOf, leftLogin, NO_TASKS, withSite, type TasksChoice } from '../lib/setupText'
import { SetupPage } from '../routes/pages/SetupPage'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({
  getSetup: vi.fn(), finishSetup: vi.fn(), getHooks: vi.fn(), installHooks: vi.fn(), approveHooks: vi.fn(),
  getConfig: vi.fn(), validateConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), testNtfy: vi.fn(),
  getFolders: vi.fn(), getRemote: vi.fn(), getAgentVersions: vi.fn(), getEditorSetup: vi.fn(), installEditor: vi.fn(), uninstallEditor: vi.fn(),
  getTasksSetup: vi.fn(), installTasks: vi.fn(), uninstallTasks: vi.fn(),
}))
vi.mock('../api/client', () => api)
vi.mock('../components/PushPanel', () => ({ PushPanel: () => null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ healthz: null }) }))

const field = (path: string, type: ConfigField['type'] = 'text'): ConfigField => ({ path, type, description: '' })
const info: SetupInfo = {
  pending: true, agents: [{ harness: 'claude', program: '/bin/claude' }], listen: { address: '127.0.0.1:7171', by: '', waits_for: '', network: [] },
  jira_fields: [field('projects.*.tasks.site'), field('projects.*.tasks.cloud_id'), field('projects.*.tasks.email'), field('projects.*.tasks.token', 'secret')],
}
type Tasks = Partial<ProjectTasks>
const NONE: ProjectTasks = { mode: 'off', site: '', cloud_id: '', email: '', token: null, boards: [], write: false }
/** One project AB, and more when they are given. */
const settingsWith = (...projects: Tasks[]): SetupSettings => ({
  agents: [{ name: 'claude', harness: 'claude', command: ['claude'], base_url: '', api_key: null }], default_agent: 'claude', shell: ['sh'], permissions: 'ask',
  allowed_origins: [], listen: '127.0.0.1:7171',
  projects: projects.map((tasks, i) => ({ name: ['AB', 'CD'][i], folder: `/w/${i}`, tasks: { ...NONE, ...tasks } })), public_url: '',
  updates: { check: true, codex: false }, recovery: { default: 'resume', prompt: 'Go on.' }, theme: { palette: 'fern' },
  alerts: { browser: true, phone: false, hide_titles: true, seen_within_minutes: 5, ntfy: { enabled: false, server: '', topic: '', token_env: '', include_text: true } },
})
const file = (text = '', projects: Tasks[] = [{}], restart: Partial<ConfigFile['restart']> = {}): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings: settingsWith(...projects), changed: [], path: '/h/config.yaml', exists: text !== '', revision: 'r1', text,
  fields: [], restart: { needed: false, available: true, ...restart }, started_at: 't1',
})

const written = (text: string, before: Tasks[], ...chosen: Partial<TasksChoice>[]) => {
  const settings = settingsWith(...before)
  const draft = draftOf(settings, [])
  return applyDraft(text, settings, { ...draft, projects: draft.projects.map((one, i) => ({ ...one, tasks: { ...one.tasks, ...chosen[i] } })) }, info)
}

describe('What the choice of tasks writes', () => {
  const jira = { mode: 'jira', site: 'https://x.example', email: 'a@x.example', token: new Map([['env', 'JIRA']]) } as const
  const inForce = { mode: 'jira', site: jira.site, email: jira.email, token: { env: 'JIRA' } } as const

  it('is nothing when it stays', () => {
    const text = 'experimental: { tasks: false }\n'
    expect(written(text, [{}], {})).toEqual({ text, changes: [] })
  })

  it('is the source of a new project, and no switch', () => {
    const settings = settingsWith()
    const { text } = applyDraft('', settings, { ...draftOf(settings, []), projects: [{ name: 'AB', folder: '/w', folders: [], tasks: { ...NO_TASKS, mode: 'builtin' } }] }, info)
    expect(text).toBe('projects:\n  AB:\n    folder: /w\n    tasks:\n      mode: builtin\n')
  })

  it('has what Jira needs, and where its token is', () => {
    const { text, changes } = written('projects:\n  AB:\n    folder: /w/0\n', [{}], jira)
    expect(text).toContain('    tasks:\n      mode: jira\n      site: https://x.example\n      email: a@x.example\n      token:\n        env: JIRA\n')
    expect(changes).toContainEqual({ what: 'The Jira token of AB is', is: 'in the variable JIRA' })
  })

  const two = 'projects:\n  AB:\n    folder: /w/0\n    tasks: { mode: jira, site: https://x.example }\n  CD:\n    folder: /w/1\n    tasks: { mode: jira }\n'

  it('writes no switch and leaves an old one alone', () => {
    const old = 'experimental: { jira: false }\n'
    for (const text of [two, old + two]) {
      const { text: now, changes } = written(text, [inForce, inForce], { mode: 'off' }, { mode: 'off' })
      expect(now.startsWith(old)).toBe(text.startsWith(old))
      expect(now.replace(old, '')).not.toContain('experimental')
      expect(now).toContain('site: https://x.example')
      expect(changes).toEqual([{ what: 'Tickets of AB come from', is: 'nowhere' }, { what: 'Tickets of CD come from', is: 'nowhere' }])
    }
  })

  it('keeps a token and a cloud ID with their site', () => {
    const one: TasksChoice = { ...NO_TASKS, ...jira, cloudId: 'c1' }
    const moved = withSite(one, 'https://other.example', [one])
    expect(moved).toMatchObject({ site: 'https://other.example', cloudId: '', token: undefined })
    expect(withSite(moved, one.site, [one])).toMatchObject(one)
    // Also one that is in no file yet, and a slash at the end is no other site.
    const typed = withSite(boundToSite(one), one.site + 'x', [])
    expect(typed).toMatchObject({ cloudId: '', token: undefined })
    expect(leftLogin(typed)).toContain(one.site)
    expect(withSite(typed, one.site, [])).toMatchObject(one)
    expect(withSite(boundToSite(one), one.site + '/', [])).toMatchObject({ cloudId: 'c1', token: one.token })
    // What was typed for a new site stays while the site is typed.
    expect(withSite({ ...NO_TASKS, token: one.token }, 'https://n', [])).toMatchObject({ token: one.token })
  })

  it('takes the boards of a Jira site away with the site, and says so', () => {
    const text = 'projects:\n  AB:\n    folder: /w/0\n    tasks:\n      mode: jira\n      site: https://x.example\n      boards: [AB]\n'
    const before: Tasks[] = [{ ...inForce, boards: ['AB'] }]
    const { text: now, changes } = written(text, before, { site: 'https://other.example' })
    expect(now).not.toContain('boards')
    expect(changes).toContainEqual({ what: 'The boards of AB', is: 'none, as they were those of https://x.example' })
    expect(written(text, before, { site: 'https://x.example/' }).text).toContain('boards: [AB]')
  })

  it('leaves out the repositories that Jira would refuse, and says that tickets can be changed', () => {
    const text = 'projects:\n  AB:\n    folder: /w/0\n    tasks:\n      mode: github\n      boards: [demo/shop, AB]\n      write: true\n'
    const { text: now, changes } = written(text, [{ mode: 'github', boards: ['demo/shop', 'AB'], write: true }], jira)
    expect(now).not.toContain('demo/shop')
    expect(now).not.toContain('experimental')
    expect(changes).toContainEqual({ what: 'The boards of AB', is: 'AB' })
    expect(changes).toContainEqual({ what: 'Tickets of AB can be changed in', is: 'Jira' })
  })
})

const engine = (more: Partial<Extract<TasksSetup, { supported: true }>> = {}): TasksSetup => ({
  supported: true, installed: false, usable: false, mcp: false, python: '3.13', program: '/bin/sessionbay', problem: '', used_by: [], job: null, ...more,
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
    api.getFolders.mockResolvedValue({ path: '/', folders: [], truncated: false })
    api.getTasksSetup.mockResolvedValue(engine())
    api.getRemote.mockResolvedValue(null)
    api.getAgentVersions.mockResolvedValue([])
  })

  const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  const next = () => screen.getByRole('button', { name: 'Next' })
  async function open() {
    renderInRouter(SetupPage, '/setup')
    await screen.findByText('/bin/claude')
    for (let i = 0; i < 3; i++) press('Next')
    await screen.findByRole('region', { name: 'Tasks' })
  }
  const choose = (mode: string, project = 'AB') => fireEvent.change(screen.getByLabelText(`Tasks of ${project}`), { target: { value: mode } })

  const builtin = () => screen.getByRole('option', { name: 'SessionBay Tasks' })

  it('has no tasks chosen, offers three ways, and installs nothing', async () => {
    await open()
    expect(screen.getByLabelText('Tasks of AB')).toHaveValue('off')
    expect(screen.getAllByRole('option').map((one) => one.textContent)).toEqual(['No tasks', 'Jira', 'SessionBay Tasks'])
    choose('jira')
    expect(next()).toBeDisabled()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(api.installTasks).not.toHaveBeenCalled()
  })

  it('asks nothing about SessionBay Tasks without a project, or on another step', async () => {
    await open()
    await screen.findByText(/it is not installed/)
    press('Back')
    const asked = api.getTasksSetup.mock.calls.length
    press('Next')
    await waitFor(() => expect(api.getTasksSetup.mock.calls.length).toBe(asked + 1))
  })

  it('has the daemon look at what Jira needs before it goes on', async () => {
    await open()
    choose('jira')
    fireEvent.change(screen.getByLabelText('Jira site'), { target: { value: 'http://x' } })
    expect(screen.getByRole('alert')).toHaveTextContent('Jira for AB needs its site')
    fireEvent.change(screen.getByLabelText('Jira email'), { target: { value: 'a@x.example' } })
    fireEvent.change(screen.getByLabelText('Jira token'), { target: { value: 'env' } })
    fireEvent.change(screen.getByLabelText(/name of the variable/), { target: { value: 'JIRA' } })
    api.validateConfig.mockResolvedValue({ valid: false, problems: [{ path: 'projects.AB.tasks.site', reason: 'needs an https URL' }] })
    fireEvent.click(next())
    expect(await screen.findByText('projects.AB.tasks.site: needs an https URL')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Tasks' })).toBeInTheDocument()
  })

  it('installs SessionBay Tasks on a click, and goes on once it is there', async () => {
    await open()
    await screen.findByText(/runs with Python 3.13/)
    expect(builtin()).toBeDisabled()
    expect(screen.getByLabelText('Tasks of AB')).toHaveAccessibleDescription(/cannot be chosen yet: it is not installed/)
    expect(api.installTasks).not.toHaveBeenCalled()
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      api.installTasks.mockResolvedValue(engine({ job: { action: 'install', running: true, steps: ['Downloading'] } }))
      press('Install SessionBay Tasks')
      expect(await screen.findByText('Downloading')).toBeInTheDocument()
      expect(builtin()).toBeDisabled()
      api.getTasksSetup.mockResolvedValue(engine({ installed: true, usable: true, mcp: true, job: { action: 'install', running: false, steps: [] } }))
      await act(() => vi.advanceTimersByTimeAsync(2100))
    } finally {
      vi.useRealTimers()
    }
    expect(screen.getByText(/is installed, with Python 3.13/)).toBeInTheDocument()
    expect(builtin()).toBeEnabled()
    choose('builtin')
    expect(screen.getByText('sessionbay taskctl project add ab --root /w/0 --prefix AB --database')).toBeInTheDocument()
    expect(next()).toBeEnabled()
  })

  it('says plainly that Python is missing, and looks again', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ python: '', problem: 'Python 3.11 or later is needed (none was found): install it with your package manager' }))
    await open()
    expect(await screen.findByRole('alert')).toHaveTextContent('Python 3.11 or later is needed (none was found)')
    expect(builtin()).toBeDisabled()
    expect(screen.getByText(/cannot be chosen yet: Python 3.11/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Install/ })).toBeNull()
    api.getTasksSetup.mockResolvedValue(engine())
    press('Look again')
    expect(await screen.findByRole('button', { name: 'Install SessionBay Tasks' })).toBeEnabled()
  })

  it('goes on without what only agents need', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ installed: true, usable: true, job: { action: 'install', running: false, steps: [], error: 'no network' } }))
    await open()
    choose('builtin')
    expect(await screen.findByRole('alert')).toHaveTextContent('The boards work, but agents cannot use them yet: no network')
    expect(screen.getByRole('button', { name: 'Install what agents need' })).toBeEnabled()
    expect(next()).toBeEnabled()
  })

  it('keeps SessionBay Tasks where it is set, also while it does not start', async () => {
    api.getConfig.mockResolvedValue(file('', [{ mode: 'builtin' }, {}]))
    await open()
    await screen.findByText(/it is not installed/)
    expect(screen.getAllByRole('option', { name: 'SessionBay Tasks' }).map((one) => (one as HTMLOptionElement).disabled)).toEqual([false, true])
    expect(next()).toBeEnabled()
  })

  it('fills in the Jira that another project has', async () => {
    api.getConfig.mockResolvedValue(file('', [{ mode: 'jira', site: 'https://x.example', email: 'a@x.example', token: { env: 'JIRA' } }, {}]))
    await open()
    choose('jira', 'CD')
    expect(screen.getAllByLabelText('Jira site').map((one) => (one as HTMLInputElement).value)).toEqual(['https://x.example', 'https://x.example'])
    expect(next()).toBeEnabled()
  })

  it('says that tickets need a project', async () => {
    api.getConfig.mockResolvedValue(file('', []))
    await open()
    expect(screen.getByText(/go back and add a project/)).toBeInTheDocument()
    expect(next()).toBeEnabled()
  })

  it('keeps GitHub Issues where they are set', async () => {
    api.getConfig.mockResolvedValue(file('', [{ mode: 'github' }]))
    await open()
    expect(screen.getByLabelText('Tasks of AB')).toHaveValue('github')
  })

  it('keeps the key of a saved project, and not that of a new one', async () => {
    renderInRouter(SetupPage, '/setup')
    await screen.findByText('/bin/claude')
    for (let i = 0; i < 2; i++) press('Next')
    expect(await screen.findByLabelText('Key')).toHaveAttribute('readonly')
    expect(screen.getByLabelText('Key')).toHaveAccessibleDescription(/change the configuration file/)
    press('Add a project')
    expect(screen.getAllByLabelText('Key')[1]).not.toHaveAttribute('readonly')
  })

  it('says that the old block of tickets does nothing, and shows nothing of it', async () => {
    api.getConfig.mockResolvedValue(file('tasks: { mode: jira, token: { env: OLD_TOKEN } }\n'))
    await open()
    expect(screen.getByRole('alert')).toHaveTextContent('its login is no longer used')
    expect(screen.queryByText(/OLD_TOKEN/)).toBeNull()
  })

  it('says where GitHub Issues is set', async () => {
    await open()
    expect(screen.getByRole('link', { name: 'Settings, Projects' })).toHaveAttribute('href', '/settings/projects')
  })

  it('shows how to connect an agent once the server for agents is there', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ installed: true, usable: true, mcp: true, program: '/h/my apps/sessionbay' }))
    await open()
    expect(await screen.findByText('claude mcp add --scope user sessionbay-tasks -- "/h/my apps/sessionbay" taskctl mcp')).toBeInTheDocument()
    expect(screen.getByText('codex mcp add sessionbay-tasks -- "/h/my apps/sessionbay" taskctl mcp')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Copy the command for Codex' })).toBeInTheDocument()
  })

  it('says that boards stay when they are left', async () => {
    api.getConfig.mockResolvedValue(file('', [{ mode: 'builtin' }]))
    await open()
    choose('off')
    expect(screen.getByText(/Boards and tickets stay/)).toBeInTheDocument()
  })

  it('asks for the restart again when a try before only saved', async () => {
    api.getConfig.mockResolvedValue(file('', [{}], { needed: true }))
    api.applyConfig.mockResolvedValue({ restarting: true })
    await open()
    for (let i = 0; i < 6; i++) press('Next')
    expect(screen.getByText(/saved, but not in force yet/)).toBeInTheDocument()
    press('Finish')
    await waitFor(() => expect(api.applyConfig).toHaveBeenCalled())
    expect(api.applyConfig).toHaveBeenCalledWith('r1')
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('lets the user go back from a Jira that is not filled in', async () => {
    await open()
    choose('jira')
    press('Back')
    expect(next()).toBeEnabled()
    press('Next')
    await screen.findByRole('region', { name: 'Tasks' })
    expect(next()).toBeDisabled()
  })

  it('cannot be changed while the daemon looks at it', async () => {
    api.getConfig.mockResolvedValue(file('', [{ mode: 'jira', site: 'https://x.example', email: 'a@x.example', token: { env: 'JIRA' } }]))
    let answer = (_: object) => {}
    api.validateConfig.mockReturnValue(new Promise((done) => { answer = done }))
    await open()
    press('Next')
    await waitFor(() => expect(screen.getByLabelText('Tasks of AB')).toBeDisabled())
    await act(async () => answer({ valid: true, problems: [] }))
    expect(await screen.findByRole('region', { name: 'Alerts' })).toBeInTheDocument()
  })

  it('asks no more about an install once the step is left without it', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ job: { action: 'install', running: true, steps: ['Downloading'] } }))
    await open()
    await screen.findByText('Downloading')
    press('Back')
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      press('Next')
      await screen.findByText('Downloading')
      const first = api.getTasksSetup.mock.calls.length
      await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(api.getTasksSetup.mock.calls.length).toBeGreaterThan(first)
      press('Next')
      await screen.findByRole('region', { name: 'Alerts' })
      const before = api.getTasksSetup.mock.calls.length
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(api.getTasksSetup.mock.calls.length).toBe(before)
    } finally {
      vi.useRealTimers()
    }
    expect(next()).toBeEnabled()
  })

  it('says so when it cannot hear of the install any more, and asks again on a click', async () => {
    api.getTasksSetup.mockResolvedValue(engine({ job: { action: 'install', running: true, steps: ['Downloading'] } }))
    await open()
    await screen.findByText('Downloading')
    press('Back')
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      press('Next')
      await screen.findByText('Downloading')
      api.getTasksSetup.mockRejectedValue(new Error('the daemon is away'))
      for (let i = 0; i < 4; i++) await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(screen.getByRole('alert')).toHaveTextContent('the daemon is away')
      const before = api.getTasksSetup.mock.calls.length
      await act(() => vi.advanceTimersByTimeAsync(6000))
      expect(api.getTasksSetup.mock.calls.length).toBe(before)
    } finally {
      vi.useRealTimers()
    }
    api.getTasksSetup.mockResolvedValue(engine())
    press('Look again')
    expect(await screen.findByRole('button', { name: 'Install SessionBay Tasks' })).toBeEnabled()
  })

  it('takes a login that was just entered from one site to no other', async () => {
    await open()
    choose('jira')
    const site = () => screen.getByLabelText('Jira site')
    fireEvent.change(screen.getByLabelText('Jira token'), { target: { value: 'env' } })
    fireEvent.change(screen.getByLabelText(/name of the variable/), { target: { value: 'JIRA' } })
    fireEvent.change(site(), { target: { value: 'https://one.example' } })
    fireEvent.blur(site())
    expect(screen.getByLabelText('Jira token')).toHaveValue('env')
    fireEvent.change(site(), { target: { value: 'https://two.example' } })
    expect(screen.getByLabelText('Jira token')).toHaveValue('')
  })
})
