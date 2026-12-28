// What GET, PUT and DELETE /api/remote and the login code for a device say.

import { AUTH_INVALID_EVENT } from './client'
import { APIError, type APIErrorBody } from './types'

/** How an address leads here. The daemon lists those that can be set up. */
export type RemoteWay = 'tailscale' | 'cloudflare' | 'other'

export interface RemoteStatus {
  /** "" without a record of an address. */
  way: RemoteWay | ''
  origin: string
  /** The daemon runs with the record. If not, it needs a restart. */
  in_force: boolean
  /** The address was saved although no check found this Helmyard there. */
  unproven?: boolean
  /** Why the record is not used. */
  problem?: string
  /** A newer version made the record, and only that one removes it. */
  newer?: boolean
  /** What is wrong with an address that is in force. */
  warning?: string
  /** A change is under way. */
  changing?: boolean
  /** What Helmyard made for an earlier address and could not take away. None while a change is under way. */
  leftovers: RemoteLeftover[]
  /** What Tailscale serves for this address under another name of the machine. It outlives a removal. */
  out_of_reach?: RemoteLeftover
  ways: RemoteWay[]
  /** The https addresses in force, for each of which there can be a QR code. */
  origins: string[]
  /** How many other servers a login here reaches as well. */
  connected_servers: number
  restart: { available: boolean; how?: string }
  started_at: string
}

export type RemoteRequest = (
  | { way: 'other'; origin: string }
  /** The daemon knows the address by itself. */
  | { way: 'tailscale'; port: number }
  /** The rule of Access, which the user made before. */
  | ({ way: 'cloudflare'; origin: string } & AccessRule)
) & {
  /** Save an address that the check could not prove. */
  anyway?: boolean
  /** Save although the page that asks loses its own address. */
  leave?: boolean
}

export interface RemoteLeftover {
  way: 'tailscale' | 'cloudflare'
  origin: string
  /** Takes it away by hand. */
  command: string
}

export type TailscaleState = 'missing' | 'signed_out' | 'stopped' | 'no_https' | 'ready'

/** What is at a port now: nothing, what leads here, the user's own, or anything that Funnel opens to all. */
export type TailscaleEntry = 'none' | 'ours' | 'foreign' | 'public'

export interface TailscalePort {
  port: number
  origin: string
  entry: TailscaleEntry
}

export interface TailscaleStatus {
  state: TailscaleState
  /** The user's next step, with a command or a page for it. */
  do?: string
  command?: string
  link?: string
  /** Empty unless the state is ready. */
  ports: TailscalePort[]
}

export interface RemoteAnswer {
  restarting: boolean
  started_at: string
  /** It is saved, and this is what the user does by hand. */
  how?: string
}

export interface LoginCode {
  code: string
  expires_at: string
  links: string[]
  /** Rows of a QR code, "1" is dark, without the light edge around it. */
  squares: string[]
}

/** Who Cloudflare Access lets through. None of it is a secret. */
export interface AccessRule {
  team: string
  audience: string
  email: string
}

export type CloudflareState = 'missing' | 'signed_out' | 'no_service' | 'no_socket' | 'ready'

export interface CloudflareStatus {
  state: CloudflareState
  /** The user's next step, with a command or a page for it. */
  do?: string
  command?: string
  link?: string
  /** Those of the tunnel that is set up, to change who comes through. */
  origin?: string
  rule?: AccessRule
}

/** How far this machine is with cloudflared. */
export async function getCloudflare(): Promise<CloudflareStatus> {
  const res = await fetch(`${window.location.origin}/api/remote/cloudflare`)
  if (res.ok) return (await res.json()) as CloudflareStatus
  // A proxy or a lost connection may give no JSON; the status still says what happened.
  const body = (await res.json().catch(() => ({}))) as APIErrorBody
  if (res.status === 401) window.dispatchEvent(new CustomEvent(AUTH_INVALID_EVENT))
  throw new APIError(body.error ?? `HTTP ${res.status} ${res.statusText}`, res.status, body)
}
