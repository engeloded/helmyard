import type { AlertKind, AlertSwitch } from '@/api/types'

/** What each switch of the alerts is called. A kind without words here is not shown. */
export const ALERT_KINDS: Partial<Record<AlertKind, { label: string; about: string }>> = {
  question: { label: 'Questions', about: 'An agent asks you something' },
  dialog: { label: 'Permission requests', about: 'An agent is held until you answer' },
  plan: { label: 'Plans', about: 'A plan waits for your approval' },
  message: { label: 'Finished turns', about: 'An agent finished and waits for you' },
  limit: { label: 'Usage limits', about: 'A usage or rate limit stopped a session' },
  pr_failed: { label: 'Failed checks', about: 'A check of a pull request of yours failed' },
  pr_ready: { label: 'Ready to merge', about: 'A pull request of yours passed its checks' },
  pr_review: { label: 'Review requests', about: 'Somebody asks for your review' },
  undelivered: { label: 'Lost messages', about: 'A message between sessions did not arrive' },
}

/** The kinds that there is nothing to tell of while GitHub is not read. */
export const isPullKind = (kind: AlertKind) => kind.startsWith('pr_')

export const shownSwitches = (switches: AlertSwitch[], github: 'off' | 'on' | undefined) => switches.filter(({ kind }) => github === 'on' || !isPullKind(kind))
