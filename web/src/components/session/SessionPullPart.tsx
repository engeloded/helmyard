import { ExternalLink, MoreHorizontal } from 'lucide-react'
import { useId, useState, type FormEvent } from 'react'
import { getSessionPull, removeSessionPull, setSessionPull } from '@/api/sessionPull'
import { Button, buttonVariants } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import { OpenInItems } from '@/components/workspace/OpenIn'
import { usePolled } from '@/hooks/usePolled'
import { errorMessage } from '@/lib/errorMessage'
import { useCanSplit } from '@/lib/workspace/useCanSplit'
import { Part } from './Changes'

// Connected servers supply this data too. Only a canonical GitHub PR can become a link.
const pullAddress = /^https:\/\/github\.com\/([a-z0-9-]{1,39}\/([a-z0-9_.-]{1,100}))\/pull\/([1-9][0-9]{0,15})$/

export function SessionPullPart({ sessionId }: { sessionId: string }) {
  // Read on open and periodically. Streamed activity updates do not trigger transcript reads.
  const pull = usePolled(sessionId, '', 60_000, () => getSessionPull(sessionId))
  const canSplit = useCanSplit()
  const inputId = useId()
  const [draft, setDraft] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [problem, setProblem] = useState('')
  if (pull.data === null || (!pull.data && !pull.error)) return null

  const match = pullAddress.exec(pull.data?.url ?? '')
  const target = match && match[2] !== '.' && match[2] !== '..' ? match : undefined
  const url = target?.[0]
  // #102's direct selection takes the explicit URL, including when the PR is outside its cache.
  const detail = url ? `/pulls?pr=${encodeURIComponent(url)}` : undefined

  async function save(event?: FormEvent<HTMLFormElement>) {
    event?.preventDefault()
    setSaving(true)
    setProblem('')
    try {
      const next = event ? await setSessionPull(sessionId, draft ?? '') : await removeSessionPull(sessionId)
      pull.setData(next)
      setDraft(null)
    } catch (error) {
      setProblem(errorMessage(error))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Part title="Pull request">
      <div className="space-y-1.5 px-2">
        {pull.error && <p role="alert" className="break-words text-xs text-destructive-text">{pull.error}</p>}
        {pull.data?.source === 'unavailable' && <p className="text-xs text-muted-foreground">The conversation could not be checked for a pull request.</p>}
        {pull.data?.source === 'checking' && <p role="status" className="text-xs text-muted-foreground">Checking newer conversation entries for pull requests.</p>}
        {pull.data?.ambiguous && <p className="text-xs text-muted-foreground">This conversation created multiple pull requests. Attach the one you want to use.</p>}
        {target && detail && (
          <>
            <p className="break-words font-mono text-xs">{target[1]} #{target[3]}</p>
            <div className="flex flex-wrap items-center gap-1">
              <a href={detail} className={buttonVariants({ variant: 'outline', size: 'sm', className: 'min-tap-44' })}>Open in Helmyard</a>
              {canSplit && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Tip label="Open pull request in">
                      <Button variant="ghost" size="sm" className="min-tap-44" aria-label="Open pull request in">
                        <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
                      </Button>
                    </Tip>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start"><OpenInItems href={detail} /></DropdownMenuContent>
                </DropdownMenu>
              )}
              <a href={url} target="_blank" rel="noopener noreferrer" className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'min-tap-44 gap-1.5' })}>
                Open on GitHub <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />
              </a>
            </div>
          </>
        )}
        {draft === null ? (
          <div className="flex flex-wrap gap-1">
            <Button variant="ghost" size="sm" className="min-tap-44" disabled={saving} onClick={() => { setDraft(url ?? ''); setProblem('') }}>
              {url ? 'Replace PR' : 'Attach PR'}
            </Button>
            {url && <Button variant="ghost" size="sm" className="min-tap-44" disabled={saving} onClick={() => void save()}>Remove PR</Button>}
          </div>
        ) : (
          <form className="space-y-1.5" onSubmit={(event) => void save(event)}>
            <label htmlFor={inputId} className="text-xs text-muted-foreground">GitHub PR URL</label>
            <Input id={inputId} className="min-tap-44" autoFocus type="url" required disabled={saving} value={draft} onChange={(event) => setDraft(event.target.value)} />
            <div className="flex flex-wrap gap-1">
              <Button size="sm" className="min-tap-44" disabled={saving} type="submit">Save PR</Button>
              <Button variant="ghost" size="sm" className="min-tap-44" disabled={saving} type="button" onClick={() => { setDraft(null); setProblem('') }}>Cancel</Button>
            </div>
          </form>
        )}
        {problem && <p role="alert" className="break-words text-xs text-destructive-text">{problem}</p>}
      </div>
    </Part>
  )
}
