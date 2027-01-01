/** Another SessionBay that this one is connected to. */
export interface ServerStatus {
  /** What its sessions carry in front of their ids. */
  key: string
  name: string
  address: string
  state: 'online' | 'connecting' | 'offline' | 'attention'
  /** Why it is not online, in words. */
  problem?: string
  reason?: string
  /** When it was last connected, absent while it is. */
  seen_at?: string
  version?: string
  /** Whose SessionBay is too old for the other. Until it is updated, there is only a look at what runs. */
  update?: 'there' | 'here'
  /** Whether its bell is on. Without it nothing of it comes to the bell here. */
  alerts?: boolean
  /** Agent hooks missing when the server connected. */
  missing_hooks?: string[]
  /** The user's own SSH setup is used: no key was made, and nothing written there. */
  own_ssh?: boolean
  /** Its last live list made no sense and was dropped. This page finds that out, not the daemon. */
  garbled?: boolean
  /** How many of its sessions are of a kind that this SessionBay does not know. */
  left_out?: number
  /** Its live list has been here. */
  listed?: boolean
}

export interface ServerList {
  self: { name: string }
  items: ServerStatus[]
}

export interface ServerEnrollment {
  address: string
  name?: string
  use_own_ssh?: boolean
}

export type EnrollmentPrompt = { type: 'prompt'; id: string; kind: 'confirm' | 'secret' | 'text'; text: string }
export type EnrollmentReview = {
  type: 'review'
  id: string
  name: string
  address: string
  file?: string
  line?: string
  new_file?: boolean
  use_own_ssh?: boolean
}

export type EnrollmentEvent =
  | EnrollmentPrompt
  | { type: 'notice'; text: string }
  | EnrollmentReview
  | ({ type: 'added' } & Pick<ServerStatus, 'key' | 'name' | 'address'>)
  | { type: 'error'; error: string; reason?: string }

export type EnrollmentReply =
  | { type: 'answer'; id: string; value: string }
  | { type: 'approve'; id: string; approve: boolean }

export interface EnrollmentConnection {
  send(reply: EnrollmentReply): void
  close(): void
}
