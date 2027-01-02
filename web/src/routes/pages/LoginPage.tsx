import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { useRouter } from '@tanstack/react-router'
import { logIn } from '@/api/client'
import { APIError } from '@/api/types'
import { Cove } from '@/components/Cove'
import { canScan, ScanCode } from '@/components/login/ScanCode'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { usePageTitle } from '@/hooks/usePageTitle'
import { takeRememberedPage } from '@/lib/afterLogin'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { deviceName } from '@/lib/deviceName'
import { errorMessage } from '@/lib/errorMessage'
import { runsInstalled } from '@/lib/installHelp'
import { isCommonName } from '@/lib/loginAddress'

/** The code of a login link. It is in the fragment, which reaches no server and no log. */
const codeOfLink = () => new URLSearchParams(window.location.hash.slice(1)).get('code') ?? ''

function refusal(error: unknown): string {
  if (error instanceof APIError && error.status === 401) return 'That code is wrong, used or too old. Run "sessionbay login" for a new one.'
  if (error instanceof APIError && error.status === 429) return 'Too many wrong codes. Wait a minute and try again.'
  return errorMessage(error)
}

export function LoginPage() {
  const router = useRouter()
  const [code, setCode] = useState(codeOfLink)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  usePageTitle('Log in')
  // A phone or a tablet, which can be held up to the screen that shows the code. A narrow window counts too.
  const handheld = useCoarsePointer()
  // After a scan the next thing to do is to press it.
  const logInButton = useRef<HTMLButtonElement>(null)
  const focusLogIn = useCallback(() => logInButton.current?.focus(), [])
  const scanned = useCallback((found: string) => {
    setCode(found)
    setError('')
  }, [])

  // The code leaves the address, and with it the history, at once. A link that is opened in a tab
  // with this page changes only the fragment: the browser loads nothing anew.
  useEffect(() => {
    const takeCode = () => {
      const linked = codeOfLink()
      if (linked) {
        setCode(linked)
        setError('')
      }
      if (window.location.hash) window.history.replaceState(window.history.state, '', window.location.pathname)
    }
    takeCode()
    window.addEventListener('hashchange', takeCode)
    return () => window.removeEventListener('hashchange', takeCode)
  }, [])

  // Only the button logs in: a link alone, as a preview would follow it, spends no code.
  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      await logIn(code.trim(), deviceName(navigator.userAgent, navigator.maxTouchPoints, runsInstalled()))
      await router.navigate({ to: takeRememberedPage(), replace: true })
    } catch (failure) {
      setError(refusal(failure))
      setBusy(false)
    }
  }

  return (
    <main className="flex min-h-full w-full items-center justify-center atmosphere cove-arrival p-4 text-foreground">
      {/* Nobody is logged in here, so no session is known. */}
      <Cove boats={2} running={0} />
      <Card className="w-full max-w-sm">
        <CardContent className="space-y-4 p-6">
          <img src="/icons/icon-192.png" alt="" width="52" height="52" className="size-13" />
          <h1 className="font-display text-2xl leading-tight">Log in to SessionBay</h1>
          {isCommonName(window.location.hostname) ? (
            <p role="note" className="text-sm text-warning-foreground">
              A code does not work at this address, {window.location.hostname}, unless your configuration allows it. Run{' '}
              <code className="font-mono">sessionbay login</code> on the machine that runs SessionBay, and open the whole link it prints.
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">
              Run <code className="font-mono text-foreground">sessionbay login</code> on the machine that runs SessionBay. Open the
              link it prints, or type the code here. On a device that is logged in, a code can also be made in Settings, under
              Remote access.
            </p>
          )}
          {handheld && canScan() && (
            <>
              <ScanCode onCode={scanned} onFilled={focusLogIn} />
              <div className="flex items-center gap-3 text-xs text-muted-foreground">
                <span aria-hidden="true" className="h-px flex-1 bg-border" />
                or
                <span aria-hidden="true" className="h-px flex-1 bg-border" />
              </div>
            </>
          )}
          <form onSubmit={(event) => void submit(event)} className="space-y-3">
            <div className="space-y-1">
              <Label htmlFor="login-code">Login code</Label>
              <Input
                id="login-code"
                value={code}
                onChange={(event) => setCode(event.target.value)}
                autoComplete="one-time-code"
                autoCapitalize="characters"
                spellCheck={false}
                className="min-tap-44 font-mono"
              />
            </div>
            {error && <p role="alert" className="text-sm text-destructive-text">{error}</p>}
            <Button ref={logInButton} type="submit" className="min-tap-44 w-full" disabled={busy || !code.trim()}>
              Log in
            </Button>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}
