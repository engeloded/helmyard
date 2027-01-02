import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ConfigField, ConfigFile, ConfigSettings } from '../api/types'
import type { TasksSetup } from '../api/setup'
import { renderSettings } from './renderSettings'

const api = vi.hoisted(() => ({ get: vi.fn(), validate: vi.fn(), engine: vi.fn(), install: vi.fn(), uninstall: vi.fn() }))
vi.mock('../components/PushPanel', () => ({ PushPanel: () => null }))
vi.mock('../api/client', () => ({
  getConfig: api.get, validateConfig: api.validate, saveConfig: vi.fn(), applyConfig: vi.fn(), getHooks: () => Promise.resolve([]), getSetup: () => new Promise(() => {}),
  getEditorSetup: () => Promise.resolve({ supported: false }), getLogins: () => Promise.resolve([]), getRemote: () => new Promise(() => {}), getAgentConfig: () => Promise.resolve({ agents: [], fields: [] }),
  getAgents: () => Promise.resolve({ default: '', permission_mode: 'ask', items: [] }), getAgentVersions: () => Promise.resolve([]), previewAgentConfig: vi.fn(), saveAgentConfig: vi.fn(), getAlertSwitches: () => Promise.resolve([]), setAlertSwitch: vi.fn(),
  getTasksSetup: api.engine, installTasks: api.install, uninstallTasks: api.uninstall, getFolders: () => Promise.resolve({ path: '/', folders: [] }),
}))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: vi.fn(), healthz: null }) }))

const fields = (choices?: string[]): ConfigField[] => [
  { path: 'projects', type: 'group', description: 'The projects.' },
  { path: 'projects.*.folder', type: 'folder', description: 'Where.' },
  ...(choices ? [{ path: 'projects.*.tasks.mode', type: 'choice', choices, default: 'off', description: 'From where.' } as ConfigField] : []),
]
const settings = { agents: [], shell: ['sh'], permissions: 'ask', allowed_origins: [] } as unknown as ConfigSettings
const fileOf = (text: string, choices?: string[]): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings, changed: [], path: '/h/config.yaml', exists: true, revision: 'r1', text, fields: fields(choices), restart: { needed: false, available: true }, started_at: 't1',
})
const engine = (more: Partial<Extract<TasksSetup, { supported: true }>> = {}): TasksSetup => ({
  supported: true, installed: false, usable: false, mcp: false, python: '3.13', program: '/bin/sessionbay', problem: '', used_by: [], job: null, ...more,
})
const there = { installed: true, usable: true, mcp: true }
const SHOP = 'projects:\n  shop:\n    folder: /w\n'

describe('SessionBay Tasks in the Settings', () => {
  beforeEach(() => {
    Object.values(api).forEach((mock) => mock.mockReset())
    api.get.mockResolvedValue(fileOf(SHOP, ['off', 'jira', 'builtin']))
    api.validate.mockResolvedValue({ valid: true, problems: [], warnings: [], settings, changed: [] })
    api.engine.mockResolvedValue(engine())
  })
  const card = () => screen.findByRole('region', { name: 'SessionBay Tasks' })
  async function openShop() {
    renderSettings('/settings/projects')
    fireEvent.click(await screen.findByRole('button', { name: /^shop/ }))
    return card()
  }
  const builtin = () => screen.getByRole('radio', { name: 'SessionBay Tasks' })

  it('cannot be chosen before it is installed, and says why', async () => {
    const at = await openShop()
    await within(at).findByRole('button', { name: 'Install SessionBay Tasks' })
    expect(builtin()).toBeDisabled()
    expect(screen.getByText(/SessionBay Tasks cannot be chosen yet: it is not installed/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Go to the install of SessionBay Tasks' })).toBeInTheDocument()
    expect(api.install).not.toHaveBeenCalled()
    api.install.mockResolvedValue(engine({ ...there, job: { action: 'install', running: false, steps: [] } }))
    fireEvent.click(within(at).getByRole('button', { name: 'Install SessionBay Tasks' }))
    await waitFor(() => expect(builtin()).toBeEnabled())
    expect(screen.queryByText(/cannot be chosen yet/)).toBeNull()
  })

  it('cannot be chosen while its install still goes on, which would refuse the restart', async () => {
    // The boards can start before the packages for agents are there.
    api.engine.mockResolvedValue(engine({ ...there, mcp: false, job: { action: 'install', running: true, steps: ['Downloading'] } }))
    await openShop()
    expect(await screen.findByText(/cannot be chosen yet: it is being installed/)).toBeInTheDocument()
    expect(builtin()).toBeDisabled()
    api.engine.mockResolvedValue(engine({ ...there, job: { action: 'install', running: false, steps: [] } }))
    await waitFor(() => expect(builtin()).toBeEnabled(), { timeout: 4000 })
  })

  it('has a text checked again once the install is there', async () => {
    renderSettings('/settings/projects')
    fireEvent.change(await screen.findByLabelText('Name of a new project'), { target: { value: 'two' } })
    api.validate.mockResolvedValue({ valid: false, problems: [{ path: 'projects.two.tasks.mode', reason: 'not installed' }], warnings: [], settings: null, changed: [] })
    fireEvent.click(screen.getByRole('button', { name: /Add project/ }))
    await waitFor(() => expect(api.validate).toHaveBeenCalledTimes(1))
    api.validate.mockResolvedValue({ valid: true, problems: [], warnings: [], settings, changed: [] })
    api.install.mockResolvedValue(engine(there))
    fireEvent.click(within(await card()).getByRole('button', { name: 'Install SessionBay Tasks' }))
    await waitFor(() => expect(api.validate).toHaveBeenCalledTimes(2))
  })

  it('leaves a token behind that only the editor of the file had', async () => {
    const typed = 'projects:\n  shop:\n    folder: /w\n    tasks: { mode: jira, site: "https://one.example", token: { env: ONE } }\n'
    const file = fileOf(typed, ['off', 'jira', 'builtin'])
    api.get.mockResolvedValue({ ...file, text: SHOP, fields: [...file.fields, { path: 'projects.*.tasks.site', type: 'text', description: 'The site.' }] })
    await openShop()
    fireEvent.click(screen.getByRole('link', { name: 'Config file' }))
    fireEvent.change(await screen.findByRole('textbox', { name: /config/i }), { target: { value: typed } })
    fireEvent.click(screen.getByRole('link', { name: /^Projects/ }))
    const site = await screen.findByLabelText(/site/i)
    fireEvent.focus(site)
    fireEvent.change(site, { target: { value: 'https://two.example' } })
    expect(await screen.findByText(/were for https:\/\/one.example/)).toBeInTheDocument()
    await waitFor(() => expect(api.validate).toHaveBeenLastCalledWith(expect.not.stringContaining('ONE')))
  })

  it('names an old Python as the reason', async () => {
    api.engine.mockResolvedValue(engine({ python: '', problem: 'Python 3.11 or later is needed (/usr/bin/python3 is Python 3.9): install it' }))
    const at = await openShop()
    expect(await within(at).findByRole('alert')).toHaveTextContent('is Python 3.9')
    expect(screen.getByText(/cannot be chosen yet: Python 3.11 or later is needed\./)).toBeInTheDocument()
    expect(builtin()).toBeDisabled()
  })

  it('stays where the file has it, and is not removed from under a project', async () => {
    api.get.mockResolvedValue(fileOf(`${SHOP}    tasks: { mode: builtin }\n`, ['off', 'jira', 'builtin']))
    api.engine.mockResolvedValue(engine({ installed: true, used_by: ['shop'] }))
    const at = await openShop()
    await within(at).findByText(/Used by shop/)
    expect(builtin()).toBeEnabled()
    expect(within(at).queryByRole('button', { name: /Remove/ })).toBeNull()
  })

  it('is removed after a second click', async () => {
    api.engine.mockResolvedValue(engine(there))
    api.uninstall.mockResolvedValue(engine({ job: { action: 'uninstall', running: false, steps: [] } }))
    const at = await openShop()
    fireEvent.click(await within(at).findByRole('button', { name: 'Remove SessionBay Tasks…' }))
    expect(api.uninstall).not.toHaveBeenCalled()
    expect(within(at).getByText(/boards and tickets stay/)).toBeInTheDocument()
    fireEvent.click(within(at).getByRole('button', { name: 'Remove' }))
    expect(await within(at).findByRole('button', { name: 'Install SessionBay Tasks' })).toBeInTheDocument()
  })

  it('says how to use it once it is there', async () => {
    api.get.mockResolvedValue(fileOf(SHOP))
    api.engine.mockResolvedValue(engine(there))
    renderSettings('/settings/projects')
    expect(await within(await card()).findByText(/choose it under “Tickets from”/)).toBeInTheDocument()
  })

  it('is not asked about in another section', async () => {
    renderSettings('/settings/general')
    await screen.findByRole('heading', { level: 2, name: 'General' })
    expect(api.engine).not.toHaveBeenCalled()
  })
})
