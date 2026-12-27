/** Another Helmyard that this one is connected to. */
export interface ServerStatus {
  /** What its sessions carry in front of their ids. */
  key: string
  name: string
  address: string
  state: 'online' | 'connecting' | 'offline' | 'attention'
  /** Why it is not online, in words. */
  problem?: string
  /** When it was last connected, absent while it is. */
  seen_at?: string
  version?: string
  /** Whose Helmyard is too old for the other. Until it is updated, there is only a look at what runs. */
  update?: 'there' | 'here'
}

export interface ServerList {
  self: { name: string }
  items: ServerStatus[]
}
