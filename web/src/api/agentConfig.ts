import type { Harness } from './types'

// The agents' own global configuration, as GET /api/agent-config tells it.

export type AgentValue = string | number | boolean
export interface AgentChoice {
  value: string
  label: string
}

export interface AgentSpec {
  /** What the agent itself calls it. */
  key: string
  choices?: AgentChoice[]
  default?: string
  note?: string
}

export interface AgentField {
  id: string
  label: string
  about: string
  kind: 'model' | 'effort' | 'choice' | 'flag' | 'number' | 'text'
  agents: Partial<Record<Harness, AgentSpec>>
}

export interface AgentModel {
  value: string
  label: string
  /** The readable name of the model that answers then. */
  runs?: string
  about?: string
  efforts: string[]
  /** The level that is set for it, where the agent keeps one for each model. */
  effort?: string
  /** It is not offered, but can be what is set. */
  unlisted?: boolean
  /** No effort can be set for it. */
  no_effort?: boolean
}

export interface McpServer {
  name: string
  on: boolean
  target: string
  fixed?: boolean
  /** A rule that names no server keeps it off. */
  blocked?: boolean
  note?: string
}

export interface McpChange {
  name: string
  do: 'on' | 'off' | 'add' | 'remove'
  url?: string
  command?: string[]
  /** The name of the variable that holds the key. */
  variable?: string
}

export interface AgentSettings {
  harness: Harness
  path: string
  problem?: string
  values: Record<string, AgentValue>
  by_hand: Record<string, string>
  notes: string[]
  models: AgentModel[]
  mcp: McpServer[]
  mcp_path: string
  instructions: { path: string; exists: boolean; text: string; revision: string; withheld?: string }
}

export interface AgentConfig {
  agents: AgentSettings[]
  fields: AgentField[]
}

export interface AgentChange {
  set?: Record<string, AgentValue | null>
  mcp?: McpChange[]
  instructions?: { text: string; revision: string }
}
export type AgentChanges = Partial<Record<Harness, AgentChange>>

/** What a save would do, file by file. */
export interface AgentPlan {
  id: string
  files: { harness: Harness; path: string; lines: string[]; risks?: string[]; notes?: string[] }[]
}
