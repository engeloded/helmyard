import type { FolderChoice } from '../api/folderChoice'
import { vi } from 'vitest'
import type { AgentModel, Agents, Group, Healthz, History, Home, LiveSession, PastSession, RecoveryItem, SessionListQuery, Snapshot, Wait } from '../api/types'
import type { ServerStatus } from '../api/servers'
import type { AgentConfig, AgentSettings } from '../api/agentConfig'
import { make } from './sessionFixture'

// What the mocked daemon and shell answer. The mocks import this file, so it imports no code of the app.

export { make }

export const snapshotOf = (sessions: LiveSession[], more: Partial<Snapshot> = {}): Snapshot => ({
  sessions, needs_you: [], groups: [], progress: [], recovery_count: 0, unparseable_count: 0, updated_at: '2026-06-27T12:00:00Z', ...more,
})

export const groupOf = (key: string, ids: string[], more: Partial<Group> = {}): Group => ({
  key, kind: 'name', title: key, session_ids: ids, live: ids.length, needs_you: 0, last_activity: null, ...more,
})

export const waitOf = (more: Partial<Wait> = {}): Wait => ({
  key: 'w1', name: 'a wait', session_id: 'sid', cwd: '/home/u/w', asks: 'question', message: 'May I?',
  since: '2026-06-27T12:00:00Z', outside: false, ...more,
})

/** The models that an agent's program offers. */
export const offeredOf = (...ids: string[]): AgentModel[] => ids.map((id) => ({ id, name: id.toUpperCase(), runs: `${id.toUpperCase()} 5` }))

/** An agent's own settings, with the model that is set there. */
export const settingsOf = (harness: 'claude' | 'codex', model?: string): AgentSettings => ({
  harness, path: '', values: model ? { model } : {}, by_hand: {}, notes: [], models: [],
  mcp: [], mcp_path: '', instructions: { path: '', exists: false, text: '', revision: '' },
})

/** What the mocked daemon and shell answer; each test sets what it needs. */
export const world = {
  snapshot: null as Snapshot | null,
  healthz: null as Healthz | null,
  servers: [] as ServerStatus[] | undefined,
  agents: { default: 'claude', permission_mode: 'ask', items: [{ name: 'claude', harness: 'claude', models: [] }] } as Agents,
  agentConfig: { agents: [], fields: [] } as AgentConfig,
  modelsOf: (_agent: string): Promise<AgentModel[]> => Promise.resolve([]),
  recovery: [] as RecoveryItem[],
  home: {} as Home,
  choices: (): Promise<FolderChoice[]> => Promise.resolve([]),
  history: (_query: SessionListQuery): History => ({ items: [], page: 1, limit: 25, total: 0 }),
  toast: vi.fn(),
}

export function resetWorld() {
  world.snapshot = snapshotOf([])
  world.healthz = { status: 'ok', default_cwd: '/home/u', hooks: { claude: true, codex: true } }
  world.agents = { default: 'claude', permission_mode: 'ask', items: [{ name: 'claude', harness: 'claude', models: [] }] }
  world.agentConfig = { agents: [], fields: [] }
  world.modelsOf = () => Promise.resolve([])
  world.servers = []
  world.recovery = []
  world.home = homeOf()
  world.choices = () => Promise.resolve([])
  world.history = () => historyOf([])
  world.toast.mockReset()
}

export const historyOf = (items: PastSession[], total = items.length): History => ({ items, page: 1, limit: 25, total })

/** A home page of somebody who has worked here before. */
export const homeOf = (more: Partial<Home> = {}): Home => ({
  recent: [], projects: [], activity: [], days: [{ day: '2026-06-26', started: 2 }, { day: '2026-06-27', started: 1 }], sessions: 3, ...more,
})

export const calls = { launch: vi.fn(), move: vi.fn(), resume: vi.fn(), kill: vi.fn(), remove: vi.fn(), dropProgress: vi.fn(), history: vi.fn(), palette: vi.fn() }
