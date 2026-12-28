import { refusalNext } from '@/lib/remoteRefusal'

/** What the user does next after a refusal of the way through Cloudflare, where the daemon's own sentence
 *  does not say it. */
const NEXT: Record<string, string> = {
  cloudflare_not_ready: 'Do what it says, then try again.',
  team_unknown: 'The team name stands in Zero Trust, under Settings.',
  no_access_rule: 'Give the Access application exactly this name, as described below, then try again.',
  something_else: 'Compare the name in the Access application and the team name, then try again.',
}

/** Proxy and Tailscale words do not fit here, so only these of the others are kept. */
const SHARED = ['leftover', 'check_runs', 'newer_record', 'broken_record', 'invalid_config', 'editor_busy', 'listen_not_reached', 'listen_not_free']

export function cloudflareNext(reason: string | undefined): string | undefined {
  if (!reason) return undefined
  return NEXT[reason] ?? (SHARED.includes(reason) ? refusalNext(reason) : undefined)
}
