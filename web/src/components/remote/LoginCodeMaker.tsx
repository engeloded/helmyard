import { useEffect, useRef, useState } from 'react'
import { makeLoginCode } from '@/api/client'
import type { LoginCode } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { codeEnds } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { LoginCodeCard } from './LoginCodeCard'

/** refocus: the focus was on the code as it went, so it goes to the button that makes the next one. */
type Held = { code: LoginCode; ends: number } | { expired: true; refocus: boolean } | null

/** The button that makes a code, and the code while it is good. The code is a secret for these
 *  minutes: it is in this state and nowhere else, and goes with it. */
export function LoginCodeMaker({ origin, toast }: { origin: string; toast: ToastFn }) {
  const [held, setHeld] = useState<Held>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const make = async () => {
    setBusy(true)
    setError('')
    try {
      const code = await makeLoginCode(origin)
      if (!gone.current) setHeld({ code, ends: codeEnds(code.expires_at, Date.now()) })
    } catch (failure) {
      if (!gone.current) setError(errorMessage(failure))
    } finally {
      if (!gone.current) setBusy(false)
    }
  }

  if (held && 'code' in held) return <LoginCodeCard code={held.code} ends={held.ends} onExpired={(refocus) => setHeld({ expired: true, refocus })} toast={toast} />
  return (
    <div className="space-y-2">
      {held && <p role="status">The code has expired.</p>}
      {error && (
        <p role="alert" className="break-words text-destructive-text">
          No code was made: {error}
        </p>
      )}
      <Button className="min-tap-44" disabled={busy} autoFocus={held?.refocus} onClick={() => void make()}>
        {held ? 'Show a new code' : 'Show a login code'}
      </Button>
    </div>
  )
}
