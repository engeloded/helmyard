import type { Pull, PullChecks, PullGroup } from '@/api/types'

/** The sections of the page, in the order of what the user can act on. */
export type PullSection = PullGroup | 'review'

export const PULL_SECTIONS: { key: PullSection; title: string }[] = [
  { key: 'failed', title: 'Failed' },
  { key: 'ready', title: 'Ready to merge' },
  { key: 'running', title: 'Running' },
  { key: 'waiting', title: 'Waiting' },
  { key: 'review', title: 'For your review' },
]

export const sectionOf = (pull: Pull): PullSection => (pull.role === 'review' ? 'review' : (pull.group ?? 'waiting'))

/** Whether a pull request has what is typed, in its title, repository, branch or number. */
export function matches(pull: Pull, text: string) {
  const wanted = text.trim().toLowerCase()
  return !wanted || [pull.title, pull.repo, pull.branch, `#${pull.number}`].some((part) => part.toLowerCase().includes(wanted))
}

/** The sections that hold something, each with the latest change first. */
export function pullSections(items: Pull[], text = '') {
  const found = items.filter((pull) => matches(pull, text))
  return PULL_SECTIONS.map((section) => ({
    ...section,
    pulls: found.filter((pull) => sectionOf(pull) === section.key).sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at)),
  })).filter((section) => section.pulls.length > 0)
}

const checksDone = ({ total, running }: PullChecks) => total - running

/** How a pull request stands, in words. */
export function stateWords(pull: Pull): string {
  if (pull.role === 'review') return pull.author ? `${pull.author} asks for your review` : 'Your review is asked for'
  const checks = pull.checks
  const total = checks ? `${checks.more ? 'at least ' : ''}${checks.total}` : ''
  switch (pull.group) {
    case 'failed': {
      const bad = checks?.failed ? `${checks.failed} of ${total} failed` : `${checks?.stopped ?? 0} of ${total} was cancelled or never finished`
      return checks?.failed && checks.running ? `${bad}, ${checks.running} still running` : bad
    }
    case 'running':
      return checks ? `${checksDone(checks)} of ${total} done` : 'Checks are running'
    case 'ready':
      return checks?.total ? `${checks.more ? 'At least ' : ''}${checks.total} ${checks.total === 1 ? 'check' : 'checks'} passed` : 'No checks'
    default:
      return waitingWords(pull)
  }
}

function waitingWords({ reason, base }: Pull): string {
  switch (reason) {
    case 'queued':
      return 'In the merge queue'
    case 'checking':
      return 'GitHub is still working it out'
    case 'draft':
      return 'Draft'
    case 'conflict':
      return `Conflicts with ${base}`
    case 'changes':
      return 'Changes are requested'
    case 'maintainer':
      return 'Checks passed. Somebody with write access has to merge it'
    case 'behind':
      return `Checks passed, but it is behind ${base}`
    case 'review':
      return 'Needs a review'
    case 'unstable':
      return 'Can be merged, but GitHub counts a check as not passed'
    default:
      return 'A rule of the repository holds it'
  }
}

/** What else holds for it, beside its group. */
export function notesOf(pull: Pull): string[] {
  const out = (pull.notes ?? []).map((note) => (note === 'conflict' ? `Conflicts with ${pull.base}` : note === 'mergeable' ? 'Can be merged anyway' : '')).filter(Boolean)
  if (pull.auto_merge) out.push('Merges by itself')
  return out
}

/** The counts of the line on Home, those of nothing left out. */
export function countWords(counts: { failed: number; ready: number; running: number; waiting: number; review: number }) {
  return (
    [
      ['failed', counts.failed, 'failed'],
      ['ready', counts.ready, 'ready'],
      ['running', counts.running, 'running'],
      ['review', counts.review, 'to review'],
    ] as const
  )
    .filter(([, count]) => count > 0)
    .map(([key, count, word]) => ({ key, text: `${count} ${word}` }))
}

/** What an alert leads to, only ever a page of this app. */
export const pullPage = (page: string | undefined) => {
  const found = /^\/pulls\?pr=([A-Za-z0-9_=%-]+)$/.exec(page ?? '')
  return found ? decodeURIComponent(found[1]) : undefined
}
