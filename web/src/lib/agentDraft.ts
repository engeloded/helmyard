import type { AgentChanges, AgentChoice, AgentConfig, AgentField, AgentModel, AgentSettings, AgentValue, McpChange } from '@/api/agentConfig'
import type { Harness } from '@/api/types'
import { modelLabel } from '@/lib/modelLabel'

/** What the user changed and did not save yet. null takes a setting out. */
export interface AgentDraft {
  set: Partial<Record<Harness, Record<string, AgentValue | null>>>
  mcp: Partial<Record<Harness, McpChange[]>>
  text: Partial<Record<Harness, string>>
}

export const NO_DRAFT: AgentDraft = { set: {}, mcp: {}, text: {} }

const DEFAULT_MODEL = 'default'
/** The other settings that are an effort. */
const EFFORTS = ['subagent_effort', 'codex_plan_effort']

/** The model that a session of the agent would have, as its list calls it. */
function modelOf(agent: AgentSettings, draft: AgentDraft): AgentModel | undefined {
  const name = draft.set[agent.harness]?.model ?? (draft.set[agent.harness]?.model === null ? DEFAULT_MODEL : (agent.values.model ?? DEFAULT_MODEL))
  return agent.models.find((model) => model.value === name)
}

/** What the file has, null when it has nothing. */
export function savedValue(agent: AgentSettings, field: AgentField, draft: AgentDraft): AgentValue | null {
  const isOtherModel = field.kind === 'effort' && draft.set[agent.harness]?.model !== undefined
  // Claude Code keeps an effort for each model, so another model brings its own.
  if (isOtherModel && agent.harness === 'claude') return modelOf(agent, draft)?.effort ?? null
  return agent.values[field.id] ?? null
}

export function valueOf(agent: AgentSettings, field: AgentField, draft: AgentDraft): AgentValue | null {
  const own = draft.set[agent.harness]?.[field.id]
  return own === undefined ? savedValue(agent, field, draft) : own
}

export function withValue(draft: AgentDraft, agent: AgentSettings, field: AgentField, value: AgentValue | null): AgentDraft {
  const { [field.id]: _, ...rest } = draft.set[agent.harness] ?? {}
  const set = value === savedValue(agent, field, draft) ? rest : { ...rest, [field.id]: value }
  const next = { ...draft, set: { ...draft.set, [agent.harness]: set } }
  if (field.id !== 'model' || !modelOf(agent, next)?.no_effort) return next
  // The daemon would refuse all the changes for an effort that this model cannot have.
  const { effort: _effort, ...without } = set
  return { ...next, set: { ...next.set, [agent.harness]: without } }
}

/** What the agent runs with while no model is set, '' when that is not known. */
export const defaultModel = (agent: AgentSettings): string => agent.models.find((model) => model.value === DEFAULT_MODEL)?.runs ?? ''

/** The model whose efforts the setting chooses from. Subagents without a model of their own have
 *  that of the session. */
function modelFor(agent: AgentSettings, field: AgentField, draft: AgentDraft): AgentModel | undefined {
  if (field.id === 'subagent_effort') {
    const own = draft.set[agent.harness]?.subagent_model
    const name = own === undefined ? agent.values.subagent_model : own
    if (name !== undefined && name !== null) return agent.models.find((model) => model.value === name)
  }
  return field.kind === 'effort' || EFFORTS.includes(field.id) ? modelOf(agent, draft) : undefined
}

/** The values that a setting can have. Models are the installed agent's own, and so are the efforts. */
export function choicesOf(agent: AgentSettings, field: AgentField, draft: AgentDraft): AgentChoice[] {
  const spec = field.agents[agent.harness]
  if (field.kind === 'flag') return [{ value: 'true', label: 'On' }, { value: 'false', label: 'Off' }]
  if (field.kind === 'model') {
    const now = valueOf(agent, field, draft)
    return agent.models.filter((model) => model.value !== DEFAULT_MODEL && (!model.unlisted || model.value === now)).map(({ value, label, runs }) => ({ value, label: modelLabel(label, runs) }))
  }
  const known = spec?.choices ?? []
  const all = modelFor(agent, field, draft)?.efforts ?? []
  // Claude Code has levels for one session only, which its settings do not take.
  const efforts = agent.harness === 'claude' ? all.filter((level) => known.some((choice) => choice.value === level)) : all
  return efforts.length > 0 ? efforts.map((value) => ({ value, label: value })) : known
}

const said = (agent: AgentSettings, id: string, config: AgentConfig, draft: AgentDraft) => {
  const field = config.fields.find((one) => one.id === id)
  const value = field ? valueOf(agent, field, draft) : null
  return value === null ? (field?.agents[agent.harness]?.default ?? '') : String(value)
}
const isOff = (value: string) => value === 'off' || value === 'false'

/** What decides whether a setting counts at all: the setting, and the values of it that say so. */
const DECIDES: Record<string, { root: string; counts: (value: string) => boolean }> = {
  subagent_model: { root: 'subagents', counts: (value) => !isOff(value) },
  subagent_effort: { root: 'subagents', counts: (value) => !isOff(value) },
  codex_threads: { root: 'subagents', counts: (value) => !isOff(value) },
  claude_sandbox_auto: { root: 'sandbox', counts: (value) => value === 'on' || value === 'true' },
  codex_network: { root: 'sandbox', counts: (value) => value === '' || value === 'workspace-write' },
  codex_reviewer: { root: 'permissions', counts: (value) => value !== 'never' },
}

/** Whether the setting has any effect as the others are chosen. */
export function countsFor(agent: AgentSettings, field: AgentField, config: AgentConfig, draft: AgentDraft): boolean {
  if (field.kind === 'effort' && modelOf(agent, draft)?.no_effort) return false
  const rule = DECIDES[field.id]
  return !rule || rule.counts(said(agent, rule.root, config, draft))
}

/** Whether there is anything of the agent in the draft. */
export const hasDraft = (config: AgentConfig, draft: AgentDraft, harness: Harness) => changesOf(config, draft)[harness] !== undefined

export function withServer(draft: AgentDraft, harness: Harness, name: string, change: McpChange | null): AgentDraft {
  const rest = (draft.mcp[harness] ?? []).filter((one) => one.name !== name)
  return { ...draft, mcp: { ...draft.mcp, [harness]: change ? [...rest, change] : rest } }
}

/** A browser has its own line ends. The daemon keeps those of the file. */
export const plainEnds = (text: string) => text.replace(/\r\n/g, '\n')

export function withText(draft: AgentDraft, agent: AgentSettings, text: string): AgentDraft {
  const { [agent.harness]: _, ...rest } = draft.text
  return { ...draft, text: plainEnds(text) === plainEnds(agent.instructions.text) ? rest : { ...rest, [agent.harness]: text } }
}

const isDone = (change: McpChange, agent: AgentSettings) => {
  const server = agent.mcp.find((one) => one.name === change.name)
  if (change.do === 'add') return server !== undefined
  return server === undefined || (change.do !== 'remove' && server.on === (change.do === 'on'))
}

/** What is left of the draft now that the files were read again: neither what they have already nor
 *  what is about a server that is gone. A text whose file somebody else changed is kept, with the
 *  revision that it was made of, so that it cannot be saved over theirs. */
export function rebase(was: AgentConfig | null, now: AgentConfig, draft: AgentDraft): { config: AgentConfig; draft: AgentDraft } {
  let left = NO_DRAFT
  const agents = now.agents.map((agent) => {
    const { harness } = agent
    for (const field of now.fields) {
      const value = draft.set[harness]?.[field.id]
      if (value !== undefined && field.agents[harness]) left = withValue(left, agent, field, value)
    }
    for (const change of draft.mcp[harness] ?? []) {
      if (!isDone(change, agent)) left = withServer(left, harness, change.name, change)
    }
    const text = draft.text[harness]
    if (text === undefined) return agent
    left = withText(left, agent, text)
    const old = was?.agents.find((one) => one.harness === harness)
    const isConflict = left.text[harness] !== undefined && old && old.instructions.revision !== agent.instructions.revision
    return isConflict ? { ...agent, instructions: old.instructions } : agent
  })
  return { config: { ...now, agents }, draft: left }
}

/** The draft as the daemon takes it, with nothing in it when nothing is changed. */
export function changesOf(config: AgentConfig, draft: AgentDraft): AgentChanges {
  const changes: AgentChanges = {}
  for (const { harness, instructions } of config.agents) {
    const set = draft.set[harness] ?? {}
    const mcp = draft.mcp[harness] ?? []
    const text = draft.text[harness]
    if (Object.keys(set).length === 0 && mcp.length === 0 && text === undefined) continue
    changes[harness] = {
      ...(Object.keys(set).length > 0 && { set }),
      ...(mcp.length > 0 && { mcp }),
      ...(text !== undefined && { instructions: { text, revision: instructions.revision } }),
    }
  }
  return changes
}
