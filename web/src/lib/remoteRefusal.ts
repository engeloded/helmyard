import type { RemoteWay } from '@/api/remote'

// The daemon says why it refused a change. These say what the user does next.

const NEXT: Record<string, string> = {
  tailscale_not_ready: 'Look again, do what it says is missing, and try once more.',
  tailscale_denied: 'Run this once on the machine that runs SessionBay, then try again:',
  port_taken: 'Choose the other port.',
  funnel: 'Turn Funnel off for that port in Tailscale, then look again. Or choose the other port.',
  leftover: 'On the machine that runs SessionBay, run sessionbay doctor.',
  something_else: 'Check that your proxy or tunnel leads to this SessionBay, then save again.',
  host_changed: 'Change that in your proxy, then save again.',
  check_runs: 'Wait some seconds, then try again.',
  newer_record: 'Update SessionBay, or go back to the version that made the record.',
  broken_record: 'Remove the record with the Remove button, then set the address up again.',
  invalid_config: 'Correct the configuration file in Settings, under File.',
  editor_busy: 'Try again when that is done.',
  listen_not_reached: 'Correct the address that SessionBay listens at, under Network.',
  other_port: 'The port that SessionBay listens at is in Settings, under Network.',
  listen_not_free: 'Correct the address that SessionBay listens at, under Network.',
}

/** Through Tailscale there is no proxy of the user's own to look at. */
const NEXT_TAILSCALE: Record<string, string> = {
  something_else: 'See what Tailscale does there with tailscale serve status, or choose the other port.',
  host_changed: 'On the machine that runs SessionBay, run sessionbay doctor.',
}

export function refusalNext(reason: string | undefined, way?: RemoteWay): string | undefined {
  if (!reason) return undefined
  return (way === 'tailscale' ? NEXT_TAILSCALE[reason] : undefined) ?? NEXT[reason]
}
