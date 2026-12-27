import type { ConfigSettings, Harness, NtfySettings } from './types'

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
  /** by names what sets the address over the configuration. network has this machine's addresses. */
  listen: { address: string; by: string; network: string[] }
}

/** What the setup shows of the settings, beyond what the Settings page needs. */
export type SetupSettings = ConfigSettings & { listen: string; public_url: string; alerts: { ntfy: NtfySettings }; updates: { codex: boolean }; projects: { name: string; folder: string }[] }
