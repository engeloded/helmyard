import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AgentConfig, AgentField, AgentPlan, AgentSettings } from '../api/agentConfig'
import { APIError } from '../api/types'
import { renderSettings } from './renderSettings'

const api = vi.hoisted(() => ({ get: vi.fn(), preview: vi.fn(), save: vi.fn(), toast: vi.fn(), config: vi.fn(), hooks: vi.fn() }))
vi.mock('../api/agentSkill', () => ({ getAgentSkill: () => Promise.resolve({ items: [], text: '', cost: { always: 0, used: 0 } }) }))
vi.mock('../api/client', () => ({ getAgentConfig: api.get, previewAgentConfig: api.preview, saveAgentConfig: api.save, getConfig: api.config, getHooks: api.hooks, getEditorSetup: () => Promise.resolve({ supported: false }) }))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: api.toast }) }))

vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })

const levels = (...values: string[]) => values.map((value) => ({ value, label: value }))
const FIELDS: AgentField[] = [
  { id: 'model', label: 'Model', about: 'The model.', kind: 'model', agents: { claude: { key: 'model' }, codex: { key: 'model' } } },
  { id: 'effort', label: 'Effort', about: 'Thinking.', kind: 'effort', agents: { claude: { key: 'modelSettings.<model>.effortLevel', choices: levels('low', 'high') }, codex: { key: 'model_reasoning_effort', choices: levels('low', 'high') } } },
  { id: 'subagents', label: 'Subagents', about: 'Helpers.', kind: 'flag', agents: { claude: { key: 'permissions.deny: Agent', default: 'on' }, codex: { key: 'agents.enabled', default: 'on' } } },
  { id: 'codex_threads', label: 'At once', about: 'The most.', kind: 'number', agents: { codex: { key: 'agents.max' } } },
]
const claude = (more: Partial<AgentSettings> = {}): AgentSettings => ({
  harness: 'claude', path: '/h/.claude/settings.json', values: { model: 'opus', effort: 'high' }, by_hand: {}, notes: [],
  models: [{ value: 'default', label: 'Default', efforts: ['low'] }, { value: 'opus', label: 'Opus', efforts: ['low', 'high'], effort: 'high' }, { value: 'haiku', label: 'Haiku', efforts: ['low', 'high'], effort: 'low' }],
  mcp: [{ name: 'docs', on: true, target: 'docs.example' }], mcp_path: '/h/.claude.json',
  instructions: { path: '/h/.claude/CLAUDE.md', exists: true, text: 'Be brief.\n', revision: 'r1' }, ...more,
})
const codex = (more: Partial<AgentSettings> = {}): AgentSettings => ({
  ...claude(), harness: 'codex', path: '/h/.codex/config.toml', values: { effort: 'high', subagents: true },
  models: [{ value: 'gpt', label: 'GPT', efforts: ['low', 'high', 'ultra'] }], mcp: [],
  instructions: { path: '/h/.codex/AGENTS.md', exists: false, text: '', revision: 'none' }, ...more,
})
const configOf = (...agents: AgentSettings[]): AgentConfig => ({ agents, fields: FIELDS })
const PLAN: AgentPlan = { id: 'p1', files: [{ harness: 'codex', path: '/h/.codex/config.toml', lines: ['agents.enabled: true → false'], risks: ['Careful now.'] }] }

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(configOf(claude(), codex()))
  api.preview.mockResolvedValue(PLAN)
  api.hooks.mockResolvedValue([])
  api.config.mockResolvedValue({ valid: true, problems: [], warnings: [], settings: null, changed: [], path: '/h/config.yaml', exists: true, revision: 'r1', text: '', fields: [], restart: { needed: false, available: true }, started_at: 't1' })
  api.save.mockResolvedValue(configOf(claude(), codex({ values: { subagents: false } })))
})

async function open(agent = 'claude') {
  renderSettings(`/settings/agents?agent=${agent}`)
  await screen.findByRole('region', { name: 'MCP servers' })
}
const choose = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const flip = (label: string) => fireEvent.click(screen.getByLabelText(label))
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))
async function review() {
  press('Review and save')
  await waitFor(() => expect(api.preview).toHaveBeenCalled())
  return api.preview.mock.calls[0][0] as unknown
}

describe('The agents’ own settings', () => {
  it('shows no agent until one is chosen, and then nothing of the other', async () => {
    const router = renderSettings('/settings/agents')
    const button = (name: string) => screen.getByRole('button', { name })
    expect(await screen.findByText('Choose an agent to see its settings.')).toBeInTheDocument()
    expect(button('Claude Code')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByRole('region', { name: 'Model' })).toBeNull()
    press('Codex')
    await waitFor(() => expect(router.state.location.search).toEqual({ agent: 'codex' }))
    expect(button('Codex')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByLabelText('Model, Codex')).toBeInTheDocument()
    expect(screen.queryByLabelText(/, Claude Code$/)).toBeNull()
    expect(screen.queryByText('/h/.claude/settings.json')).toBeNull()
    expect(screen.queryByText('docs')).toBeNull()
  })

  it.each([['its button', /^Codex/], ['the cross', 'Close the settings of Codex']])('closes an agent with %s, and keeps what was changed', async (_how, name) => {
    const router = renderSettings('/settings/agents?agent=codex')
    await screen.findByRole('region', { name: 'MCP servers' })
    press(name) // without changes
    expect(await screen.findByText('Choose an agent to see its settings.')).toBeInTheDocument()
    expect(router.state.location.search).toEqual({})
    press('Codex')
    await screen.findByLabelText('Subagents, Codex')
    flip('Subagents, Codex')
    press(name)
    await waitFor(() => expect(screen.queryByLabelText('Subagents, Codex')).toBeNull())
    const button = screen.getByRole('button', { name: 'Codex Edited' })
    expect(button).toHaveAttribute('aria-pressed', 'false')
    expect(button).toHaveFocus()
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    expect(await review()).toEqual({ codex: { set: { subagents: false } } })
  })

  it('changes one agent only, shows the changes, and saves only then', async () => {
    await open('codex')
    flip('Subagents, Codex')
    expect(screen.getByRole('button', { name: 'Codex Edited' })).toBeInTheDocument()
    expect(await review()).toEqual({ codex: { set: { subagents: false } } })
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('/h/.codex/config.toml')
    expect(dialog).toHaveTextContent('agents.enabled: true → false')
    expect(dialog).toHaveTextContent('Careful now.')
    expect(dialog).toHaveTextContent('Running sessions may need a restart')
    expect(api.save).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.toast).toHaveBeenCalled())
    expect(api.save).toHaveBeenCalledWith(api.preview.mock.calls[0][0], 'p1')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('hides what counts only with subagents while they are off', async () => {
    await open('codex')
    expect(screen.getByLabelText('At once, Codex')).toBeInTheDocument()
    flip('Subagents, Codex')
    expect(screen.queryByLabelText('At once, Codex')).toBeNull()
    flip('Subagents, Codex')
    expect(screen.getByLabelText('At once, Codex')).toBeInTheDocument()
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('keeps a changed setting in sight when it no longer counts', async () => {
    await open('codex')
    choose('At once, Codex', '4')
    flip('Subagents, Codex')
    expect(screen.getByLabelText('At once, Codex')).toHaveValue('4')
    choose('At once, Codex', '')
    expect(screen.queryByLabelText('At once, Codex')).toBeNull()
  })

  it('keeps the list of models when another one is typed, and goes back to it', async () => {
    await open()
    const list = () => screen.getByLabelText('Model, Claude Code')
    const box = () => screen.queryByLabelText('Model, Claude Code, full name')
    expect(box()).toBeNull()
    const other = within(list()).getByText<HTMLOptionElement>('Another model…').value
    choose('Model, Claude Code', other)
    expect(box()).toHaveValue('')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
    for (const text of ['haiku', 'haiku-next', '']) {
      fireEvent.change(box()!, { target: { value: text } })
      expect(box()).toHaveValue(text)
      expect(list()).toHaveValue(other)
    }
    choose('Model, Claude Code', 'opus')
    expect(box()).toBeNull()
    expect(list()).toHaveValue('opus')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('shows a model that is not in the list in the box, below the list', async () => {
    api.get.mockResolvedValue(configOf(claude({ values: { model: 'own-model' } })))
    await open()
    expect(screen.getByLabelText('Model, Claude Code, full name')).toHaveValue('own-model')
    choose('Model, Claude Code', 'haiku')
    expect(screen.queryByLabelText('Model, Claude Code, full name')).toBeNull()
  })

  it('offers only the agents of this machine and what they offer', async () => {
    api.get.mockResolvedValue(configOf(codex()))
    await open('codex')
    expect(screen.queryByText('Claude Code')).toBeNull()
    const model = screen.getByLabelText('Model, Codex')
    expect(within(model).getAllByRole('option').map((one) => one.textContent)).toEqual(['Default', 'GPT', 'Another model…'])
    choose('Model, Codex', 'gpt')
    expect(within(screen.getByLabelText('Effort, Codex')).getByText('ultra')).toBeInTheDocument()
    fireEvent.change(model, { target: { value: within(model).getByText<HTMLOptionElement>('Another model…').value } })
    choose('Model, Codex, full name', 'gpt-next')
    choose('At once, Codex', '4')
    expect(await review()).toEqual({ codex: { set: { model: 'gpt-next', codex_threads: 4 } } })
  })

  it('shows the effort that Claude Code keeps for the chosen model', async () => {
    api.get.mockResolvedValue(configOf(claude()))
    await open()
    expect(screen.getByLabelText('Effort, Claude Code')).toHaveValue('high')
    choose('Model, Claude Code', 'haiku')
    expect(screen.getByLabelText('Effort, Claude Code')).toHaveValue('low')
    choose('Model, Claude Code', 'opus')
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('names the versions, and offers each effort setting the levels of its own model', async () => {
    const models = [
      { value: 'default', label: 'Default', runs: 'Opus 5.6', efforts: ['low', 'high', 'max'] },
      { value: 'sonnet', label: 'Sonnet', runs: 'Sonnet 5.6', efforts: ['low', 'max'] },
    ]
    const fields: AgentField[] = [
      ...FIELDS,
      { id: 'subagent_model', label: 'Subagent model', about: 'Theirs.', kind: 'model', agents: { claude: { key: 'env.M' } } },
      { id: 'subagent_effort', label: 'Subagent effort', about: 'Theirs.', kind: 'choice', agents: { claude: { key: 'env.E', choices: levels('low', 'high', 'max') } } },
    ]
    api.get.mockResolvedValue({ agents: [claude({ values: {}, models })], fields })
    await open()
    const options = (label: string) => within(screen.getByLabelText(label)).getAllByRole('option').map((one) => one.textContent)
    expect(options('Model, Claude Code')).toEqual(['Default (Opus 5.6)', 'Sonnet 5.6', 'Another model…'])
    // Its settings take no "max" for a session, but its subagents have it.
    expect(options('Effort, Claude Code')).toEqual(['Default', 'low', 'high'])
    expect(options('Subagent effort, Claude Code')).toEqual(['Default', 'low', 'high', 'max'])
    choose('Subagent model, Claude Code', 'sonnet')
    expect(options('Subagent effort, Claude Code')).toEqual(['Default', 'low', 'max'])
    expect(options('Effort, Claude Code')).toEqual(['Default', 'low', 'high'])
  })

  it('keeps a saved model that the gateway does not list, and sets no effort where none can be', async () => {
    const models = [
      { value: 'opus', label: 'Opus', runs: 'Opus 5.6', efforts: ['low', 'high'], effort: 'high', unlisted: true },
      { value: 'haiku', label: 'Haiku', runs: 'Haiku 5.5', efforts: ['low', 'high'], unlisted: true },
      { value: 'team/fast-1', label: 'Fast One', runs: 'Fast One', efforts: [], no_effort: true },
    ]
    api.get.mockResolvedValue(configOf(claude({ models })))
    await open()
    const options = within(screen.getByLabelText('Model, Claude Code')).getAllByRole('option').map((one) => one.textContent)
    expect(options).toEqual(['Default', 'Opus 5.6', 'Fast One', 'Another model…'])
    expect(screen.getByLabelText('Effort, Claude Code')).toHaveValue('high')
    choose('Effort, Claude Code', 'low')
    choose('Model, Claude Code', 'team/fast-1')
    expect(screen.queryByLabelText('Effort, Claude Code')).toBeNull()
    expect(await review()).toEqual({ claude: { set: { model: 'team/fast-1' } } })
  })

  it('turns servers on and off, and adds one for this agent only', async () => {
    await open()
    fireEvent.click(screen.getByLabelText('docs in Claude Code'))
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'web' } })
    fireEvent.change(screen.getByLabelText('Address'), { target: { value: 'https://mcp.example' } })
    fireEvent.change(screen.getByLabelText(/^Variable/), { target: { value: 'WEB_KEY' } })
    press('Add server')
    const added = { name: 'web', do: 'add', url: 'https://mcp.example', variable: 'WEB_KEY' }
    expect(await review()).toEqual({ claude: { mcp: [{ name: 'docs', do: 'off' }, added] } })
  })

  it('keeps the text of a file that both agents share once', async () => {
    api.get.mockResolvedValue(configOf(claude(), codex({ instructions: claude().instructions })))
    await open('codex')
    expect(screen.getByText('Claude Code and Codex share this file.')).toBeInTheDocument()
    fireEvent.change(screen.getByRole('textbox', { name: 'Instructions of Codex' }), { target: { value: 'New.' } })
    expect(await review()).toEqual({ claude: { instructions: { text: 'New.', revision: 'r1' } } })
  })

  it('shows a problem of one agent and keeps the other', async () => {
    const secret = { path: '/h/.codex/AGENTS.md', exists: true, text: '', revision: '', withheld: 'line 3 seems to hold a key' }
    api.get.mockResolvedValue(configOf(claude({ by_hand: { model: 'Only in the file.' } }), codex({ problem: 'Codex cannot read this file.', instructions: secret })))
    await open()
    expect(screen.getByText('Only in the file.')).toBeInTheDocument()
    press('Codex')
    expect(await screen.findByText('Codex cannot read this file.')).toBeInTheDocument()
    expect(screen.getByText(/line 3 seems to hold a key/)).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Model' })).toBeNull()
  })

  it('keeps the choice when a file changed meanwhile, and reads the files again', async () => {
    api.save.mockRejectedValue(new APIError('it changed', 409, { reason: 'agent_config_changed' }))
    await open('codex')
    choose('Model, Codex', 'gpt')
    await review()
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('it changed')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).toBeNull()
    press('Read the files again')
    await waitFor(() => expect(api.get).toHaveBeenCalledTimes(3))
    expect(await screen.findByText('Unsaved changes')).toBeInTheDocument()
    expect(screen.getByLabelText('Model, Codex')).toHaveValue('gpt')
  })

  it('drops the change of a server that is gone, and does not break on it', async () => {
    await open()
    fireEvent.click(screen.getByLabelText('docs in Claude Code'))
    api.preview.mockRejectedValue(new APIError('there is no MCP server docs', 422))
    api.get.mockResolvedValue(configOf(claude({ mcp: [] }), codex()))
    press('Review and save')
    await screen.findByText('there is no MCP server docs')
    press('Read the files again')
    await waitFor(() => expect(screen.queryByText('Unsaved changes')).toBeNull())
    expect(screen.queryByText('docs')).toBeNull()
    expect(screen.getByRole('region', { name: 'MCP servers' })).toBeInTheDocument()
  })

  it('after a save that was only partly done, keeps just what is still to do', async () => {
    api.save.mockRejectedValue(new APIError('Codex refused (already saved: /h/.claude/settings.json)', 409, { reason: 'agent_config_failed' }))
    await open()
    choose('Model, Claude Code', 'haiku')
    choose('Effort, Claude Code', 'high')
    fireEvent.click(screen.getByLabelText('docs in Claude Code'))
    fireEvent.change(screen.getByRole('textbox', { name: 'Instructions of Claude Code' }), { target: { value: 'Mine.' } })
    press('Codex')
    await screen.findByLabelText('Model, Codex')
    choose('Model, Codex', 'gpt')
    fireEvent.change(screen.getByRole('textbox', { name: 'Instructions of Codex' }), { target: { value: 'My rules.' } })
    await review()
    // Somebody else wrote Codex's instructions meanwhile: the user's own text is not lost for that.
    const theirs = { path: '/h/.codex/AGENTS.md', exists: true, text: 'Theirs.', revision: 'r9' }
    const models = claude().models.map((model) => (model.value === 'haiku' ? { ...model, effort: 'high' } : model))
    const saved = claude({ values: { model: 'haiku', effort: 'high' }, models, mcp: [{ name: 'docs', on: false, target: 'docs.example' }], instructions: { path: '/h/.claude/CLAUDE.md', exists: true, text: 'Mine.', revision: 'r2' } })
    api.get.mockResolvedValue(configOf(saved, codex({ instructions: theirs })))
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(/already saved/)).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Instructions of Codex' })).toHaveValue('My rules.')
    api.preview.mockClear()
    // Its old revision goes along, so that theirs is not overwritten unseen.
    expect(await review()).toEqual({ codex: { set: { model: 'gpt' }, instructions: { text: 'My rules.', revision: 'none' } } })
  })

  it('says which rule keeps a server off', async () => {
    api.get.mockResolvedValue(configOf(claude({ mcp: [{ name: 'docs', on: false, blocked: true, note: 'A rule blocks it.', target: 'docs.example' }] })))
    await open()
    expect(screen.getByText('A rule blocks it.')).toBeInTheDocument()
    expect(screen.getByLabelText('docs in Claude Code')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Remove docs from Claude Code' })).toBeEnabled()
  })

  it('takes the line ends of a browser for no change', async () => {
    const text = { path: '/h/.claude/CLAUDE.md', exists: true, text: 'a\r\nb\r\n', revision: 'r1' }
    api.get.mockResolvedValue(configOf(claude({ instructions: text })))
    await open()
    const area = screen.getByRole('textbox', { name: 'Instructions of Claude Code' })
    fireEvent.change(area, { target: { value: 'a\nc\n' } })
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    fireEvent.change(area, { target: { value: 'a\nb\n' } })
    expect(screen.queryByText('Unsaved changes')).toBeNull()
  })

  it('reads the files once at a time, and keeps a text that was typed meanwhile', async () => {
    const answers: ((config: AgentConfig) => void)[] = []
    const router = renderSettings('/settings/agents?agent=claude')
    await screen.findByRole('region', { name: 'MCP servers' })
    api.get.mockImplementation(() => new Promise<AgentConfig>((resolve) => answers.push(resolve)))
    const visit = (section: string) => act(() => router.navigate({ to: '/settings/$section', params: { section }, search: { agent: 'claude' } }))
    for (const section of ['general', 'agents', 'general', 'agents']) await visit(section)
    expect(answers).toHaveLength(1)
    const box = () => screen.getByRole('textbox', { name: 'Instructions of Claude Code' })
    fireEvent.change(box(), { target: { value: 'Typed.' } })
    const theirs = { path: '/h/.claude/CLAUDE.md', exists: true, text: 'Theirs.', revision: 'r9' }
    await act(async () => answers[0](configOf(claude({ instructions: theirs }), codex())))
    expect(box()).toHaveValue('Typed.')
    // With the revision that it was made of.
    expect(await review()).toEqual({ claude: { instructions: { text: 'Typed.', revision: 'r1' } } })
  })

  it('says so when there is no agent', async () => {
    api.get.mockResolvedValue({ agents: [], fields: [] })
    renderSettings('/settings/agents')
    expect(await within(await screen.findByRole('region', { name: 'The agents’ own settings' })).findByText(/Neither Claude Code nor Codex is found/)).toBeVisible()
  })
})
