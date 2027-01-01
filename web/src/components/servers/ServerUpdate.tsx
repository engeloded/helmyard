import { useState } from 'react'
import { lookForUpdate, startUpdate } from '@/api/client'
import type { ServerStatus } from '@/api/servers'
import type { UpdateStatus } from '@/api/update'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { RESTARTS, updateTitle } from '@/lib/updateText'

/** Updates the SessionBay of a server that is too old for this one. The user asks for it and confirms the
 *  version. The connection ends as that SessionBay restarts, and comes back by itself. */
export function ServerUpdate({ server: { key, name } }: { server: ServerStatus }) {
  const [found, setFound] = useState<UpdateStatus>()
  const [isAsking, setIsAsking] = useState(false)
  const [failure, setFailure] = useState('')
  // The version whose update was started here. How an older one ended is no news.
  const [started, setStarted] = useState('')
  const ask = async (question: () => Promise<UpdateStatus>) => {
    setIsAsking(true)
    setFailure('')
    try {
      setFound(await question())
    } catch (error) {
      setFailure(errorMessage(error))
    } finally {
      setIsAsking(false)
    }
  }
  const { offer, by_hand: byHand, job, error } = found ?? {}
  const problem = failure || error || (job && !job.running && job.phase !== 'done' && (job.to === started || job.to === offer?.version) && `${updateTitle(job)}: ${job.error}`)
  return (
    <div className="space-y-2">
      {problem && (
        <p role="alert" className="break-words text-destructive-text">
          {problem}
        </p>
      )}
      {job?.running ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="status">{updateTitle(job)} The connection comes back by itself.</p>
          <Button size="sm" variant="ghost" className="min-tap-44" disabled={isAsking} onClick={() => void ask(() => lookForUpdate(key))}>
            Look how it went
          </Button>
        </div>
      ) : offer && byHand ? (
        <p className="break-words text-muted-foreground">SessionBay cannot update itself there: {byHand}</p>
      ) : offer ? (
        <div className="space-y-2">
          <p>
            Update {name} to {offer.version}? {RESTARTS}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" className="min-tap-44" disabled={isAsking} onClick={() => {
                setStarted(offer.version)
                void ask(() => startUpdate(offer.version, key))
              }}>
              Update {name}
            </Button>
            <Button size="sm" variant="ghost" className="min-tap-44" onClick={() => setFound(undefined)}>
              Cancel
            </Button>
          </div>
        </div>
      ) : (
        <>
          {found && !problem && <p className="text-muted-foreground">There is no newer release for it.</p>}
          <Button size="sm" variant="outline" className="min-tap-44" disabled={isAsking} onClick={() => void ask(() => lookForUpdate(key))}>
            {isAsking ? 'Checking…' : `Look for an update of ${name}…`}
          </Button>
        </>
      )}
    </div>
  )
}
