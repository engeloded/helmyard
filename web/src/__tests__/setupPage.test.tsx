import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { HookStatus, SetupInfo, SetupSettings } from '../api/setup'
import { APIError, type ConfigFile } from '../api/types'
import { HooksPanel } from '../components/setup/HooksPanel'
import { useAgentHooks } from '../hooks/useAgentHooks'
import { SetupPage } from '../routes/pages/SetupPage'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({
  getSetup: vi.fn(), finishSetup: vi.fn(), getHooks: vi.fn(), installHooks: vi.fn(), approveHooks: vi.fn(),
  getConfig: vi.fn(), validateConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), testNtfy: vi.fn(),
  getEditorSetup: vi.fn(), installEditor: vi.fn(), uninstallEditor: vi.fn(),
}))
vi.mock('../api/client', () => api)
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ healthz: null }) }))

const hook = (harness: 'claude' | 'codex', state: HookStatus['state'], plan: string[] = [], why?: string): HookStatus => ({ harness, state, plan, why, path: `/h/.${harness}/file` })
const MISSING = [hook('claude', 'missing', ["set the Stop hook: 'x' hook claude"]), hook('codex', 'missing', ["set the Stop hook: 'x' hook codex"])]
const UNAPPROVED = [hook('claude', 'ok'), hook('codex', 'unapproved', ["approve the Stop hook: 'x' hook codex"])]
const info = (by = ''): SetupInfo => ({
  pending: true, agents: [{ harness: 'claude', program: '/bin/claude' }, { harness: 'codex', program: '' }],
  listen: { address: '127.0.0.1:7171', by, network: ['192.0.2.7'] },
})
const settings: SetupSettings = { agents: [], shell: ['zsh'], tasks: { token: null }, permissions: 'ask', allowed_origins: [], listen: '127.0.0.1:7171', projects: [],
  public_url: '', updates: { codex: false }, alerts: { ntfy: { enabled: false, server: 'https://ntfy.sh', topic: '', token_env: '', include_text: true } },
}
const file = (more: Partial<ConfigFile> = {}): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings, changed: [], path: '/h/config.yaml', exists: false, revision: 'r1', text: '', fields: [],
  restart: { needed: false, available: true }, started_at: 't1', ...more,
})

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.getSetup.mockResolvedValue(info())
  api.getConfig.mockResolvedValue(file())
  api.getHooks.mockResolvedValue([hook('claude', 'ok')])
  api.validateConfig.mockResolvedValue({ valid: true, problems: [], warnings: [], settings, changed: [] })
  api.finishSetup.mockResolvedValue(undefined)
  api.getEditorSetup.mockResolvedValue({ supported: false })
})

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
async function openAt(step: number) {
  renderInRouter(SetupPage, '/setup')
  await screen.findByText('/bin/claude')
  for (let i = 0; i < step; i++) press('Next')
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
  it('can be skipped, and says which agents are there', async () => {
    await openAt(0)
    expect(screen.getByText(/is not found/)).toBeInTheDocument()
    press('Skip the setup')
    await waitFor(() => expect(api.finishSetup).toHaveBeenCalled())
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('writes only what changed, warns of plain HTTP, and says where a new port leads', async () => {
    const want = 'shell: [bash, --norc]\nprojects:\n  AB:\n    folder: ~/code/ab\nlisten: "0.0.0.0:8181"\n'
    api.saveConfig.mockResolvedValue(file({ restart: { needed: true, available: true } }))
    api.applyConfig.mockResolvedValue({ restarting: true, started_at: 't1' })
    await openAt(1)
    fireEvent.change(screen.getByRole('textbox', { name: /^Shell/ }), { target: { value: 'bash\n--norc' } })
    press('Add a project')
    fireEvent.change(screen.getByLabelText('Key'), { target: { value: 'AB' } })
    expect(screen.getByRole('alert')).toHaveTextContent('its key and its folder')
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '~/code/ab' } })
    press('Next')
    expect(screen.queryByRole('note')).toBeNull()
    fireEvent.click(screen.getByRole('radio', { name: /Everyone/ }))
    expect(screen.getByRole('note')).toHaveTextContent('plain HTTP')
    fireEvent.change(screen.getByLabelText('Port'), { target: { value: '8181' } })
    press('Next')
    press('Next')
    expect(screen.getByText('0.0.0.0:8181')).toBeInTheDocument()
    press('Finish')
    expect(await screen.findByText(/moves to port 8181/)).toBeInTheDocument()
    expect(api.saveConfig).toHaveBeenCalledWith(want, 'r1')
    expect(api.finishSetup).toHaveBeenCalled()
  })

  it('shows that the update check of Codex is skipped, and writes only a choice to keep it', async () => {
    api.getSetup.mockResolvedValue({ ...info(), agents: [{ harness: 'claude', program: '/bin/claude' }, { harness: 'codex', program: '/bin/codex' }] })
    api.saveConfig.mockResolvedValue(file())
    await openAt(0)
    expect(screen.getByRole('radio', { name: /Skip the check/ })).toBeChecked()
    expect(screen.getByText(/nothing is written into Codex’s config/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('radio', { name: /Keep it/ }))
    for (let i = 0; i < 4; i++) press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalledWith(expect.stringContaining('codex: true'), 'r1'))
  })

  it('leaves an address alone that the command line set', async () => {
    api.getSetup.mockResolvedValue(info('HELMYARD_ADDR'))
    await openAt(2)
    expect(screen.getByText('HELMYARD_ADDR')).toBeInTheDocument()
    expect(screen.queryByRole('radio')).toBeNull()
  })

  it('shows why the daemon refuses, and keeps what was entered', async () => {
    api.saveConfig.mockRejectedValue(new APIError('Helmyard could not start at 192.0.2.7:7171: taken', 409, { reason: 'listen_not_free' }))
    await openAt(2)
    fireEvent.click(screen.getByRole('radio', { name: /One address/ }))
    expect(screen.getByLabelText('Address to listen at')).toHaveValue('192.0.2.7')
    press('Next')
    press('Next')
    press('Finish')
    expect(await screen.findByRole('alert')).toHaveTextContent('could not start')
    expect(api.applyConfig).not.toHaveBeenCalled()
    expect(screen.getByText('192.0.2.7:7171')).toBeInTheDocument()
  })
})

describe('Phone alerts in the setup', () => {
  it('are off, and once turned on get a random topic, can be tried and are saved', async () => {
    api.saveConfig.mockResolvedValue(file())
    await openAt(3)
    const on = screen.getByRole('switch', { name: /Send alerts through ntfy/ })
    expect(on).not.toBeChecked()
    expect(screen.queryByRole('button', { name: 'Send test' })).toBeNull()
    fireEvent.click(on)
    const topic = (screen.getByLabelText('Topic') as HTMLInputElement).value
    expect(topic).toMatch(/^helmyard-/)
    expect(screen.getByRole('switch', { name: /Include what the agent said/ })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Send test' }))
    await waitFor(() => expect(api.testNtfy).toHaveBeenCalledWith(expect.stringContaining(`topic: ${topic}`)))
    press('Next')
    press('Finish')
    await waitFor(() => expect(api.saveConfig).toHaveBeenCalled())
    expect(api.saveConfig.mock.calls[0][0]).toMatch(/ntfy:\n\s+enabled: true/)
  })
})

describe('VS Code in the setup', () => {
  const offer = { supported: true, installed: false, running: false, version: '', offered: '1.2.3', license: 'https://license.example', accepted: false, job: null }

  it('has a step of its own where it can be installed, and holds the finish while it is', async () => {
    api.getEditorSetup.mockResolvedValue(offer)
    api.installEditor.mockResolvedValue({ ...offer, job: { action: 'install', running: true, steps: ['Downloading'] } })
    await openAt(4)
    expect(screen.getByText('5. Editor')).toHaveAttribute('aria-current', 'step')
    expect(screen.getByRole('button', { name: 'Install VS Code' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox'))
    press('Install VS Code')
    expect(await screen.findByRole('status')).toHaveTextContent('Downloading')
    press('Next')
    expect(screen.getByRole('button', { name: 'Finish' })).toBeDisabled()
  })

  it('is no step elsewhere', async () => {
    await openAt(4)
    expect(screen.getByText('5. Finish')).toHaveAttribute('aria-current', 'step')
  })
})
