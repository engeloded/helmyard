import type { AlertKind } from '@/api/types'

/** What each switch of the alerts is called. A kind without words here is not shown. */
export const ALERT_KINDS: Partial<Record<AlertKind, { label: string; about: string }>> = {
  question: { label: 'Questions', about: 'An agent asks you something' },
  dialog: { label: 'Permission requests', about: 'An agent is held until you answer' },
  plan: { label: 'Plans', about: 'A plan waits for your approval' },
  message: { label: 'Finished turns', about: 'An agent finished and waits for you' },
  limit: { label: 'Usage limits', about: 'A usage or rate limit stopped a session' },
  undelivered: { label: 'Lost messages', about: 'A message between sessions did not arrive' },
}
