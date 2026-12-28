import { ASKS_GITHUB, GitHubButton } from './TurnOn'
import { usePulls } from '@/hooks/usePulls'
import { formatRelative } from '@/lib/relativeTime'
import { useShell } from '@/routes/shellContext'

/** On the Settings page: whether Helmyard reads the user's pull requests. Nothing without gh. */
export function GitHubPanel() {
  const { healthz, snapshot } = useShell()
  if (!healthz?.github) return null
  return <Panel stamp={snapshot?.pulls?.updated_at ?? ''} />
}

function Panel({ stamp }: { stamp: string }) {
  const { healthz } = useShell()
  const { list, take } = usePulls(stamp)
  const on = (list?.status ?? healthz?.github) === 'on'
  return (
    <section id="github" aria-label="Pull requests of GitHub">
      <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">Pull requests of GitHub</h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        {on ? (
          <>
            <p>
              {list?.login ? <>As <strong className="font-semibold">{list.login}</strong>. </> : 'On. '}
              <span className="text-muted-foreground">{list?.fetched_at ? `Last read ${formatRelative(list.fetched_at)}.` : 'Not read yet.'}</span>
            </p>
            {list?.error && (
              <p role="alert" className="break-words text-destructive-text">
                {list.error.message}
              </p>
            )}
          </>
        ) : (
          <p className="text-muted-foreground">{ASKS_GITHUB}</p>
        )}
        {(list || healthz?.github) && <GitHubButton on={on} take={take} />}
      </div>
    </section>
  )
}
