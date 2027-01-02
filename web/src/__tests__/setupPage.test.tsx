import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import type { ReactElement } from 'react'
import type { HookStatus, SetupInfo, SetupSettings } from '../api/setup'
import type { BrowserRuntime } from '../api/browser'
import { APIError, type ConfigField, type ConfigFile } from '../api/types'
import { HooksPanel } from '../components/setup/HooksPanel'
import { ListenStep } from '../components/setup/ListenStep'
import { useAgentHooks } from '../hooks/useAgentHooks'
import { SetupPage } from '../routes/pages/SetupPage'
import { readListen } from '../lib/listen'
import { ORIGIN, setUp, statusOf } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({
  getSetup: vi.fn(), finishSetup: vi.fn(), getHooks: vi.fn(), installHooks: vi.fn(), approveHooks: vi.fn(),
  getConfig: vi.fn(), validateConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), testNtfy: vi.fn(),
  getTasksSetup: vi.fn(), installTasks: vi.fn(), uninstallTasks: vi.fn(),
  getFolders: vi.fn(), getRemote: vi.fn(), getAgentVersions: vi.fn(), getEditorSetup: vi.fn(), installEditor: vi.fn(), uninstallEditor: vi.fn(),
}))
const shell = vi.hoisted(() => ({
  healthz: null as { alerts: { push: boolean } } | null,
  browser: undefined as { runtime: BrowserRuntime; install: (version: string) => void } | undefined,
}))
vi.mock('../api/client', () => api)
vi.mock('../components/PushPanel', () => ({ PushPanel: () => <p>push block</p> }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ healthz: shell.healthz, browser: shell.browser }) }))

const hook = (harness: 'claude' | 'codex', state: HookStatus['state'], plan: string[] = [], why?: string): HookStatus => ({ harness, state, plan, why, path: `/h/.${harness}/file` })
const MISSING = [hook('claude', 'missing', ["set the Stop hook: 'x' hook claude"]), hook('codex', 'missing', ["set the Stop hook: 'x' hook codex"])]
const UNAPPROVED = [hook('claude', 'ok'), hook('codex', 'unapproved', ["approve the Stop hook: 'x' hook codex"])]
const info = (by = ''): SetupInfo => ({
  pending: true, agents: [{ harness: 'claude', program: '/bin/claude' }, { harness: 'codex', program: '' }],
  listen: { address: '127.0.0.1:7171', by, waits_for: '', network: ['192.0.2.7'] },
  jira_fields: [field('projects.*.tasks.site', 'text'), field('projects.*.tasks.cloud_id', 'text'), field('projects.*.tasks.email', 'text'), field('projects.*.tasks.token', 'secret')],
})
const agent = (name: 'claude' | 'codex') => ({ name, harness: name, command: [name], base_url: '', api_key: null })
const settings: SetupSettings = { agents: [agent('claude'), agent('codex')], default_agent: 'claude', shell: ['zsh'], permissions: 'ask', allowed_origins: [], listen: '127.0.0.1:7171', projects: [],
  public_url: '', updates: { check: true, codex: false }, recovery: { default: 'resume', prompt: 'Go on.' }, theme: { palette: 'fern' },
  alerts: { browser: true, phone: false, hide_titles: true, seen_within_minutes: 5, ntfy: { enabled: false, server: 'https://ntfy.sh', topic: '', token_env: '', include_text: true } },
}
const field = (path: string, type: ConfigField['type'], value?: ConfigField['default'], choices?: string[]): ConfigField => ({ path, type, default: value, choices, description: '' })
const FIELDS = [
  field('default_agent', 'text'), field('shell', 'command', ['zsh']), field('permissions', 'choice', 'ask', ['ask', 'accept_edits', 'plan', 'auto', 'yolo']),
  field('recovery.prompt', 'text', 'Go on.'), field('alerts.browser', 'flag', true), field('alerts.phone', 'flag', false), field('alerts.hide_titles', 'flag', true),
  field('updates.check', 'flag', true), field('theme.palette', 'choice', 'fern', ['fern', 'iris', 'paper', 'graphite']),
]
const file = (more: Partial<ConfigFile> = {}): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings, changed: [], path: '/h/config.yaml', exists: false, revision: 'r1', text: '',
  fields: FIELDS,
  restart: { needed: false, available: true }, started_at: 't1', ...more,
})

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.getSetup.mockResolvedValue(info())
  api.getConfig.mockResolvedValue(file())
  api.getHooks.mockResolvedValue([hook('claude', 'ok')])
  api.validateConfig.mockResolvedValue({ valid: true, problems: [], warnings: [], settings, changed: [] })
  api.finishSetup.mockResolvedValue(undefined)
  api.getFolders.mockResolvedValue({ path: '/', folders: [], truncated: false })
  shell.healthz = null
  shell.browser = undefined
  api.getAgentVersions.mockResolvedValue([])
  api.getEditorSetup.mockResolvedValue({ supported: false })
  api.getRemote.mockResolvedValue(statusOf({ ways: ['tailscale', 'cloudflare', 'other'] }))
})

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
async function openAt(step: number) {
  renderInRouter(SetupPage, '/setup')
  await screen.findByText('/bin/claude')
  for (let i = 0; i < step; i++) press('Next')
}

/** As openAt, in a router that has the pages that the setup leads to. */
async function openAtRouter(step: number) {
  const root = createRootRoute({ component: () => <Outlet /> })
  const at = (path: string, component: () => ReactElement) => createRoute({ getParentRoute: () => root, path, component })
  const router = createRouter({
    routeTree: root.addChildren([at('/setup', SetupPage), at('/', () => <p>home</p>), at('/settings/$section', () => <p>settings</p>)]),
    history: createMemoryHistory({ initialEntries: ['/setup'] }),
    defaultPreload: false,
  })
  render(<RouterProvider router={router} />)
  await screen.findByText('/bin/claude')
  for (let i = 0; i < step; i++) press('Next')
  return { router }
}

const Hooks = () => <HooksPanel hooks={useAgentHooks()} />

describe('The hooks on the Settings page', () => {
  it('say so when all is well', async () => {
    api.getHooks.mockResolvedValue([hook('claude', 'ok'), hook('codex', 'ok')])
    renderInRouter(Hooks, '/settings')
    expect(await screen.findByText('The hooks of Claude Code and Codex are installed.')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('are installed for every agent at once, exactly as shown, and then approved', async () => {
    api.getHooks.mockResolvedValue(MISSING)
    api.installHooks.mockResolvedValue(UNAPPROVED)
    api.approveHooks.mockResolvedValue([hook('claude', 'ok'), hook('codex', 'ok')])
    renderInRouter(Hooks, '/settings')
    expect(await screen.findByText(MISSING[0].plan[0])).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Approve in Codex' })).toBeNull()
    press('Install hooks')
    expect(await screen.findByText(UNAPPROVED[1].plan[0])).toBeInTheDocument()
    expect(api.installHooks).toHaveBeenCalledWith([...MISSING[0].plan, ...MISSING[1].plan])
    press('Approve in Codex')
    expect(await screen.findByText('The hooks of Claude Code and Codex are installed.')).toBeInTheDocument()
    expect(api.approveHooks).toHaveBeenCalledWith(UNAPPROVED[1].plan)
  })

  it('say what to do by hand where Codex cannot be asked', async () => {
    api.getHooks.mockResolvedValue([hook('codex', 'unknown', [], 'Codex refused hooks/list')])
    renderInRouter(Hooks, '/settings')
    expect(await screen.findByText(/Codex refused hooks\/list/)).toBeInTheDocument()
    expect(screen.getByText('/hooks')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('are read again when the files changed meanwhile', async () => {
    api.getHooks.mockResolvedValue(MISSING)
    api.installHooks.mockRejectedValue(new APIError('no', 409, { reason: 'hooks_changed' }))
    renderInRouter(Hooks, '/settings')
    await screen.findByText('Agent hooks')
    press('Install hooks')
    expect(await screen.findByRole('alert')).toHaveTextContent('Look at it again')
    expect(api.getHooks).toHaveBeenCalledTimes(2)
  })
})

describe('SetupPage', () => {
  it('installs Chromium from the wizard while showing separate host setup', async () => {
    const install = vi.fn()
    shell.browser = { runtime: { supported: true, usable: false, installed: false, offered: '1.0', graphicsSetup: 'access' }, install }
    await openAt(6)
    expect(screen.getByText('sessionbay browser setup')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy the command' })).toBeVisible()
    press('Install Chromium 1.0')
    expect(install).toHaveBeenCalledWith('1.0')
  })

  it('offers the Chromium runtime alongside the hooks and lets setup continue without installing it', async () => {
    const install = vi.fn()
    shell.browser = { runtime: { supported: true, usable: false, installed: false, offered: '1.0' }, install }
    await openAt(6)
    expect(screen.getByRole('region', { name: 'Chromium for Browser' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Install Chromium 1.0' })).toBeEnabled()
    press('Next')
    expect(install).not.toHaveBeenCalled()
    expect(screen.queryByRole('region', { name: 'Chromium for Browser' })).not.toBeInTheDocument()
  })

  it('can be skipped, and says which agents are there', async () => {
    await openAt(0)
    expect(screen.getByText(/is not found/)).toBeInTheDocument()
    press('Skip the setup')
    await waitFor(() => expect(api.finishSetup).toHaveBeenCalled())
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('says that an address is waited for, also one that the command line sets', async () => {
    const address = '10.8.0.20:7171'
    for (const by of ['', '--addr']) {
      const shown = render(<ListenStep info={{ ...info(by), listen: { address, by, waits_for: address, network: [] } }} listen={readListen(address)} onChange={() => {}} />)
      expect(screen.getByText(/SessionBay waits for/)).toBeInTheDocument()
      shown.unmount()
    }
    render(<ListenStep info={info()} listen={readListen(address)} onChange={() => {}} />)
    expect(screen.queryByText(/SessionBay waits for/)).toBeNull()
  })

  it('writes only what changed, warns of plain HTTP, and says where a new port leads', async () => {
    const want = 'projects:\n  AB:\n    folder: ~/code/ab\nlisten: "0.0.0.0:8181"\nshell: [bash, --norc]\n'
    api.saveConfig.mockResolvedValue(file({ restart: { needed: true, available: true } }))
    api.applyConfig.mockResolvedValue({ restarting: true, started_at: 't1' })
    await openAt(2)
    press('Add a project')
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'AB' } })
    expect(screen.getByRole('alert')).toHaveTextContent('its key and its folder')
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '~/code/ab' } })
    press('Next')
    await screen.findByRole('region', { name: 'Tasks' })
    for (let i = 0; i < 4; i++) press('Next')
    expect(screen.queryByRole('note')).toBeNull()
    fireEvent.click(screen.getByRole('radio', { name: /Everyone/ }))
    expect(screen.getByRole('note')).toHaveTextContent('plain HTTP')
    fireEvent.change(screen.getByLabelText('Port'), { target: { value: '8181' } })
    fireEvent.change(screen.getByRole('textbox', { name: /^Shell/ }), { target: { value: 'bash --norc' } })
    press('Next')
    press('Next')
    expect(screen.getByText('0.0.0.0:8181')).toBeInTheDocument()
    press('Finish')
    expect(await screen.findByText(/moves to port 8181/)).toBeInTheDocument()
    expect(api.saveConfig).toHaveBeenCalledWith(want, 'r1')
    // Known to the daemon before the restart, since this page never hears of it again.
    expect(api.finishSetup.mock.invocationCallOrder[0]).toBeLessThan(api.applyConfig.mock.invocationCallOrder[0])
  })

  it('warns of a project folder that is not there, and keeps it only when the user goes on', async () => {
    api.getFolders.mockImplementation((path: string) => (path === '/there' ? Promise.resolve({ path, folders: [] }) : Promise.reject(new APIError('there is no such folder', 404))))
    await openAt(2)
    press('Add a project')
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'AB' } })
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '/nope' } })
    press('Next')
    expect(await screen.findByRole('alert')).toHaveTextContent('/nope: there is no such folder')
    expect(screen.getByRole('region', { name: 'Projects' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '/there' } })
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '/nope' } })
    press('Next')
    expect(await screen.findByRole('region', { name: 'Tasks' })).toBeInTheDocument()
  })

  it('takes more folders of a project, looks at each and writes them', async () => {
    api.getFolders.mockImplementation((path: string) => (path === '/gone' ? Promise.reject(new APIError('there is no such folder', 404)) : Promise.resolve({ path, folders: [] })))
    api.saveConfig.mockResolvedValue(file())
    await openAt(2)
    press('Add a project')
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'AB' } })
    press('Add another folder')
    fireEvent.change(screen.getByLabelText('Folder 2 of AB'), { target: { value: '/gone' } })
    expect(screen.getByRole('alert')).toHaveTextContent('its key and its folder')
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '/w/ab' } })
    press('Next')
    expect(await screen.findByRole('alert')).toHaveTextContent('/gone: there is no such folder')
    press('Next')
    await screen.findByRole('region', { name: 'Tasks' })
    for (let i = 0; i < 6; i++) press('Next')
    expect(screen.getByText('More folders of AB')).toBeInTheDocument()
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalledWith('projects:\n  AB:\n    folder: /w/ab\n    folders: [/gone]\n', 'r1'))
  })

  it('says of a folder that a project has twice, before the end', async () => {
    await openAt(2)
    press('Add a project')
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'AB' } })
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '~/ab' } })
    press('Add another folder')
    expect(screen.getByRole('group', { name: 'More folders of AB' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Folder 2 of AB'), { target: { value: '~/ab/' } })
    expect(screen.getByText('~/ab is in the folders of AB twice. Remove one of them.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Folder 2 of AB'), { target: { value: '~/api' } })
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled()
  })

  it('says at the alerts that push begins after the setup, and shows the device only where it runs', async () => {
    await openAt(4)
    fireEvent.click(screen.getByRole('switch', { name: 'Web push' }))
    expect(screen.getByText(/starts once you finish the setup/)).toBeInTheDocument()
    expect(screen.queryByText('push block')).toBeNull()
    expect(screen.queryByText(/Settings|Network/)).toBeNull()
    shell.healthz = { alerts: { push: true } }
    press('Back')
    press('Next')
    expect(await screen.findByText('push block')).toBeInTheDocument()
  })

  it('asks with web push whether pop-ups hide their details, which they do unless turned off', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(4)
    expect(screen.queryByRole('switch', { name: 'Hide details in pop-ups' })).toBeNull()
    fireEvent.click(screen.getByRole('switch', { name: 'Web push' }))
    const hide = screen.getByRole('switch', { name: 'Hide details in pop-ups' })
    expect(hide).toBeChecked()
    fireEvent.click(hide)
    for (let i = 0; i < 5; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalledWith(expect.stringContaining('hide_titles: false'), 'r1'))
  })

  it('preselects an agent that is there, unless the file names one', async () => {
    api.getSetup.mockResolvedValue({ ...info(), agents: [{ harness: 'claude', program: '' }, { harness: 'codex', program: '/bin/codex' }] })
    const first = renderInRouter(SetupPage, '/setup')
    expect(await screen.findByLabelText('Default agent')).toHaveValue('codex')
    first.unmount()
    api.getConfig.mockResolvedValue(file({ text: 'default_agent: claude\n' }))
    renderInRouter(SetupPage, '/setup')
    expect(await screen.findByLabelText('Default agent')).toHaveValue('claude')
  })

  it('shows that the update check of Codex is skipped, and writes only a choice to keep it', async () => {
    api.getSetup.mockResolvedValue({ ...info(), agents: [{ harness: 'claude', program: '/bin/claude' }, { harness: 'codex', program: '/bin/codex' }] })
    api.saveConfig.mockResolvedValue(file())
    await openAt(0)
    expect(screen.getByRole('radio', { name: /Skip the check/ })).toBeChecked()
    expect(screen.getByText(/nothing is written into Codex’s config/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('radio', { name: /Keep it/ }))
    for (let i = 0; i < 9; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalledWith(expect.stringContaining('codex: true'), 'r1'))
  })

  it('leaves an address alone that the command line set', async () => {
    api.getSetup.mockResolvedValue(info('SESSIONBAY_ADDR'))
    await openAt(7)
    expect(screen.getByText('SESSIONBAY_ADDR')).toBeInTheDocument()
    expect(screen.queryByRole('radio')).toBeNull()
  })

  it('shows why the daemon refuses, and keeps what was entered', async () => {
    api.saveConfig.mockRejectedValue(new APIError('SessionBay could not start at 192.0.2.7:7171: taken', 409, { reason: 'listen_not_free' }))
    await openAt(7)
    fireEvent.click(screen.getByRole('radio', { name: /One address/ }))
    expect(screen.getByLabelText('Address to listen at')).toHaveValue('192.0.2.7')
    press('Next')
    press('Next')
    press('Finish')
    expect(await screen.findByRole('alert')).toHaveTextContent('could not start')
    expect(api.applyConfig).not.toHaveBeenCalled()
    expect(screen.getByText('192.0.2.7:7171')).toBeInTheDocument()
  })

  it('writes the choices of the other steps', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(0)
    fireEvent.change(screen.getByLabelText('Default agent'), { target: { value: 'codex' } })
    press('Next')
    fireEvent.change(screen.getByLabelText('Permission mode'), { target: { value: 'plan' } })
    press('Next')
    press('Next')
    press('Next')
    fireEvent.click(screen.getByRole('switch', { name: 'Web push' }))
    for (let i = 0; i < 3; i++) press('Next')
    fireEvent.click(screen.getByRole('switch', { name: 'Look for new releases' }))
    fireEvent.change(screen.getByLabelText('Palette'), { target: { value: 'iris' } })
    press('Next')
    press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalled())
    expect(api.saveConfig.mock.calls[0][0]).toBe('default_agent: codex\npermissions: plan\nalerts:\n  phone: true\nupdates:\n  check: false\ntheme:\n  palette: iris\n')
  })

  it('adds a wrapper beside the agents that were there, from one command line', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(0)
    press('Add a wrapper')
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'claude' } })
    expect(screen.getByRole('alert')).toHaveTextContent('There is one of that name')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'work' } })
    expect(screen.getByRole('alert')).toHaveTextContent('needs its command')
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'router --profile "my work"' } })
    fireEvent.change(screen.getByLabelText('Default agent'), { target: { value: 'work' } })
    press('Next')
    await screen.findByRole('region', { name: 'Permissions' })
    for (let i = 0; i < 8; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalled())
    const text = api.saveConfig.mock.calls[0][0] as string
    expect(text).toContain('claude:\n    harness: claude')
    expect(text).toContain('codex:\n    harness: codex')
    expect(text).toContain('work:\n    harness: claude')
    expect(text).toContain('my work')
    expect(text).toContain('default_agent: work')
  })

  it('names the version of an agent, and warns of one that is newer than tested', async () => {
    api.getAgentVersions.mockResolvedValue([{ harness: 'claude', program: '/bin/claude', version: '9.0.0', tested: '2.1.0', newer: true, agents: ['claude'] }])
    await openAt(0)
    expect(await screen.findByText('Claude Code 9.0.0 is newer than 2.1.0, the last tested with this SessionBay: Chat may misread it.')).toBeInTheDocument()
  })

  it('does not go on with a command of which a quote is not closed', async () => {
    await openAt(0)
    press('Add a wrapper')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'work' } })
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'router --profile "my' } })
    expect(screen.getByLabelText('Command')).toHaveValue('router --profile "my')
    expect(screen.getByRole('alert')).toHaveTextContent('has a quote that is not closed')
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'router --profile "my"' } })
    expect(screen.getByLabelText('Command')).toHaveValue('router --profile "my"')
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled()
  })

  it('keeps the wrapper as the default while it is renamed, and only then', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(0)
    press('Add a wrapper')
    const name = (value: string) => fireEvent.change(screen.getByLabelText('Name'), { target: { value } })
    const isDefault = () => screen.getByLabelText('Default agent')
    // On the way past the name of the default agent, the wrapper does not take its place.
    name('claude')
    name('claude2')
    expect(isDefault()).toHaveValue('claude')
    fireEvent.change(isDefault(), { target: { value: 'claude2' } })
    name('claude')
    name('')
    name('team')
    expect(isDefault()).toHaveValue('team')
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'router' } })
    press('Next')
    await screen.findByRole('region', { name: 'Permissions' })
    for (let i = 0; i < 8; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalled())
    expect(api.saveConfig.mock.calls[0][0]).toContain('default_agent: team')
  })

  it('goes back to the default from before when the wrapper is left out', async () => {
    await openAt(0)
    fireEvent.change(screen.getByLabelText('Default agent'), { target: { value: 'codex' } })
    press('Add a wrapper')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'work' } })
    fireEvent.change(screen.getByLabelText('Default agent'), { target: { value: 'work' } })
    press('Leave the wrapper out')
    expect(screen.getByLabelText('Default agent')).toHaveValue('codex')
  })

  it('stays at the agents where the daemon does not take the wrapper, and says why', async () => {
    api.validateConfig.mockResolvedValue({ valid: false, problems: [{ path: 'agents.work.command', reason: 'router was not found' }], warnings: [], settings: null, changed: [] })
    await openAt(0)
    press('Add a wrapper')
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'work' } })
    fireEvent.change(screen.getByLabelText('Command'), { target: { value: 'router' } })
    press('Next')
    expect(await screen.findByRole('alert')).toHaveTextContent('router was not found')
    expect(screen.getByRole('region', { name: 'Agents' })).toBeInTheDocument()
    api.validateConfig.mockResolvedValue({ valid: true, problems: [], warnings: [], settings, changed: [] })
    press('Next')
    await screen.findByRole('region', { name: 'Permissions' })
  })
})

describe('After a reboot in the setup', () => {
  const chosen = (name: RegExp) => screen.getByRole('radio', { name })
  const box = () => screen.queryByLabelText('Prompt to go on with')
  const saved = () => api.saveConfig.mock.calls[0][0] as string
  const keeps = (value: 'continue' | 'off', prompt: string, text: string) =>
    api.getConfig.mockResolvedValue(file({ text, settings: { ...settings, recovery: { default: value, prompt } } as SetupSettings }))
  async function finish() {
    for (let i = 0; i < 4; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.finishSetup).toHaveBeenCalled())
  }

  it('has resume chosen, and writes nothing when passed over', async () => {
    await openAt(5)
    expect(chosen(/^Resume \(recommended\)/)).toBeChecked()
    expect(screen.getAllByRole('radio')).toHaveLength(4)
    expect(screen.getByText(/costs a model turn for every session/)).toBeInTheDocument()
    expect(box()).toBeNull()
    await finish()
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('offers the prompt for going on, filled in, and writes the choice and a changed prompt', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(5)
    fireEvent.click(chosen(/^Resume and go on/))
    expect(box()).toHaveValue('Go on.')
    expect(screen.getByRole('button', { name: 'Reset to default' })).toBeDisabled()
    fireEvent.change(box()!, { target: { value: 'Run the tests.' } })
    await finish()
    expect(saved()).toBe('recovery:\n  default: continue\n  prompt: Run the tests.\n')
  })

  it('leaves the default prompt out of the file', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(5)
    fireEvent.click(chosen(/^Resume and go on/))
    fireEvent.change(box()!, { target: { value: 'Run the tests.' } })
    press('Reset to default')
    expect(box()).toHaveValue('Go on.')
    await finish()
    expect(saved()).toBe('recovery:\n  default: continue\n')
  })

  it('keeps what is set already', async () => {
    keeps('continue', 'Mine.', 'recovery:\n  default: continue\n  prompt: Mine.\n')
    await openAt(5)
    expect(chosen(/^Resume and go on/)).toBeChecked()
    expect(box()).toHaveValue('Mine.')
    await finish()
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('takes a saved prompt out of the file on reset', async () => {
    keeps('continue', 'Mine.', 'recovery:\n  default: continue\n  prompt: Mine.\n')
    api.saveConfig.mockResolvedValue(file())
    await openAt(5)
    press('Reset to default')
    await finish()
    expect(saved()).toBe('recovery:\n  default: continue\n')
  })

  it('keeps a choice to leave sessions closed', async () => {
    keeps('off', 'Go on.', 'recovery:\n  default: off\n')
    await openAt(5)
    expect(chosen(/^Off/)).toBeChecked()
  })
})

describe('Phone alerts in the setup', () => {
  it('are off, and once turned on get a random topic, can be tried and are saved', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(4)
    const on = screen.getByRole('switch', { name: /Send alerts through ntfy/ })
    expect(on).not.toBeChecked()
    expect(screen.queryByRole('button', { name: 'Send test' })).toBeNull()
    fireEvent.click(on)
    const topic = (screen.getByLabelText('Topic') as HTMLInputElement).value
    expect(topic).toMatch(/^sessionbay-/)
    expect(screen.getByRole('switch', { name: /Include what the agent said/ })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.testNtfy).toHaveBeenCalledWith(expect.stringContaining(`topic: ${topic}`)))
    for (let i = 0; i < 5; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalled())
    expect(api.saveConfig.mock.calls[0][0]).toMatch(/ntfy:\n\s+enabled: true/)
  })
})

describe('VS Code in the setup', () => {
  const offer = { supported: true, installed: false, running: false, version: '', offered: '1.2.3', license: 'https://license.example', accepted: false, job: null }

  it('is offered with the hooks, and holds the finish while it installs', async () => {
    api.getEditorSetup.mockResolvedValue(offer)
    api.installEditor.mockResolvedValue({ ...offer, job: { action: 'install', running: true, steps: ['Downloading'] } })
    await openAt(6)
    expect(screen.getByRole('region', { name: 'Hooks and VS Code' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Install VS Code' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox'))
    press('Install VS Code')
    expect(await screen.findByRole('status')).toHaveTextContent('Downloading')
    press('Next')
    press('Next')
    press('Next')
    expect(screen.getByRole('button', { name: 'Finish' })).toBeDisabled()
  })

  it('is not named elsewhere', async () => {
    await openAt(6)
    expect(screen.getByRole('region', { name: 'Hooks' })).toBeInTheDocument()
  })
})

describe('Other devices in the setup', () => {
  const notNow = () => screen.getByRole('radio', { name: /^Not now/ })
  const way = (name: string) => screen.getByRole('radio', { name: new RegExp(`^${name}`) })
  const changed = () => fireEvent.change(screen.getByRole('textbox', { name: /^Shell/ }), { target: { value: 'bash' } })
  async function openStep() {
    await openAt(8)
    return screen.findByRole('region', { name: 'Other devices' })
  }

  it('asks with "Not now" chosen, and runs nothing', async () => {
    await openStep()
    expect(await screen.findByRole('radio', { name: /^Tailscale/ })).not.toBeChecked()
    expect(notNow()).toBeChecked()
    expect(way('Cloudflare')).not.toBeChecked()
    expect(way('Other')).not.toBeChecked()
    expect(api.getRemote).toHaveBeenCalledTimes(1)
  })

  it('goes Home with "Not now", and Finish names nothing to come', async () => {
    const { router } = await openAtRouter(8)
    await screen.findByRole('radio', { name: /^Not now/ })
    press('Next')
    expect(screen.queryByText(/^Then:/)).toBeNull()
    press('Finish')
    await waitFor(() => expect(router.state.location.href).toBe('/'))
  })

  it.each([
    ['Tailscale', 'tailscale', 'Then: set up Tailscale'],
    ['Cloudflare', 'cloudflare', 'Then: set up Cloudflare'],
    ['Other', 'other', 'Then: set up your own https address'],
  ])('leads to the guided steps of %s after Finish', async (name, word, then) => {
    const { router } = await openAtRouter(8)
    fireEvent.click(await screen.findByRole('radio', { name: new RegExp(`^${name}`) }))
    press('Next')
    expect(screen.getByText(then)).toBeInTheDocument()
    press('Finish')
    await waitFor(() => expect(router.state.location.href).toBe('/settings/remote'))
    expect(router.state.location.state.remoteWay).toBe(word)
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('goes on there only after the restart', async () => {
    api.saveConfig.mockResolvedValue(file({ restart: { needed: true, available: true } }))
    api.applyConfig.mockResolvedValue({ restarting: true, started_at: 't1' })
    const { router } = await openAtRouter(7)
    changed()
    press('Next')
    fireEvent.click(await screen.findByRole('radio', { name: /^Tailscale/ }))
    press('Next')
    api.getConfig.mockResolvedValue(file({ started_at: 't2' }))
    press('Finish')
    expect(await screen.findByText(/This page goes on by itself/)).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/setup')
    await waitFor(() => expect(router.state.location.href).toBe('/settings/remote'), { timeout: 3000 })
    expect(router.state.location.state.remoteWay).toBe('tailscale')
  })

  it('says where to go on when the page cannot do it itself', async () => {
    api.saveConfig.mockResolvedValue(file({ restart: { needed: true, available: false, how: 'start it again' } }))
    await openAt(7)
    changed()
    press('Next')
    fireEvent.click(await screen.findByRole('radio', { name: /^Tailscale/ }))
    press('Next')
    press('Finish')
    expect(await screen.findByRole('status')).toHaveTextContent('Then set up Tailscale under Settings > Remote access')
  })

  it('only says which address is set up already', async () => {
    api.getRemote.mockResolvedValue(setUp())
    await openStep()
    expect(await screen.findByText(ORIGIN)).toBeInTheDocument()
    expect(screen.queryByRole('radio')).toBeNull()
  })

  it('says that the address could not be read, and goes on', async () => {
    api.getRemote.mockRejectedValue(new Error('no daemon'))
    await openStep()
    expect(await screen.findByText(/no daemon/)).toBeInTheDocument()
    expect(screen.queryByRole('radio')).toBeNull()
    press('Next')
    expect(screen.getByRole('button', { name: 'Finish' })).toBeEnabled()
  })

  it('is skipped to Home with the whole setup', async () => {
    const { router } = await openAtRouter(8)
    fireEvent.click(await screen.findByRole('radio', { name: /^Tailscale/ }))
    press('Skip the setup')
    await waitFor(() => expect(router.state.location.href).toBe('/'))
  })
})

describe('the last step', () => {
  it('finishes setup without a workspace layout choice', async () => {
    await openAt(9)
    expect(await screen.findByRole('button', { name: 'Finish' })).toBeEnabled()
    expect(screen.queryByRole('radio', { name: /^(Full|Simple)/ })).toBeNull()
  })
})
