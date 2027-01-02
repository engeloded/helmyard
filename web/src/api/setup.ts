import type { ConfigField, ConfigSecret, ConfigSettings, Harness, NtfySettings, PermissionMode, Recovery } from './types'

// What the first-run setup and the hooks of the agents are about.

export interface HookStatus {
  harness: Harness
  path: string
  /** unknown: Codex could not be asked. broken: the file cannot be edited. off: turned off in Codex. */
  state: 'ok' | 'missing' | 'unapproved' | 'off' | 'unknown' | 'broken'
  why?: string
  /** What installing or approving does, line by line. */
  plan: string[]
}

export interface SetupInfo {
  pending: boolean
  /** program is "" for an agent that is not found. */
  agents: { harness: Harness; program: string }[]
  /**
   * by names what sets the address over the configuration. waits_for is the address while this machine does
   * not have it, and "" when it is served. network has this machine's addresses.
   */
  listen: { address: string; by: string; waits_for: string; network: string[] }
  /** The settings that Jira needs. The configuration offers them only once tickets are on. */
  jira_fields: ConfigField[]
}

/** What GET /api/setup/tasks says of the ticket engine on the daemon's machine. */
export type TasksSetup =
  | { supported: false }
  | {
      supported: true
      installed: boolean
      /** Whether it starts. An install whose Python is gone does not. */
      usable: boolean
      /** Whether agents can use it too. */
      mcp: boolean
      /** The version that runs it or would, "" without one. */
      python: string
      /** Where SessionBay is, for the command that connects an agent. */
      program: string
      /** Why it cannot be installed, "" when it can. */
      problem: string
      /** The projects that have it, in force or saved. It cannot be removed before they leave. */
      used_by: string[]
      job: { action: 'install' | 'uninstall'; running: boolean; steps: string[]; error?: string } | null
    }

/** Where the tickets of a project come from. mode is the one in force. */
export interface ProjectTasks {
  mode: 'off' | 'jira' | 'github' | 'builtin'
  site: string
  cloud_id: string
  email: string
  token: ConfigSecret | null
  boards: string[]
  write: boolean
}

/** What the setup shows of the settings, beyond what the Settings page needs. */
export type SetupSettings = Omit<ConfigSettings, 'agents' | 'alerts' | 'theme' | 'projects'> & {
  agents: { name: string; harness: Harness; command: string[]; base_url: string; api_key: ConfigSettings['agents'][number]['api_key'] }[]
  default_agent: string
  permissions: PermissionMode
  listen: string
  public_url: string
  alerts: { browser: boolean; phone: boolean; hide_titles: boolean; seen_within_minutes: number; ntfy: NtfySettings }
  theme: { palette: string }
  updates: { check: boolean; codex: boolean }
  recovery: { default: Recovery; prompt: string }
  projects: { name: string; folder: string; folders?: string[]; tasks: ProjectTasks }[]
}
