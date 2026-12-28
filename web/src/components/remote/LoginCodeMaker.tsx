import { useEffect, useRef, useState } from 'react'
import { makeLoginCode } from '@/api/client'
import type { LoginCode } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { codeEnds } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { LoginCodeCard } from './LoginCodeCard'

type Held = { code: LoginCode; ends: number } | 'expired' | null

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

  if (held && held !== 'expired') return <LoginCodeCard code={held.code} ends={held.ends} onExpired={() => setHeld('expired')} toast={toast} />
  return (
    <div className="space-y-2">
      {held === 'expired' && <p role="status">The code has expired.</p>}
      {error && (
        <p role="alert" className="break-words text-destructive-text">
          No code was made: {error}
        </p>
      )}
      <Button className="min-tap-44" disabled={busy} onClick={() => void make()}>
        {held === 'expired' ? 'Show a new code' : 'Show a login code'}
      </Button>
    </div>
  )
}
