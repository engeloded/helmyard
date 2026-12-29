import type { ConfigSettings, Harness, NtfySettings, PermissionMode, Recovery } from './types'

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
}

/** What the setup shows of the settings, beyond what the Settings page needs. */
export type SetupSettings = Omit<ConfigSettings, 'agents' | 'alerts' | 'theme'> & {
  agents: { name: string; harness: Harness; command: string[]; base_url: string; api_key: ConfigSettings['agents'][number]['api_key'] }[]
  default_agent: string
  permissions: PermissionMode
  listen: string
  public_url: string
  alerts: { browser: boolean; phone: boolean; hide_titles: boolean; seen_within_minutes: number; ntfy: NtfySettings }
  theme: { palette: string }
  updates: { check: boolean; codex: boolean }
  recovery: { default: Recovery; prompt: string }
  projects: { name: string; folder: string }[]
}
