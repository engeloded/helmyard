import { useEffect, useState, type ReactNode } from 'react'
import { LoaderCircle } from 'lucide-react'
import { lookForUpdate, startUpdate } from '@/api/client'
import type { UpdateStatus } from '@/api/update'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { formatRelative } from '@/lib/relativeTime'
import { RESTARTS, updateTitle } from '@/lib/updateText'
import { useShell } from '@/routes/shellContext'

function Frame({ children }: { children: ReactNode }) {
  return (
    <section id="version" aria-label="Version of SessionBay">
      <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">Version</h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        {children}
        <p className="text-muted-foreground">
          <a href="https://github.com/engeloded/sessionbay" target="_blank" rel="noreferrer" className="font-medium underline underline-offset-2">
            Source
          </a>{' '}
          · AGPL-3.0
        </p>
      </div>
    </section>
  )
}

/** On the Settings page: the version that runs, a look for a newer one, also while SessionBay does not
 *  look by itself, and its install once the user confirmed it. */
export function UpdatePanel() {
  const { healthz } = useShell()
  const told = healthz?.update
  // The answer to a button here is newer than what the shell read last.
  const [answer, setAnswer] = useState<UpdateStatus>()
  const [asking, setAsking] = useState(false)
  const [failure, setFailure] = useState('')
  /** The version that the user is asked about. */
  const [confirming, setConfirming] = useState('')
  useEffect(() => setAnswer(undefined), [told])
  const update = answer ?? told
  if (!update) {
    if (!healthz?.version) return null
    return (
      <Frame>
        <p>
          SessionBay {healthz.version} <span className="text-muted-foreground">is a build from the source, which is never updated by itself.</span>
        </p>
      </Frame>
    )
  }

  const ask = async (question: () => Promise<UpdateStatus>) => {
    setAsking(true)
    setFailure('')
    try {
      setAnswer(await question())
    } catch (error) {
      setFailure(errorMessage(error))
    } finally {
      setAsking(false)
    }
  }
  const { current, offer, job, by_hand: byHand, checked_at: checkedAt } = update
  const problem = failure || update.error
  return (
    <Frame>
        {job?.running ? (
          <p role="status" className="flex items-center gap-2 font-medium">
            <LoaderCircle aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin" />
            {updateTitle(job)}
          </p>
        ) : (
          <>
            {job && job.phase !== 'done' && job.to === offer?.version && (
              <p role="alert" className="break-words text-destructive-text">
                {updateTitle(job)}: {job.error}
              </p>
            )}
            {problem && (
              <p role="alert" className="break-words text-destructive-text">
                {problem}
              </p>
            )}
            {offer ? (
              <p>
                SessionBay {offer.version} is available. You have {current}.{' '}
                <a href={offer.notes} target="_blank" rel="noreferrer" className="font-medium underline underline-offset-2">
                  Release notes
                </a>
              </p>
            ) : (
              <p>
                SessionBay {current}
                {checkedAt && !problem && (
                  <span role="status" className="text-muted-foreground">
                    {' '}
                    You’re up to date. Checked {formatRelative(checkedAt)}.
                  </span>
                )}
              </p>
            )}
            {offer && byHand && <p className="break-words text-muted-foreground">SessionBay cannot update itself here: {byHand}</p>}
            {offer && !byHand && confirming === offer.version ? (
              <div className="space-y-2">
                <p>
                  Update to {offer.version}? {RESTARTS}
                </p>
                <div className="flex flex-wrap gap-2">
                  <Button
                    disabled={asking}
                    onClick={() => {
                      setConfirming('')
                      void ask(() => startUpdate(offer.version))
                    }}
                  >
                    Update
                  </Button>
                  <Button variant="ghost" onClick={() => setConfirming('')}>
                    Cancel
                  </Button>
                </div>
              </div>
            ) : (
              <div className="flex flex-wrap gap-2">
                {offer && !byHand && (
                  <Button disabled={asking} onClick={() => setConfirming(offer.version)}>
                    Update to {offer.version}…
                  </Button>
                )}
                <Button variant="outline" disabled={asking} onClick={() => void ask(lookForUpdate)}>
                  {asking ? 'Checking…' : 'Check for updates'}
                </Button>
              </div>
            )}
          </>
        )}
    </Frame>
  )
}
