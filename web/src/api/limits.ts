// The usage and rate limits of the agents, as the daemon's API tells them.

export interface QuotaWindow {
  window?: 'five_hour' | 'weekly'
  used_percent: number
  /** When it starts anew, absent when the agent did not say. */
  until?: string
}

export interface UsageLimit {
  /** It is a rate limit: requests were refused, and nothing tells when that ends. */
  rate?: boolean
  window?: 'five_hour' | 'weekly'
  /** When it resets, absent when the agent did not say. */
  until?: string
  since: string
}
