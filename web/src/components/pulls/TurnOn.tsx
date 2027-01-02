import { useState } from 'react'
import { connectGitHub } from '@/api/client'
import type { PullList } from '@/api/types'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'

export const ASKS_GITHUB = 'Shows your open pull requests and which failed or can be merged. SessionBay asks GitHub through gh, with the login it has on this machine, and stores no token.'

/** Turns the reading of GitHub on or off, and hands the daemon's answer to whoever shows the list. */
export function GitHubButton({ on, take }: { on: boolean; take: (read: () => Promise<PullList>) => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const [failure, setFailure] = useState('')
  const turn = async () => {
    setBusy(true)
    setFailure('')
    await take(async () => {
      try {
        return await connectGitHub(!on)
      } catch (error) {
        setFailure(errorMessage(error))
        throw error
      }
    })
    setBusy(false)
  }
  return (
    <>
      <Button variant={on ? 'outline' : 'default'} className="min-tap-44" disabled={busy} onClick={() => void turn()}>
        {on ? 'Turn off' : 'Turn on'}
      </Button>
      {failure && (
        <p role="alert" className="break-words text-sm text-destructive-text">
          {failure}
        </p>
      )}
    </>
  )
}
