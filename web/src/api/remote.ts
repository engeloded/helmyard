// What GET, PUT and DELETE /api/remote and the login code for a device say.

/** How an address leads here. The daemon lists those that can be set up. */
export type RemoteWay = 'other'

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
  ways: RemoteWay[]
  /** The https addresses in force, for each of which there can be a QR code. */
  origins: string[]
  /** How many other servers a login here reaches as well. */
  connected_servers: number
  restart: { available: boolean; how?: string }
  started_at: string
}

export interface RemoteRequest {
  way: RemoteWay
  origin: string
  /** Save an address that the check could not prove. */
  anyway?: boolean
  /** Save although the page that asks loses its own address. */
  leave?: boolean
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
