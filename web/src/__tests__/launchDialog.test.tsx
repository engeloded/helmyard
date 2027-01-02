import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import { APIError, type Agents } from '../api/types'
import { groupOf, offeredOf, settingsOf, snapshotOf } from './homeWorld'
import { calls, make, renderHome, resetWorld, world } from './homeHarness'
import { projectChoice } from '../hooks/useServerFilter'

const there = vi.hoisted(() => ({ servers: [] as unknown[], agents: vi.fn(), folders: vi.fn() }))
vi.mock('../api/client', async () => {
  const { world } = await import('./homeWorld')
  const { calls } = await import('./homeWorld')
  return {
    listRecovery: () => Promise.resolve([]),
    getHome: () => Promise.resolve(world.home),
    getHistory: () => Promise.resolve({ items: [], page: 1, limit: 6, total: 0 }),
    getFolderChoices: (server = '') => (server ? Promise.resolve([{ path: '/there/code' }]) : world.choices()),
    getAgents: (server = '') => (server ? there.agents(server) : Promise.resolve(world.agents)),
    getFolders: (path: string) => there.folders(path),
    getPlaces: () => Promise.resolve([]),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    launchSession: (request: unknown, server = '') => calls.launch(request, ...(server ? [server] : [])),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return {
    useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast, error: null, loading: false, servers: there.servers, selfName: 'laptop' }),
  }
})

beforeEach(() => {
  resetWorld()
  there.servers = []
  there.agents.mockReset()
  Object.values(calls).forEach((call) => call.mockReset())
  world.agents = {
    default: 'work',
    permission_mode: 'ask',
    items: [
      { name: 'free', harness: 'codex', models: [] },
      { name: 'work', harness: 'claude', models: ['opus', 'sonnet'] },
    ],
  }
})

async function open() {
  const view = renderHome()
  fireEvent.click(await screen.findByRole('button', { name: 'Start a session' }))
  const dialog = await screen.findByRole('dialog')
  await waitFor(() => expect(within(dialog).getByLabelText('Agent')).toHaveValue('work'))
  return { ...view, dialog, field: (name: string) => within(dialog).getByLabelText(name) }
}

describe('LaunchDialog', () => {
  it('starts in the folder of the project that the list shows', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }] })
    projectChoice.set('site')
    const { field } = await open()
    expect(field('Folder')).toHaveValue('/w/site')
    projectChoice.set('*')
  })

  it('starts outside every project when the list shows those of none', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }] })
    world.choices = known(['/w/shop', '/w/site', '/w/shop/api', '/w/shopping', '/home/u'])
    projectChoice.set('')
    const { field } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/w/shopping'))
    projectChoice.set('*')
  })

  it('counts every folder of a project when the list shows those of none', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop', folders: ['/w/api'] }, { name: 'site', folder: '/w/site' }] })
    world.choices = () => Promise.resolve([{ path: '/w/api/x' }, { path: '/elsewhere', project: 'shop' }, { path: '/free' }])
    projectChoice.set('')
    const { field } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/free'))
    projectChoice.set('*')
  })

  it('lists an agent that cannot be used, with why, and says it when that is the default', async () => {
    world.agents = {
      default: 'work',
      default_missing: 'mine',
      permission_mode: 'ask',
      items: world.agents!.items,
      unavailable: [{ name: 'mine', harness: 'claude', reason: 'mine was not found' }],
    }
    const { field, dialog } = await open()
    expect(within(field('Agent')).getByRole('option', { name: 'mine (unavailable)' })).toBeDisabled()
    expect(dialog).toHaveTextContent('mine: mine was not found')
    expect(dialog).toHaveTextContent('The default agent is mine, which cannot be used now. work is chosen instead.')
  })

  it('starts from the configuration: default agent first, its first model, ask, the default folder', async () => {
    const { field, dialog } = await open()
    expect(within(field('Agent')).getAllByRole('option').map((o) => o.textContent)).toEqual(['work', 'free'])
    expect(field('Model')).toHaveDisplayValue('The agent’s own (opus)')
    expect(field('Permission mode')).toHaveValue('ask')
    await waitFor(() => expect(field('Folder')).toHaveValue('/home/u'))
    expect(dialog.querySelector('datalist')).toBeNull()
  })

  it('goes to the new session without a note, which would cover its head and show the attach command', async () => {
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
    const { dialog } = await open()
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled())
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(world.toast).not.toHaveBeenCalled()
  })

  const known = (paths: string[]) => () => Promise.resolve(paths.map((path) => ({ path })))
  const rows = (dialog: HTMLElement) => within(dialog).getAllByRole('option').filter((one) => one.closest('[role="listbox"]')).map((one) => one.getAttribute('title') ?? one.textContent)

  it('preselects the first known folder and lists all of them, whatever the folder is', async () => {
    world.choices = known(['/w/app', '/past/work'])
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
    const { field, dialog } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/w/app'))
    fireEvent.click(field('Folder'))
    expect(rows(dialog)).toEqual(['/w/app', '/past/work', 'Browse folders…'])
    fireEvent.keyDown(field('Folder'), { key: 'ArrowDown' })
    fireEvent.keyDown(field('Folder'), { key: 'ArrowDown' })
    // The form around it would launch with a key that is not stopped.
    expect(fireEvent.keyDown(field('Folder'), { key: 'Enter' })).toBe(false)
    expect(field('Folder')).toHaveValue('/past/work')
    expect(field('Folder')).toHaveAttribute('aria-expanded', 'false')
    expect(calls.launch).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(calls.launch).toHaveBeenCalledWith(expect.objectContaining({ cwd: '/past/work' })))
  })

  it('does not preselect the folder of the chosen project when it is gone', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }] })
    world.choices = known(['/w/shop', '/past/work'])
    projectChoice.set('site')
    const { field } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/w/shop'))
    projectChoice.set('*')
  })

  it('searches by a word without taking it for the folder, and Escape closes only the list', async () => {
    world.choices = () =>
      Promise.resolve([
        { path: '/w/app', project: 'shop', last_used: '2026-01-02T00:00:00Z' },
        { path: '/w/docs', worktree: true, last_used: '2026-01-01T00:00:00Z' },
      ])
    const { field, dialog } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/w/app'))
    expect(dialog).toHaveTextContent('Project: shop')
    fireEvent.change(field('Folder'), { target: { value: 'doc' } })
    expect(rows(dialog)).toEqual(['/w/docs', 'Browse folders…'])
    expect(dialog).toHaveTextContent('worktree')
    fireEvent.keyDown(field('Folder'), { key: 'Escape' })
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(field('Folder')).toHaveAttribute('aria-expanded', 'false')
    expect(field('Folder')).toHaveValue('/w/app')
    fireEvent.change(field('Folder'), { target: { value: 'shop' } })
    fireEvent.blur(field('Folder'))
    expect(field('Folder')).toHaveValue('/w/app')
  })

  it('completes a typed path with Tab, one level at a time', async () => {
    there.folders.mockImplementation(async (path: string) => ({
      path: path === '~/' ? '/home/u' : '/home/u/code',
      folders: path === '~/' ? [{ name: 'code' }, { name: 'music' }] : [{ name: 'app' }],
      truncated: false,
    }))
    const { field, dialog } = await open()
    fireEvent.change(field('Folder'), { target: { value: '~/co' } })
    await waitFor(() => expect(rows(dialog)).toEqual(['/home/u/code', 'Browse folders…']))
    fireEvent.keyDown(field('Folder'), { key: 'Tab' })
    expect(field('Folder')).toHaveValue('~/code/')
    await waitFor(() => expect(rows(dialog)).toEqual(['/home/u/code/app', 'Browse folders…']))
    // Nothing is marked after a slash: Enter keeps the path as it is.
    fireEvent.keyDown(field('Folder'), { key: 'Enter' })
    expect(field('Folder')).toHaveValue('~/code/')
    fireEvent.change(field('Folder'), { target: { value: '~/code/a' } })
    await waitFor(() => expect(rows(dialog)).toHaveLength(2))
    fireEvent.keyDown(field('Folder'), { key: 'Enter' })
    expect(field('Folder')).toHaveValue('/home/u/code/app')
  })

  it('drops the reason of a failed start once something is changed', async () => {
    calls.launch.mockRejectedValue(new APIError('there is no folder /nope', 400))
    const { field, dialog } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/home/u'))
    const launch = within(dialog).getByRole('button', { name: 'Launch' })
    fireEvent.click(launch)
    const why = await within(dialog).findByText('Launch failed: there is no folder /nope')
    // Beside the buttons, which stay in sight.
    expect(why.closest('[data-launch-bar]')).toContainElement(launch)
    fireEvent.change(field('Folder'), { target: { value: '/work' } })
    expect(within(dialog).queryByText(/Launch failed/)).toBeNull()
  })

  it('takes the home folder where the known ones cannot be read', async () => {
    world.choices = () => Promise.reject(new Error('no'))
    const { field } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/home/u'))
  })

  it('preselects no folder that does not answer', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }] })
    world.choices = () => Promise.resolve([{ path: '/w/shop', unanswered: true }, { path: '/past/work' }])
    projectChoice.set('shop')
    const { field } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/past/work'))
    projectChoice.set('*')
  })

  it('takes the folder of the chosen project when the known ones are late, and keeps it when they come', async () => {
    world.snapshot = snapshotOf([], { projects: [{ name: 'shop', folder: '/w/shop' }, { name: 'site', folder: '/w/site' }] })
    let come = (_: { path: string }[]) => {}
    world.choices = () => new Promise((resolve) => (come = resolve))
    projectChoice.set('shop')
    const { field, dialog } = await open()
    await waitFor(() => expect(field('Folder')).toHaveValue('/w/shop'), { timeout: 3000 })
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled()
    fireEvent.click(field('Folder'))
    come([{ path: '/past/work' }])
    await within(dialog).findByTitle('/past/work')
    expect(field('Folder')).toHaveValue('/w/shop')
    projectChoice.set('*')
  })

  it('does not launch before the folder is known', async () => {
    world.choices = () => new Promise(() => {})
    const { dialog } = await open()
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeDisabled()
  })

  const optionsOf = (select: HTMLElement) => within(select).getAllByRole('option').map((option) => option.textContent)

  it('offers the models of the chosen agent, its own first, and another by name', async () => {
    world.agentConfig = { agents: [settingsOf('claude', 'fable'), settingsOf('codex', 'luna')], fields: [] }
    const asked: string[] = []
    world.modelsOf = (agent) => {
      asked.push(agent)
      return Promise.resolve(agent === 'work' ? offeredOf('default', 'sonnet') : offeredOf('default', 'sol', 'luna'))
    }
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
    const { field, dialog } = await open()
    // Those of the configuration are all that the daemon takes. The agent knows their names.
    await waitFor(() => expect(optionsOf(field('Model'))).toEqual(['The agent’s own (opus)', 'opus', 'SONNET 5']))
    expect(asked).toEqual(['work'])
    fireEvent.change(field('Model'), { target: { value: 'sonnet' } })
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    await waitFor(() => expect(optionsOf(field('Model'))).toEqual(['The agent’s own (LUNA 5)', 'SOL 5', 'LUNA 5', 'Another model…']))
    expect(asked).toEqual(['work', 'free'])
    expect(field('Model')).toHaveValue('')
    const pick = (label: string) => fireEvent.change(field('Model'), { target: { value: within(field('Model')).getByRole<HTMLOptionElement>('option', { name: label }).value } })
    pick('Another model…')
    fireEvent.change(field('Model, full name'), { target: { value: 'my-own' } })
    expect(field('Model')).toHaveDisplayValue('Another model…')
    fireEvent.change(field('Agent'), { target: { value: 'work' } })
    expect(field('Model')).toHaveValue('')
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    expect(field('Model')).toHaveValue('')
    pick('Another model…')
    fireEvent.change(field('Model, full name'), { target: { value: 'my-own' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(calls.launch).toHaveBeenCalledWith(expect.objectContaining({ agent: 'free', model: 'my-own' })))
  })

  it('offers the efforts of the chosen model, and keeps one that the next model has too', async () => {
    world.modelsOf = () => Promise.resolve([{ id: 'default', name: 'Default', runs: 'Sol', efforts: ['low', 'high'] }, { id: 'sol', name: 'Sol', runs: 'Sol', efforts: ['low', 'high'] }, { id: 'astra', name: 'Astra', runs: 'Astra', efforts: ['high', 'ultra'] }])
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
    const { field, dialog } = await open()
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    await waitFor(() => expect(optionsOf(field('Effort'))).toEqual(['Usual effort', 'Effort: low', 'Effort: high']))
    fireEvent.change(field('Effort'), { target: { value: 'high' } })
    fireEvent.change(field('Model'), { target: { value: 'astra' } })
    expect(optionsOf(field('Effort'))).toEqual(['Usual effort', 'Effort: high', 'Effort: ultra'])
    expect(field('Effort')).toHaveValue('high')
    fireEvent.change(field('Effort'), { target: { value: 'ultra' } })
    fireEvent.change(field('Model'), { target: { value: 'sol' } })
    expect(field('Effort')).toHaveValue('')
    fireEvent.change(field('Effort'), { target: { value: 'low' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(calls.launch).toHaveBeenCalledWith(expect.objectContaining({ agent: 'free', model: 'sol', effort: 'low' })))
  })

  it('offers what the gateway of an agent lists, and any by name', async () => {
    world.agents.items[0].other_provider = true
    world.agentConfig = { agents: [settingsOf('codex')], fields: [] }
    world.modelsOf = () => Promise.resolve([{ id: 'team/fast-1', name: 'Fast One', runs: 'Fast One' }])
    const { field } = await open()
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    await waitFor(() => expect(optionsOf(field('Model'))).toEqual(['The agent’s own', 'Fast One', 'Another model…']))
  })

  it('says when an agent did not tell its models', async () => {
    world.modelsOf = () => Promise.reject(new Error('no'))
    const { field, dialog } = await open()
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    expect(await within(dialog).findByText(/did not tell its models/)).toBeInTheDocument()
    expect(optionsOf(field('Model'))).toEqual(['The agent’s own', 'Another model…'])
  })

  it('names the model that the agent takes by itself, when its settings name none', async () => {
    world.agentConfig = { agents: [settingsOf('codex')], fields: [] }
    world.modelsOf = () => Promise.resolve(offeredOf('default', 'sol'))
    const { field } = await open()
    fireEvent.change(field('Agent'), { target: { value: 'free' } })
    await waitFor(() => expect(optionsOf(field('Model'))).toEqual(['The agent’s own (DEFAULT 5)', 'SOL 5', 'Another model…']))
  })

  it('warns about yolo', async () => {
    const { field, dialog } = await open()
    expect(within(dialog).queryByRole('alert')).toBeNull()
    fireEvent.change(field('Permission mode'), { target: { value: 'yolo' } })
    expect(within(dialog).getByRole('alert')).toHaveTextContent(/without asking/)
  })

  it('offers auto and says what it means', async () => {
    const { field, dialog } = await open()
    fireEvent.change(field('Permission mode'), { target: { value: 'auto' } })
    expect(within(dialog).getByText(/A second model checks/)).toBeInTheDocument()
    expect(within(dialog).queryByRole('alert')).toBeNull()
  })

  it('keeps what was chosen before the agents were loaded', async () => {
    const agents = world.agents
    let answer!: (agents: Agents) => void
    world.agents = new Promise<Agents>((done) => (answer = done)) as unknown as Agents
    renderHome()
    fireEvent.click(await screen.findByRole('button', { name: 'Start a session' }))
    const dialog = await screen.findByRole('dialog')
    const field = (name: string) => within(dialog).getByLabelText(name)
    expect(field('Model')).toBeDisabled()
    fireEvent.change(field('Permission mode'), { target: { value: 'accept_edits' } })
    answer({ ...agents, permission_mode: 'yolo' })
    await waitFor(() => expect(field('Agent')).toHaveValue('work'))
    expect(field('Permission mode')).toHaveValue('accept_edits')
  })

  it('launches what was chosen and opens the session', async () => {
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
    const { field, dialog, router } = await open()
    fireEvent.change(field('Folder'), { target: { value: '/w' } })
    fireEvent.change(field('Name'), { target: { value: 'mine' } })
    fireEvent.change(field('Prompt'), { target: { value: 'go' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/new'))
    expect(calls.launch).toHaveBeenCalledWith({ by_user: true, agent: 'work', permission_mode: 'ask', cwd: '/w', label: 'mine', prompt: 'go' })
  })

  it('links to the session a failed start left, and offers no retry', async () => {
    calls.launch.mockRejectedValue(new APIError('the agent did not start', 500, { session_id: 'left' }))
    const { dialog } = await open()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    expect(await within(dialog).findByRole('link', { name: 'Look at that session' })).toHaveAttribute('href', '/sessions/left')
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeDisabled()
  })

  it('allows another try when nothing was made', async () => {
    calls.launch.mockRejectedValue(new APIError('cwd is required', 400))
    const { dialog } = await open()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    expect(await within(dialog).findByText(/cwd is required/)).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled()
  })

  it('opens a shell, with nothing of an agent', async () => {
    calls.launch.mockResolvedValue({ session: make({ id: 'sh', harness: 'shell' }), attach_command: 'tmux attach' })
    const { field, dialog, router } = await open()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Shell' }))
    for (const name of ['Agent', 'Model', 'Permission mode', 'Prompt']) expect(within(dialog).queryByLabelText(name)).toBeNull()
    fireEvent.change(field('Folder'), { target: { value: '/w' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Open shell' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/sh'))
    expect(calls.launch).toHaveBeenCalledWith({ shell: true, cwd: '/w' })
  })

  it('opens a shell also while the agents cannot be loaded', async () => {
    world.agents = Promise.reject(new Error('no agents')) as unknown as Agents
    renderHome()
    fireEvent.click(await screen.findByRole('button', { name: 'Start a session' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeDisabled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Shell' }))
    expect(within(dialog).getByRole('button', { name: 'Open shell' })).toBeEnabled()
  })
})

describe('LaunchDialog with other servers', () => {
  const vm = { key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' }
  beforeEach(() => {
    there.servers = [vm, { ...vm, key: 'abcdef', name: 'old', update: 'there' }, { ...vm, key: 'bcdefg', name: 'away', state: 'offline' }]
    there.agents.mockResolvedValue({ default: 'theirs', permission_mode: 'plan', items: [{ name: 'theirs', harness: 'claude', models: ['haiku'] }] })
  })

  it('says nothing of servers without any', async () => {
    there.servers = []
    const { dialog } = await open()
    expect(within(dialog).queryByLabelText('Server')).toBeNull()
  })

  it('starts on this one unless another is chosen, and offers only those that can', async () => {
    const { field } = await open()
    expect(field('Server')).toHaveValue('')
    const options = within(field('Server')).getAllByRole('option')
    expect(options.map((o) => [o.textContent, (o as HTMLOptionElement).disabled])).toEqual([['laptop', false], ['my-vm', false], ['old (needs an update)', true], ['away (offline)', true]])
  })

  it('asks the chosen server for its agents and folders, and keeps what was typed', async () => {
    calls.launch.mockResolvedValue({ session: make({ id: 'kf3x9a~new' }), attach_command: '' })
    const { field, dialog, router } = await open()
    fireEvent.change(field('Prompt'), { target: { value: 'do it' } })
    fireEvent.change(field('Folder'), { target: { value: '/only/here' } })
    fireEvent.change(field('Server'), { target: { value: 'kf3x9a' } })
    await waitFor(() => expect(field('Agent')).toHaveValue('theirs'))
    await waitFor(() => expect(field('Folder')).toHaveValue('/there/code'))
    expect(field('Permission mode')).toHaveValue('plan')
    expect(field('Prompt')).toHaveValue('do it')
    expect(dialog).toHaveTextContent('Start an agent in a folder of my-vm.')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/kf3x9a~new'))
    expect(calls.launch).toHaveBeenCalledWith({ by_user: true, agent: 'theirs', permission_mode: 'plan', cwd: '/there/code', prompt: 'do it' }, 'kf3x9a')
  })

  it('never starts with the agents of the server before, also when the other does not answer', async () => {
    let fail = (_: Error) => {}
    there.agents.mockReturnValue(new Promise((_, no) => (fail = no)))
    const { field, dialog } = await open()
    fireEvent.change(field('Server'), { target: { value: 'kf3x9a' } })
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeDisabled()
    fail(new Error('it is gone'))
    await waitFor(() => expect(dialog).toHaveTextContent('it is gone'))
    fireEvent.change(field('Server'), { target: { value: '' } })
    await waitFor(() => expect(field('Agent')).toHaveValue('work'))
    expect(dialog).not.toHaveTextContent('it is gone')
  })
})

describe('the group of a new session', () => {
  beforeEach(() => {
    world.snapshot = snapshotOf([], { groups: [groupOf('name:release', []), groupOf('abcdef~name:there', [])] })
    calls.launch.mockResolvedValue({ session: make({ id: 'new' }), attach_command: 'tmux attach' })
  })
  const launchIn = async (dialog: HTMLElement) => {
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeEnabled())
    fireEvent.click(within(dialog).getByRole('button', { name: 'Launch' }))
  }

  it('is chosen by itself, among those of the server, or by a new name', async () => {
    const { dialog, field } = await open()
    expect(field('Group')).toHaveValue('')
    expect(within(field('Group')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Automatic', 'name:release', 'New group…'])
    fireEvent.change(field('Group'), { target: { value: 'new' } })
    expect(within(dialog).getByRole('button', { name: 'Launch' })).toBeDisabled()
    fireEvent.change(field('Name of the new group'), { target: { value: ' Photos ' } })
    await launchIn(dialog)
    await waitFor(() => expect(calls.launch).toHaveBeenCalledWith(expect.objectContaining({ join: 'name:Photos' })))
  })

  it('sends nothing about it while it is automatic', async () => {
    const { dialog } = await open()
    await launchIn(dialog)
    await waitFor(() => expect(calls.launch).toHaveBeenCalled())
    expect(calls.launch.mock.calls[0][0]).not.toHaveProperty('join')
  })

  it('says that an older SessionBay cannot do it', async () => {
    calls.launch.mockRejectedValue(new APIError('invalid request body: json: unknown field "join"', 400))
    const { dialog, field } = await open()
    fireEvent.change(field('Group'), { target: { value: 'name:release' } })
    await launchIn(dialog)
    expect(await within(dialog).findByText(/is older and cannot choose groups/)).toBeInTheDocument()
  })
})
