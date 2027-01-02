import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, renderHook, screen, waitFor, within } from '@testing-library/react'
import { APIError, type ConfigCheck, type ConfigField, type ConfigFile, type ConfigSettings } from '../api/types'
import { useSettings } from '../hooks/useSettings'
import { setUp, statusOf } from './remoteFixtures'
import { renderSettings } from './renderSettings'

const api = vi.hoisted(() => ({ get: vi.fn(), validate: vi.fn(), save: vi.fn(), apply: vi.fn(), toast: vi.fn(), hooks: vi.fn(), agents: vi.fn(), offered: vi.fn(), preview: vi.fn(), saveAgents: vi.fn(), setup: vi.fn(), versions: vi.fn(), logins: vi.fn(), remote: vi.fn(), kinds: vi.fn(), setKind: vi.fn() }))
const shell = vi.hoisted(() => ({ healthz: null as { alerts: { browser?: boolean; push: boolean; ntfy?: boolean }; tasks?: string } | null }))
const looks = vi.hoisted(() => [] as unknown[])
vi.mock('../components/PushPanel', () => ({
  PushPanel: ({ look }: { look?: unknown }) => {
    looks.push(look)
    return null
  },
}))
vi.mock('../api/client', () => ({
  getConfig: api.get, validateConfig: api.validate, saveConfig: api.save, applyConfig: api.apply, getHooks: api.hooks, getSetup: api.setup, getEditorSetup: () => Promise.resolve({ supported: false }), getTasksSetup: () => Promise.resolve({ supported: false }), getLogins: api.logins, getRemote: api.remote, getAgentConfig: api.agents, getAgents: api.offered, getAgentVersions: api.versions, previewAgentConfig: api.preview, saveAgentConfig: api.saveAgents, getAlertSwitches: api.kinds, setAlertSwitch: api.setKind,
}))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: api.toast, healthz: shell.healthz }) }))

const FIELDS: ConfigField[] = [
  { path: 'agents', type: 'group', description: 'The agents.' },
  { path: 'agents.*.harness', type: 'choice', choices: ['claude', 'codex'], description: 'Which program.' },
  { path: 'agents.*.command', type: 'command', description: 'The program and its arguments.' },
  { path: 'agents.*.api_key', type: 'secret', description: 'Where the key is.' },
  { path: 'default_agent', type: 'text', description: 'The chosen agent.' },
  { path: 'shell', type: 'command', default: ['zsh'], description: 'The shell.' },
  { path: 'actions', type: 'group', description: 'The buttons.' },
  { path: 'actions.*.label', type: 'text', description: 'The text.' },
  { path: 'actions.*.prompt', type: 'prompt', description: 'The prompt.' },
  { path: 'actions.*.prompt.claude', type: 'text', description: 'For Claude Code.' },
  { path: 'actions.*.prompt.codex', type: 'text', description: 'For Codex.' },
  { path: 'group_by', type: 'list', choices: ['epic', 'ticket', 'folder'], default: ['epic', 'ticket', 'folder'], description: 'Groups.' },
  { path: 'permissions', type: 'choice', choices: ['ask', 'yolo'], default: 'ask', description: 'What agents may do.' },
  { path: 'alerts.phone', type: 'flag', default: false, description: 'Web push.' },
  { path: 'allowed_origins', type: 'list', default: [], description: 'Other addresses.' },
  { path: 'brand_new', type: 'text', description: 'Of a later version.' },
]
const TEXT = '# mine\nagents:\n  work:   # the router\n    harness: claude\n    command: [router, claude]\npermissions: ask # careful\n'

const settingsWith = (more: Partial<ConfigSettings> = {}): ConfigSettings => ({
  agents: [{ name: 'work', command: ['router', 'claude'], base_url: '', api_key: null }],
  shell: ['zsh'], permissions: 'ask', allowed_origins: [], ...more,
})
const checkOf = (more: Partial<ConfigCheck> = {}): ConfigCheck => ({ valid: true, problems: [], warnings: [], settings: settingsWith(), changed: [], ...more })
const fileOf = (more: Partial<ConfigFile> = {}): ConfigFile => ({
  ...checkOf(), path: '/h/config.yaml', exists: true, revision: 'r1', text: TEXT, fields: FIELDS,
  restart: { needed: false, available: true }, started_at: 't1', ...more,
})

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(fileOf())
  api.validate.mockResolvedValue(checkOf())
  api.hooks.mockResolvedValue([])
  api.setup.mockResolvedValue({ pending: false, agents: [], listen: { address: '127.0.0.1:7171', by: '', waits_for: '', network: ['192.0.2.7'] } })
  api.agents.mockResolvedValue({ agents: [], fields: [] })
  api.offered.mockResolvedValue({ default: 'work', permission_mode: 'ask', items: [] })
  api.versions.mockResolvedValue([])
  api.kinds.mockResolvedValue([{ kind: 'question', on: true }, { kind: 'plan', on: true }])
  api.setKind.mockResolvedValue([{ kind: 'question', on: false }, { kind: 'plan', on: true }])
  api.logins.mockResolvedValue([])
  api.remote.mockReturnValue(new Promise(() => {}))
})

const link = (name: string | RegExp) => within(screen.getByRole('navigation', { name: 'Settings' })).getByRole('link', { name })
async function go(name: string) {
  fireEvent.click(link(new RegExp(`^${name}(?:,|$)`)))
  await screen.findByRole('heading', { level: 2, name })
}
async function open(section = 'agents') {
  const router = renderSettings(`/settings/${section}`)
  await screen.findByRole('navigation', { name: 'Settings' })
  await waitFor(() => expect(screen.queryByText('Loading the settings…')).toBeNull())
  return router
}
const showFile = () => go('Config file')
const area = () => screen.getByLabelText<HTMLTextAreaElement>('Text of the configuration file')
const type = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const pick = (label: string, option: string) => fireEvent.click(within(screen.getByLabelText(label)).getByLabelText(option))
const flip = (label: string) => fireEvent.click(screen.getByLabelText(label))
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))

describe('Remote access in the Settings', () => {
  const panel = () => screen.findByRole('region', { name: 'Address' })

  it('opens with the way that the setup chose, once, and keeps nothing of it', async () => {
    api.remote.mockResolvedValue(statusOf({ ways: ['tailscale', 'other'] }))
    const router = renderSettings('/')
    await screen.findByText('elsewhere')
    await act(() => router.navigate({ to: '/settings/$section', params: { section: 'remote' }, state: { remoteWay: 'other' } }))
    await panel()
    expect(await screen.findByRole('radio', { name: /^Other/ })).toBeChecked()
    expect(router.history.location.state.remoteWay).toBeUndefined()
    await go('General')
    await go('Remote access')
    expect(await screen.findByRole('radio', { name: /^Other/ })).not.toBeChecked()
  })

  it('takes no way from an address', async () => {
    api.remote.mockResolvedValue(statusOf({ ways: ['tailscale', 'other'] }))
    await open('remote?way=other')
    expect(await screen.findByRole('radio', { name: /^Other/ })).not.toBeChecked()
  })

  it('does not offer to close the plain address while something is not saved', async () => {
    api.remote.mockResolvedValue(setUp({ open_listen: '0.0.0.0:7171' }))
    await open('file')
    fireEvent.change(area(), { target: { value: `${TEXT}shell: [bash]\n` } })
    await go('Remote access')
    const card = await screen.findByRole('region', { name: 'Plain address' })
    expect(card).toHaveTextContent('Save or discard your unsaved changes first.')
    expect(within(card).queryByRole('button', { name: 'Close the plain address' })).toBeNull()
  })

  /** The Settings at Remote access, with a plain address to close and a file that the click changes. */
  async function toClose() {
    const listening = (listen: string, more: Partial<ConfigFile> = {}) => fileOf({ text: `${TEXT}listen: ${listen}\n`, settings: settingsWith({ listen }), ...more })
    const written = listening('127.0.0.1:7171', { text: `${TEXT}listen: "127.0.0.1:7171"\n`, revision: 'r2', changed: ['listen'], restart: { needed: true, available: true } })
    api.remote.mockResolvedValue(setUp({ open_listen: '0.0.0.0:7171' }))
    api.get.mockResolvedValue(listening('0.0.0.0:7171'))
    api.save.mockImplementation(async () => {
      api.get.mockResolvedValue(written)
      return written
    })
    await open('remote')
    return { written, card: await screen.findByRole('region', { name: 'Plain address' }) }
  }
  const notUnsaved = () => {
    expect(screen.queryByRole('button', { name: 'Keep my text' })).toBeNull()
    expect(screen.queryByText(/unsaved changes/i)).toBeNull()
  }

  it('closes the plain address and takes the written file for its own', async () => {
    const { written, card } = await toClose()
    api.apply.mockImplementation(async () => {
      api.get.mockResolvedValue({ ...written, started_at: 't2', restart: { needed: false, available: true } })
      return { restarting: true, started_at: 't1' }
    })
    fireEvent.click(within(card).getByRole('button', { name: 'Close the plain address' }))
    await waitFor(() => expect(api.toast).toHaveBeenCalledWith({ title: 'The plain address is closed' }), { timeout: 4000 })
    await act(async () => {})
    notUnsaved()
  })

  it('goes on offering the restart after a refused one', async () => {
    const { card } = await toClose()
    api.apply.mockRejectedValue(new APIError('busy', 409, { error: 'busy' }))
    fireEvent.click(within(card).getByRole('button', { name: 'Close the plain address' }))
    await within(card).findByRole('button', { name: 'Try the restart again' })
    await act(async () => {})
    expect(within(card).getByRole('button', { name: 'Try the restart again' })).toBeEnabled()
    notUnsaved()
  })

  it('asks for the address again once the daemon was started anew, as after Apply', async () => {
    api.remote.mockResolvedValue(statusOf())
    api.get.mockResolvedValue(fileOf({ restart: { needed: true, available: true } }))
    api.apply.mockRejectedValue(new TypeError('Failed to fetch'))
    await open('remote')
    const before = api.remote.mock.calls.length
    api.get.mockResolvedValue(fileOf({ started_at: 't2' }))
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(api.remote.mock.calls.length).toBeGreaterThan(before), { timeout: 4000 })
  })
})

describe('useSettings, read anew after a restart', () => {
  it('keeps text typed meanwhile, also when asked from before it was typed', async () => {
    const { result } = renderHook(() => useSettings(() => {}))
    await waitFor(() => expect(result.current.file).not.toBeNull())
    const { refresh } = result.current
    act(() => result.current.change('mine: 1\n'))
    api.get.mockResolvedValue(fileOf({ text: 'theirs: 1\n', revision: 'r2' }))
    await act(async () => refresh())
    expect(result.current.text).toBe('mine: 1\n')
    expect(result.current.theirs?.revision).toBe('r2')
  })
})

describe('Push to this device in the Settings', () => {
  it('is looked at again once the daemon was started again with push on', async () => {
    shell.healthz = { alerts: { push: false } }
    renderSettings('/settings/notifications')
    await waitFor(() => expect(looks.at(-1)).toContain('t1|false'))
    cleanup()
    shell.healthz = { alerts: { push: true } }
    api.get.mockResolvedValue(fileOf({ started_at: 't2' }))
    renderSettings('/settings/notifications')
    await waitFor(() => expect(looks.at(-1)).toContain('t2|true'))
    shell.healthz = null
  })
})

describe('What you hear about, in the Settings', () => {
  const card = () => screen.getByRole('region', { name: 'What you hear about' })

  it('is in force at once, without a bar to save', async () => {
    await open('notifications')
    fireEvent.click(await within(card()).findByRole('switch', { name: 'Questions' }))
    await waitFor(() => expect(api.setKind).toHaveBeenCalledWith('question', false))
    expect(within(card()).getByRole('switch', { name: 'Questions' })).not.toBeChecked()
    expect(screen.queryByRole('button', { name: /^Save/ })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Discard' })).toBeNull()
  })

  it('is read only when it is looked at', async () => {
    await open('general')
    expect(api.kinds).not.toHaveBeenCalled()
  })

  it('says when no channel is on', async () => {
    shell.healthz = { alerts: { browser: false, push: false, ntfy: false } }
    await open('notifications')
    expect(within(card()).getByText('No channel is on, so nothing is sent.')).toBeInTheDocument()
    cleanup()
    shell.healthz = { alerts: { browser: true, push: false } }
    await open('notifications')
    expect(within(card()).queryByText('No channel is on, so nothing is sent.')).toBeNull()
    shell.healthz = null
  })
})

describe('SettingsPage', () => {
  it('takes a command as one line, and offers to split one that was written as a single name', async () => {
    api.get.mockResolvedValue(fileOf({ text: 'agents:\n  work:\n    harness: claude\n    command: ["wrapper --harness claude"]\n' }))
    await open()
    press(/^work/)
    expect(screen.getByLabelText('Command')).toHaveValue('"wrapper --harness claude"')
    press('Split into program and arguments')
    expect(screen.getByLabelText('Command')).toHaveValue('wrapper --harness claude')
    type('Command', 'wrapper --name "a b"')
    expect(screen.getByLabelText('Command')).toHaveValue('wrapper --name "a b"')
    await showFile()
    expect(area().value).toContain('wrapper')
    expect(area().value).toContain('a b')
    expect(area().value).not.toContain('wrapper --harness claude')
  })

  it('gives a command with a quote that is not closed to the daemon as typed, which refuses it', async () => {
    api.get.mockResolvedValue(fileOf({ text: 'agents:\n  work:\n    harness: claude\n    command: [router]\n' }))
    await open()
    press(/^work/)
    type('Command', 'router "a')
    expect(screen.getByLabelText('Command')).toHaveValue('router "a')
    await showFile()
    expect(area().value).toContain('command: "router \\"a"')
    await go('Agents')
    if (!screen.queryByLabelText('Command')) press(/^work/)
    // Opened again, it is still what the file has, and says what is wrong with it.
    press(/^work/)
    expect(screen.queryByLabelText('Command')).toBeNull()
    press(/^work/)
    expect(screen.getByLabelText('Command')).toHaveValue('router "a')
    expect(screen.getByText('A quote is not closed.')).toBeInTheDocument()
    type('Command', 'router "a"')
    await showFile()
    expect(area().value).toContain('[router, a]')
  })

  it('warns on the row of an agent whose program is newer than the tested one', async () => {
    api.versions.mockResolvedValue([{ harness: 'claude', program: '/bin/claude', version: '9.0.0', tested: '2.1.0', newer: true, agents: ['work'] }])
    await open()
    expect(await screen.findByText('Claude Code 9.0.0 is newer than 2.1.0, the last tested with this SessionBay: Chat may misread it.')).toBeInTheDocument()
  })

  it('says on an agent’s row why it cannot be used', async () => {
    api.offered.mockResolvedValue({ default: '', permission_mode: 'ask', items: [], unavailable: [{ name: 'work', harness: 'claude', reason: 'restart SessionBay to use it' }] })
    await open()
    expect(await screen.findByText('restart SessionBay to use it')).toBeInTheDocument()
  })

  it('says that the settings decide which commands run', async () => {
    await open()
    expect(screen.getByRole('note')).toHaveTextContent(/which commands run on this machine, as you/)
  })

  it('has a place for every key, also for one that this version does not know', async () => {
    await open()
    press(/^work/)
    for (const label of ['Program', 'Command', 'Provider key', 'Default agent', 'Shell', 'Group sessions by', 'Permission mode', 'Web push', 'Other addresses', 'Brand new']) {
      expect(screen.getByText(new RegExp(`^(${label})$`))).toBeInTheDocument()
    }
    await go('General')
    expect(within(screen.getByRole('region', { name: 'More' })).getByLabelText('Brand new')).toBeInTheDocument()
    expect(screen.getByLabelText('Shell')).toHaveAttribute('placeholder', 'zsh')
    expect(screen.getByLabelText('Web push')).toHaveAttribute('aria-checked', 'false')
  })

  it('changes only what the form is about in the text, and saves that text', async () => {
    api.save.mockResolvedValue(fileOf({ revision: 'r2' }))
    await open()
    flip('Web push')
    press(/^work/)
    type('Command', 'router --fast claude')
    await showFile()
    const want = TEXT.replace('[router, claude]', '[router, --fast, claude]') + 'alerts:\n  phone: true\n'
    expect(area()).toHaveValue(want)
    press('Save only')
    await waitFor(() => expect(api.save).toHaveBeenCalledWith(want, 'r1'))
  })

  it('shows what may run after the change, and saves only when the user agrees', async () => {
    api.validate.mockResolvedValue(checkOf({ settings: settingsWith({ shell: ['fish', '-l'] }) }))
    api.save.mockResolvedValue(fileOf())
    await open()
    type('Shell', 'fish -l')
    press('Save only')
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('A shell session runs')
    expect(within(dialog).getByText('fish -l')).toBeInTheDocument()
    expect(dialog).not.toHaveTextContent('router')
    expect(api.save).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1))
  })

  it('names the lines that are wrong, goes to them, and does not save', async () => {
    api.validate.mockResolvedValue(checkOf({ valid: false, settings: null, problems: [{ line: 6, path: 'permissions', reason: '"all" is not one of ask, yolo' }] }))
    await open()
    await showFile()
    fireEvent.change(area(), { target: { value: TEXT.replace('ask', 'all') } })
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('permissions: "all" is not one of ask, yolo')
    expect(screen.getByRole('button', { name: 'Save only' })).toBeDisabled()
    expect([...document.querySelectorAll('[data-wrong]')].map((el) => el.textContent)).toEqual(['6'])
    fireEvent.click(within(alert).getByRole('button', { name: 'Line 6' }))
    await waitFor(() => expect(area().value.slice(area().selectionStart, area().selectionEnd)).toBe('permissions: all # careful'))
    expect(api.save).not.toHaveBeenCalled()
  })

  it('leaves a text that the form cannot read to the file', async () => {
    api.get.mockResolvedValue(fileOf({ valid: false, settings: null, text: 'a: [', problems: [{ line: 1, reason: 'did not find' }] }))
    await open('network')
    expect(screen.getAllByText(/The form cannot read the file/).filter((one) => !one.closest('[hidden]'))).toHaveLength(1)
  })

  it('keeps the text when the file was changed meanwhile, and replaces it only after a choice', async () => {
    await open()
    pick('Permission mode', 'Bypass permissions')
    const mine = TEXT.replace('permissions: ask', 'permissions: yolo')
    api.save.mockRejectedValueOnce(new APIError('the file was changed', 409, { reason: 'config_changed' }))
    api.get.mockResolvedValue(fileOf({ text: '# theirs\n', revision: 'r9' }))
    press('Save only')
    expect(await screen.findByText(/changed since you opened it/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save only' })).toBeDisabled()
    press('Keep my text')
    await showFile()
    expect(area()).toHaveValue(mine)
    api.save.mockResolvedValue(fileOf({ text: mine, revision: 'r10' }))
    press('Save only')
    await waitFor(() => expect(api.save).toHaveBeenLastCalledWith(mine, 'r9'))
  })

  it('takes their text when the user says so', async () => {
    await open()
    pick('Permission mode', 'Bypass permissions')
    api.save.mockRejectedValueOnce(new APIError('the file was changed', 409, { reason: 'config_changed' }))
    api.get.mockResolvedValue(fileOf({ text: 'permissions: yolo\n', revision: 'r9' }))
    press('Save only')
    fireEvent.click(await screen.findByRole('button', { name: /^Take the file/ }))
    await showFile()
    expect(area()).toHaveValue('permissions: yolo\n')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('shows nothing to edit while the file is withheld, and keeps what was typed', async () => {
    await open()
    pick('Permission mode', 'Bypass permissions')
    api.save.mockRejectedValueOnce(new APIError('line 3 seems to hold a key', 409, { reason: 'config_withheld' }))
    api.get.mockResolvedValue(fileOf({ text: '', settings: null, withheld: 'line 3 seems to hold a key', revision: 'r9' }))
    press('Save only')
    expect(await screen.findByText(/line 3 seems to hold a key/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Permission mode')).toBeNull()
    press('Your text, which was not saved')
    expect(area().value).toContain('permissions: yolo')
    expect(area()).toHaveAttribute('readonly')
  })

  it('leaves a secret with a line end in a word of its command to the file', async () => {
    api.get.mockResolvedValue(fileOf({ text: 'agents:\n  work:\n    harness: claude\n    api_key:\n      command: [pass, "a\\nb"]\n' }))
    await open()
    press(/^work/)
    expect(screen.queryByLabelText('Provider key')?.tagName).toBe('BUTTON')
  })

  it('quotes the words of a command that are empty or have blanks', async () => {
    api.get.mockResolvedValue(fileOf({ text: 'shell: [zsh, " -l", ""]\n' }))
    await open()
    expect(screen.getByLabelText('Shell')).toHaveValue('zsh " -l" ""')
  })

  async function withheldAfterTyping() {
    await open()
    pick('Permission mode', 'Bypass permissions')
    api.save.mockRejectedValueOnce(new APIError('line 3 seems to hold a key', 409, { reason: 'config_withheld' }))
    api.get.mockResolvedValueOnce(fileOf({ text: '', settings: null, withheld: 'line 3 seems to hold a key', revision: 'r9' }))
    press('Save only')
    await screen.findByText(/line 3 seems to hold a key/)
  }

  it('asks before the file that is read again takes the place of unsaved text', async () => {
    await withheldAfterTyping()
    api.get.mockResolvedValue(fileOf({ text: '# fixed\n', revision: 'r10' }))
    press('Read the file again')
    expect(await screen.findByRole('button', { name: /^Take the file/ })).toBeInTheDocument()
    await showFile()
    expect(area().value).toContain('permissions: yolo')
    press(/^Take the file/)
    expect(area()).toHaveValue('# fixed\n')
  })

  it('keeps unsaved text when the file that is read again is still withheld', async () => {
    await withheldAfterTyping()
    api.get.mockResolvedValue(fileOf({ text: '', settings: null, withheld: 'line 4 seems to hold a key', revision: 'r10' }))
    press('Read the file again')
    await screen.findByText(/line 4 seems to hold a key/)
    press('Your text, which was not saved')
    expect(area().value).toContain('permissions: yolo')
  })

  it('offers to keep the address of this page', async () => {
    await open()
    type('Other addresses', 'https://other.example')
    api.save.mockRejectedValueOnce(new APIError('allowed_origins no longer has this page', 409, { reason: 'origin_not_allowed' }))
    press('Save only')
    fireEvent.click(await screen.findByRole('button', { name: `Allow ${window.location.origin}` }))
    await showFile()
    expect(area().value).toContain(`allowed_origins: [https://other.example, ${window.location.origin}]`)
  })

  it('writes down the built-in agents with the first one that is added', async () => {
    api.get.mockResolvedValue(fileOf({ text: '' }))
    await open()
    type('Name of a new agent', 'Bad Name')
    expect(screen.getByRole('button', { name: 'Add agent' })).toBeDisabled()
    type('Name of a new agent', 'work')
    press('Add agent')
    await showFile()
    expect(area()).toHaveValue('agents:\n  claude:\n    harness: claude\n  codex:\n    harness: codex\n  work:\n    harness: claude\n')
  })

  it('puts only the place of a secret in the file, once there is one', async () => {
    await open()
    press(/^work/)
    type('Provider key', 'env')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
    type(/The name of the variable/, 'MY_KEY')
    await showFile()
    expect(area().value).toContain('    api_key:\n      env: MY_KEY\n')
  })

  it('cannot discard what is being saved', async () => {
    let done = (_: ConfigFile) => {}
    api.save.mockReturnValue(new Promise<ConfigFile>((resolve) => (done = resolve)))
    await open()
    pick('Permission mode', 'Bypass permissions')
    press('Save only')
    await waitFor(() => expect(api.save).toHaveBeenCalled())
    expect(screen.getByRole('button', { name: 'Discard' })).toBeDisabled()
    await act(async () => done(fileOf({ text: TEXT.replace('ask', 'yolo') })))
    expect(screen.queryByRole('button', { name: 'Discard' })).toBeNull()
  })

  it('forgets the chosen place of a secret when the file says another', async () => {
    const withKey = TEXT.replace('harness: claude\n', 'harness: claude\n    api_key: { env: OLD }\n')
    api.get.mockResolvedValue(fileOf({ text: withKey }))
    await open()
    press(/^work/)
    type('Provider key', 'file')
    type('The path of the file', '~/key')
    press('Discard')
    await showFile()
    await go('Agents')
    if (!screen.queryByLabelText('Provider key')) press(/^work/)
    expect(screen.getByLabelText('Provider key')).toHaveValue('env')
    expect(screen.getByLabelText(/The name of the variable/)).toHaveValue('OLD')
    // Chosen only, without a change of the text of its own.
    type('Provider key', 'command')
    pick('Permission mode', 'Bypass permissions')
    press('Discard')
    if (!screen.queryByLabelText('Provider key')) press(/^work/)
    expect(screen.getByLabelText('Provider key')).toHaveValue('env')
    // Changed in the text itself.
    type(/The name of the variable/, 'NEW')
    await showFile()
    fireEvent.change(area(), { target: { value: withKey.replace('env: OLD', 'file: ~/other') } })
    await go('Agents')
    expect(screen.getByLabelText('Provider key')).toHaveValue('file')
    expect(screen.getByLabelText('The path of the file')).toHaveValue('~/other')
  })

  it('changes the order of a list', async () => {
    await open('general')
    press('Move ticket up')
    press('Leave out folder')
    await showFile()
    expect(area().value).toContain('group_by: [ticket, epic]\n')
  })
})

describe('SettingsPage: sections', () => {
  const marked = () => within(screen.getByRole('navigation', { name: 'Settings' })).getAllByRole('link').map((one) => one.getAttribute('aria-label')).filter((label) => label?.includes(','))

  it('has an address for each section, and General for none', async () => {
    const router = await open('network')
    expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('Network')
    expect(link('Network')).toHaveAttribute('aria-current', 'page')
    expect(screen.getByLabelText('Other addresses')).toBeVisible()
    expect(screen.getByLabelText('Permission mode')).not.toBeVisible()
    await go('Notifications')
    expect(router.state.location.pathname).toBe('/settings/notifications')
    await act(() => router.navigate({ to: '/settings' }))
    expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('General')
    // Asking the agents starts them: only their section does.
    expect(api.agents).not.toHaveBeenCalled()
  })

  it('keeps changes between sections, marks where they are, and saves them in one go', async () => {
    api.save.mockResolvedValue(fileOf({ revision: 'r2' }))
    await open()
    pick('Permission mode', 'Bypass permissions')
    type('Name of a new agent', 'half')
    await go('Notifications')
    flip('Web push')
    expect(marked()).toEqual(['Agents, Edited', 'Notifications, Edited'])
    expect(screen.getByRole('status')).toHaveTextContent('in Agents, Notifications')
    await go('Agents')
    expect(within(screen.getByLabelText('Permission mode')).getByLabelText('Bypass permissions')).toBeChecked()
    expect(screen.getByLabelText('Name of a new agent')).toHaveValue('half')
    press('Save only')
    await waitFor(() => expect(api.save).toHaveBeenCalledWith(TEXT.replace('ask', 'yolo') + 'alerts:\n  phone: true\n', 'r1'))
  })

  it('marks the file for what no form shows', async () => {
    await open('file')
    fireEvent.change(area(), { target: { value: TEXT + '# more\n' } })
    expect(marked()).toEqual(['Config file, Edited'])
    press('Discard')
    expect(marked()).toEqual([])
  })

  it('leads from a problem to its section, and marks that', async () => {
    api.validate.mockResolvedValue(checkOf({ valid: false, settings: null, problems: [{ line: 7, path: 'allowed_origins', reason: 'no scheme' }, { line: 8, path: 'colour', reason: 'unknown key' }] }))
    const router = await open()
    pick('Permission mode', 'Bypass permissions')
    const alert = await screen.findByRole('alert')
    expect(marked()).toEqual(['Agents, Edited', 'Network, Error', 'Config file, Error'])
    fireEvent.click(within(alert).getByRole('link', { name: 'Go to Network' }))
    await waitFor(() => expect(router.state.location.href).toBe('/settings/network#allowed_origins'))
    expect(screen.getByLabelText('Other addresses')).toBeVisible()
  })

  it('asks before it is left with changes, but not between sections', async () => {
    const router = await open()
    pick('Permission mode', 'Bypass permissions')
    await go('Projects')
    expect(screen.queryByRole('dialog')).toBeNull()
    act(() => void router.navigate({ to: '/' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Stay' }))
    expect(router.state.location.pathname).toBe('/settings/projects')
    act(() => void router.navigate({ to: '/' }))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Leave' }))
    expect(await screen.findByText('elsewhere')).toBeInTheDocument()
  })

  it('shows hook setup under Agents and marks that section when hooks need attention', async () => {
    api.hooks.mockResolvedValue([{ harness: 'claude', path: '/h/s.json', state: 'missing', plan: ['run it'] }])
    await open('general')
    await waitFor(() => expect(marked()).toEqual(['Agents, To do']))
    expect(screen.queryByRole('link', { name: /^Hooks/ })).not.toBeInTheDocument()
    await go('Agents')
    const hooks = screen.getByRole('region', { name: 'Agent hooks' })
    expect(within(hooks).getByRole('button', { name: 'Install hooks' })).toBeVisible()
  })

  describe('with the agents’ own files', () => {
    const own = {
      harness: 'claude', path: '/h/s.json', values: {}, by_hand: {}, notes: [], models: [], mcp: [], mcp_path: '',
      instructions: { path: '/h/CLAUDE.md', exists: true, text: 'old', revision: 'i1' },
    }
    const plan = { id: 'p1', files: [{ harness: 'claude', path: '/h/CLAUDE.md', lines: ['new text'] }] }
    async function changeBoth() {
      api.agents.mockResolvedValue({ agents: [own], fields: [] })
      api.preview.mockResolvedValue(plan)
      api.validate.mockResolvedValue(checkOf({ settings: settingsWith({ permissions: 'yolo' }) }))
      api.save.mockResolvedValue(fileOf())
      await open()
      fireEvent.click(await screen.findByRole('button', { name: 'Claude Code' }))
      fireEvent.change(await screen.findByRole('textbox', { name: 'Instructions of Claude Code' }), { target: { value: 'new' } })
      pick('Permission mode', 'Bypass permissions')
      await go('General')
      press('Save only')
      fireEvent.click(within(await screen.findByRole('dialog', { name: 'Save what may run?' })).getByRole('button', { name: 'Continue' }))
      const dialog = await screen.findByRole('dialog', { name: 'Save these changes?' })
      expect(api.save).not.toHaveBeenCalled()
      expect(api.saveAgents).not.toHaveBeenCalled()
      fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    }

    it('saves both, after all questions', async () => {
      api.saveAgents.mockResolvedValue({ agents: [{ ...own, instructions: { ...own.instructions, text: 'new' } }], fields: [] })
      await changeBoth()
      await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1))
      expect(api.saveAgents).toHaveBeenCalledWith({ claude: { instructions: { text: 'new', revision: 'i1' } } }, 'p1')
    })

    it('goes to them when they cannot be saved, and leaves the config file for later', async () => {
      api.saveAgents.mockRejectedValue(new Error('no room'))
      await changeBoth()
      expect(await screen.findByText('no room')).toBeVisible()
      expect(screen.getByRole('heading', { level: 2 })).toHaveTextContent('Agents')
      expect(api.save).not.toHaveBeenCalled()
      expect(marked()).toEqual(['Agents, Error'])
    })
  })
})

describe('SettingsPage: what a choice decides', () => {
  const MORE: ConfigField[] = [
    { path: 'projects', type: 'group', description: 'Where you work.' },
    { path: 'projects.*.folder', type: 'text', description: 'The folder.' },
    { path: 'projects.*.tasks', type: 'group', description: 'Tickets.' },
    { path: 'projects.*.tasks.mode', type: 'choice', choices: ['off', 'jira'], default: 'off', description: 'From where.' },
    { path: 'projects.*.tasks.site', type: 'text', default: '', description: 'The site.' },
    { path: 'projects.*.tasks.token', type: 'secret', description: 'The token.' },
    { path: 'alerts.hide_titles', type: 'flag', default: true, description: 'Names.' },
    { path: 'alerts.ntfy', type: 'group', description: 'ntfy.' },
    { path: 'alerts.ntfy.enabled', type: 'flag', default: false, description: 'On.' },
    { path: 'alerts.ntfy.server', type: 'text', default: 'https://ntfy.sh', description: 'Server.' },
    { path: 'alerts.ntfy.topic', type: 'text', default: '', description: 'Topic.' },
    { path: 'alerts.ntfy.priority.limit', type: 'choice', choices: ['min', 'low', 'default', 'high'], default: 'high', description: 'Limit.' },
    { path: 'public_url', type: 'text', default: '', description: 'Links.' },
    { path: 'ticket_pattern', type: 'pattern', default: '[A-Z]+-[0-9]+', description: 'Keys.' },
    { path: 'recovery.default', type: 'choice', choices: ['resume', 'continue', 'ask', 'off'], default: 'resume', description: 'Reboot.' },
    { path: 'recovery.prompt', type: 'text', default: 'Go on.', description: 'Told.' },
    { path: 'recovery.helpers', type: 'choice', choices: ['with_parent', 'resume'], default: 'with_parent', description: 'Helpers.' },
    { path: 'hook_folders', type: 'folders', default: [], description: 'Folders.' },
    { path: 'listen', type: 'text', default: '127.0.0.1:7171', description: 'Where.' },
  ]
  const fields = [...FIELDS, ...MORE]
  const at = (section: string) => within(document.querySelector<HTMLElement>(`[data-section="${section}"]`)!)
  const start = (text: string, section: string, more: Partial<ConfigFile> = {}) => {
    api.get.mockResolvedValue(fileOf({ text, fields, ...more }))
    return open(section)
  }

  it('shows the settings of Jira and the ticket buttons only while tickets come from it, and drops nothing', async () => {
    const text = 'projects:\n  AB:\n    folder: /w/ab\n    tasks:\n      mode: jira\n      site: https://a.example\n  CD:\n    folder: /w/cd\nactions:\n  fix:\n    label: Fix\n'
    await start(text, 'projects')
    fireEvent.click(screen.getByRole('button', { name: /^CD/ }))
    // The choice of one project says nothing about another.
    expect(screen.getByLabelText('Tickets from')).toBeInTheDocument()
    expect(screen.queryByLabelText('Jira site')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /^CD/ }))
    fireEvent.click(screen.getByRole('button', { name: /^AB/ }))
    expect(screen.getByLabelText('Jira site')).toHaveValue('https://a.example')
    expect(screen.getByRole('region', { name: 'Ticket buttons' })).toBeInTheDocument()
    pick('Tickets from', 'Off')
    expect(screen.queryByLabelText('Jira site')).toBeNull()
    expect(screen.queryByRole('region', { name: 'Ticket buttons' })).toBeNull()
    expect(at('projects').getByText(/kept in the config file: Jira site\./)).toBeInTheDocument()
    expect(at('projects').getByText(/kept in the config file: Actions\./)).toBeInTheDocument()
    pick('Tickets from', 'Jira')
    expect(screen.getByLabelText('Jira site')).toHaveValue('https://a.example')
    await showFile()
    expect(area()).toHaveValue(text)
  })

  it('shows what is hidden once it is wrong, since it would block the save', async () => {
    const problems = [{ line: 4, path: 'projects.AB.tasks.token', reason: 'needs env, file or command' }]
    await start('projects:\n  AB:\n    folder: /w/ab\n    tasks: { token: { env: A, file: b } }\n', 'network', { valid: false, settings: null, problems })
    fireEvent.click(within(screen.getByRole('alert')).getByRole('link', { name: 'Go to Projects' }))
    await screen.findByRole('heading', { level: 2, name: 'Projects' })
    expect(screen.getByLabelText('Jira token')).toBeVisible()
    expect(screen.getByText(/not in use as things are chosen, but it has to be right/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Jira site')).toBeNull()
  })

  it('shows ntfy’s settings only while it is on, and starts it with a random topic', async () => {
    await start('', 'notifications')
    for (const label of ['Server', 'Topic', 'Priority: usage limit', 'Address in links', 'Hide details in pop-ups']) expect(screen.queryByLabelText(label)).toBeNull()
    flip('Alerts through ntfy')
    for (const label of ['Server', 'Priority: usage limit', 'Address in links']) expect(screen.getByLabelText(label)).toBeInTheDocument()
    expect(screen.getByLabelText<HTMLInputElement>('Topic').value).toMatch(/^sessionbay-/)
    flip('Alerts through ntfy')
    expect(at('notifications').getByText(/kept in the config file: Topic\./)).toBeInTheDocument()
    flip('Web push')
    expect(screen.getByLabelText('Hide details in pop-ups')).toBeInTheDocument()
  })

  it('has the terminal’s settings in a card of their own, under General', async () => {
    const terminal: ConfigField[] = [
      { path: 'terminal', type: 'group', description: 'Terminals.' },
      { path: 'terminal.view', type: 'choice', choices: ['own', 'tmux'], default: 'own', description: 'Which view.' },
      { path: 'terminal.history_limit', type: 'number', default: 50000, description: 'For new sessions.' },
      { path: 'terminal.agent_screen', type: 'choice', choices: ['normal', 'agent'], default: 'normal', description: 'Which screen.' },
    ]
    await start('', 'general', { fields: [...fields, ...terminal] })
    const card = within(screen.getByRole('region', { name: 'Terminal' }))
    expect(card.getByText('SessionBay’s own')).toBeInTheDocument()
    expect(card.getByText('Agent’s choice')).toBeInTheDocument()
    expect(card.getByLabelText('Lines of history')).toHaveAttribute('placeholder', '50000')
    type('Lines of history', '80000')
    await showFile()
    expect(area()).toHaveValue('terminal:\n  history_limit: 80000\n')
  })

  it('takes a number of minutes, and writes it as a number', async () => {
    const seen: ConfigField[] = [{ path: 'alerts.seen_within_minutes', type: 'number', default: 5, description: 'Minutes without input.' }]
    await start('alerts:\n  seen_within_minutes: 3\n', 'notifications', { fields: [...fields, ...seen] })
    const box = screen.getByLabelText('Seen needs input within (minutes)')
    expect(box).toHaveValue(3)
    expect(box).toHaveAttribute('inputmode', 'numeric')
    type('Seen needs input within (minutes)', '0')
    await showFile()
    expect(area().value).toBe('alerts:\n  seen_within_minutes: 0\n')
  })

  it('keeps the Codex update check under Agents and writes the same config key', async () => {
    const updates: ConfigField[] = [
      { path: 'updates', type: 'group', description: 'New releases.' },
      { path: 'updates.check', type: 'flag', default: true, description: 'Check for SessionBay releases.' },
      { path: 'updates.codex', type: 'flag', default: false, description: 'Update Codex yourself with codex update.' },
    ]
    await start('', 'general', { fields: [...fields, ...updates] })
    expect(at('general').queryByLabelText('Codex update check')).toBeNull()
    expect(at('general').getByLabelText('Look for new releases')).toBeChecked()
    await go('Agents')
    const codex = within(screen.getByRole('region', { name: 'Codex' }))
    expect(codex.getByLabelText('Codex update check')).not.toBeChecked()
    flip('Codex update check')
    expect(link('Agents, Edited')).toBeInTheDocument()
    expect(link('General')).toBeInTheDocument()
    await showFile()
    expect(area().value).toContain('codex: true')
  })

  it('asks for the ticket pattern where it groups', async () => {
    await start('group_by: [folder]\n', 'general')
    expect(screen.queryByLabelText('Ticket pattern')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Ticket' }))
    expect(screen.getByLabelText('Ticket pattern')).toBeInTheDocument()
  })

  it.each([['builtin', true], ['jira', false]])('leads to the settings of the boards with %s: %s', async (mode, isThere) => {
    shell.healthz = { alerts: { push: false }, tasks: 'on' }
    await start(`projects:\n  AB: { folder: /w, tasks: { mode: ${mode} } }\n`, 'projects')
    expect(screen.queryByRole('link', { name: 'Board settings' }) !== null).toBe(isThere)
    shell.healthz = null
  })

  it('asks for it where a project has tickets', async () => {
    await start('group_by: [folder]\nprojects:\n  AB: { folder: /w, tasks: { mode: jira } }\n', 'general')
    expect(screen.getByLabelText('Ticket pattern')).toBeInTheDocument()
  })

  it.each([['fixed', () => type('Address to listen at', '10.0.0.5')], ['cleared', () => press('Take it out of the file')]])('lets a wrong address be %s while the command line sets another', async (how, act) => {
    api.setup.mockResolvedValue({ pending: false, agents: [], listen: { address: '127.0.0.1:7171', by: '--addr', waits_for: '', network: [] } })
    api.validate.mockResolvedValue(checkOf())
    await start('listen: nowhere\n', 'network', { valid: false, settings: null, problems: [{ line: 1, path: 'listen', reason: 'needs an IP address and a port' }] })
    expect(await screen.findByText('--addr')).toBeInTheDocument()
    if (how === 'fixed') type('Port', '7171')
    act()
    // It stays while it is typed, also once it is right.
    if (how === 'fixed') expect(screen.getByLabelText('Address to listen at')).toHaveValue('10.0.0.5')
    await showFile()
    expect(area().value.trim()).toBe(how === 'fixed' ? 'listen: "10.0.0.5:7171"' : '')
  })

  it('says that an address is waited for', async () => {
    api.setup.mockResolvedValue({ pending: false, agents: [], listen: { address: '10.8.0.20:7171', by: '', waits_for: '10.8.0.20:7171', network: [] } })
    await start('listen: 10.8.0.20:7171\n', 'network')
    expect(await screen.findByText(/SessionBay waits for/)).toHaveTextContent('10.8.0.20:7171, an address that this machine does not have now (a VPN that is not up?), and will answer there once the address is there. Until then it is reached directly only from this machine, and from elsewhere through the remote access')
  })

  it('adds, shows and removes the further folders of a project', async () => {
    fields.push({ path: 'projects.*.folders', type: 'folders', description: 'More.' })
    const text = 'projects:\n  AB:\n    folder: /w/ab # main\n'
    await start(text, 'projects')
    press(/^AB/)
    expect(screen.getByRole('group', { name: 'More folders' })).toBeInTheDocument()
    press('Add a folder')
    type('Folder 2 of AB', '/w/api')
    press('Add a folder')
    type('Folder 3 of AB', '/w/ab')
    expect(screen.getByText('This is in the list already.')).toBeInTheDocument()
    type('Folder 3 of AB', '/w/lib')
    press(/^AB/)
    expect(screen.getByRole('button', { name: /^AB/ })).toHaveTextContent('/w/ab and 2 more')
    press(/^AB/)
    await showFile()
    expect(area().value).toBe(`${text}    folders: [/w/api, /w/lib]\n`)
    await go('Projects')
    press('Remove /w/api')
    press('Remove /w/lib')
    await showFile()
    expect(area().value).toBe(text)
    fields.pop()
  })

  it('always asks about helpers, and about folders only with hooks', async () => {
    await start('hook_folders: [~/x]\n', 'general')
    expect(screen.getByLabelText('Helpers after a reboot')).toBeInTheDocument()
    // An action or a session can have a choice of its own.
    type('After a reboot', 'off')
    expect(screen.getByLabelText('Helpers after a reboot')).toBeInTheDocument()
    expect(screen.queryByLabelText('Folders outside the app')).toBeNull()
    expect(at('agents').getByText(/kept in the config file: Folders outside the app/)).toBeInTheDocument()
  })

  it('offers the prompt only where a session is told to go on, and resets it', async () => {
    const box = () => screen.queryByLabelText('Prompt to go on with')
    await start('', 'general')
    expect(box()).toBeNull()
    type('After a reboot', 'continue')
    expect(box()).toHaveValue('Go on.')
    expect(screen.getByRole('button', { name: 'Reset to default' })).toBeDisabled()
    type('Prompt to go on with', '')
    expect(box()).toHaveValue('')
    type('Prompt to go on with', 'Run\nthe\u0007 tests')
    expect(box()).toHaveValue('Run the tests')
    press('Reset to default')
    expect(box()).toHaveValue('Go on.')
  })

  it('offers the prompt where one kind of ticket goes on', async () => {
    await start('actions:\n  fix:\n    after_reboot: continue\n', 'general')
    expect(screen.getByLabelText('Prompt to go on with')).toBeInTheDocument()
  })

  it('asks for an address only where one is chosen, and keeps the box while it is typed', async () => {
    await start('', 'network')
    expect(screen.queryByLabelText('Address to listen at')).toBeNull()
    fireEvent.click(await screen.findByRole('radio', { name: /One address/ }))
    await waitFor(() => expect(screen.getByLabelText('Address to listen at')).toHaveValue('192.0.2.7'))
    for (const text of ['127.0.0.1', '0.0.0.0', '', '10.0.0.5']) {
      type('Address to listen at', text)
      expect(screen.getByLabelText('Address to listen at')).toHaveValue(text)
    }
    fireEvent.click(screen.getByRole('radio', { name: /Only this machine/ }))
    expect(screen.queryByLabelText('Address to listen at')).toBeNull()
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })
})

describe('SettingsPage: restart', () => {
  const needed = (more: Partial<ConfigFile> = {}) => fileOf({ changed: ['shell'], restart: { needed: true, available: true, look: 'look at the daemon' }, ...more })

  it('restarts, waits for the new daemon and says so', async () => {
    api.get.mockResolvedValueOnce(needed())
    await open()
    expect(screen.getByText(/not applied yet/)).toBeInTheDocument()
    vi.useFakeTimers()
    try {
      // The restart cuts the answer off, then nobody answers, then the old daemon does once more.
      api.apply.mockRejectedValue(new TypeError('Failed to fetch'))
      api.get.mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValueOnce(needed()).mockResolvedValue(fileOf({ started_at: 't2' }))
      press('Apply')
      await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(document.querySelector('[data-restarting]')).not.toBeNull()
      expect(api.toast).not.toHaveBeenCalled()
      await act(() => vi.advanceTimersByTimeAsync(1100))
      expect(document.querySelector('[data-restarting]')).toBeNull()
      expect(api.toast).toHaveBeenCalledWith({ title: 'The new settings are in force' })
    } finally {
      vi.useRealTimers()
    }
  })

  it('saves and applies in one go, and takes the new palette without a reload', async () => {
    api.save.mockResolvedValue(needed({ changed: ['theme'], revision: 'r2' }))
    api.apply.mockResolvedValue({ restarting: true, started_at: 't1' })
    await open()
    pick('Permission mode', 'Bypass permissions')
    api.get.mockResolvedValue(fileOf({ started_at: 't2', settings: settingsWith({ theme: { palette: 'iris' } }) }))
    vi.useFakeTimers()
    try {
      press('Save and apply')
      await act(() => vi.advanceTimersByTimeAsync(1100))
      expect(api.apply).toHaveBeenCalledTimes(1)
      expect(document.documentElement.dataset.palette).toBe('iris')
      expect(screen.queryByText(/not applied yet/)).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it('does not restart after Save only, and keeps a bar with Apply', async () => {
    api.save.mockResolvedValue(needed({ revision: 'r2' }))
    await open()
    pick('Permission mode', 'Bypass permissions')
    press('Save only')
    expect(await screen.findByRole('button', { name: 'Apply' })).toBeInTheDocument()
    expect(screen.getByText(/not applied yet/)).toBeInTheDocument()
    expect(api.apply).not.toHaveBeenCalled()
  })

  it('says it when the daemon does not come back', async () => {
    api.get.mockResolvedValueOnce(needed()).mockRejectedValue(new TypeError('Failed to fetch'))
    api.apply.mockResolvedValue({ restarting: true, started_at: 't1' })
    await open()
    vi.useFakeTimers()
    try {
      press('Apply')
      await act(() => vi.advanceTimersByTimeAsync(92_000))
      expect(screen.getByText(/has not come back/)).toBeInTheDocument()
      expect(screen.getByText('look at the daemon')).toBeInTheDocument()
      vi.useRealTimers()
      api.save.mockResolvedValue(fileOf({ revision: 'r2' }))
      pick('Permission mode', 'Bypass permissions')
      press('Save only')
      await waitFor(() => expect(api.toast).toHaveBeenCalled())
      expect(screen.queryByText(/has not come back/)).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it('tells how to restart where it cannot, and why a restart was refused', async () => {
    api.get.mockResolvedValue(needed({ restart: { needed: true, available: false, how: 'end sessionbay serve and start it again' } }))
    renderSettings()
    expect(await screen.findByText(/end sessionbay serve and start it again/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Apply' })).toBeNull()
  })

  it('shows why a restart was refused', async () => {
    api.get.mockResolvedValue(needed())
    api.apply.mockRejectedValue(new APIError('the daemon does not run as a service', 409, { reason: 'no_service' }))
    await open()
    press('Apply')
    expect(await screen.findByText(/does not run as a service/)).toBeInTheDocument()
    expect(document.querySelector('[data-restarting]')).toBeNull()
  })
})

describe('Remote access', () => {
  it('is a section of its own, which reads the devices when it shows', async () => {
    await open('general')
    expect(api.logins).not.toHaveBeenCalled()
    await go('Remote access')
    expect(await screen.findByRole('list', { name: 'Devices' })).toBeInTheDocument()
    expect(api.logins).toHaveBeenCalled()
  })
})
