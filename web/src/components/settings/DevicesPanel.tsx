import { useState } from 'react'
import { Pencil } from 'lucide-react'
import { endLogin, getLogins, renameLogin } from '@/api/client'
import { APIError, type Login } from '@/api/types'
import { DialogError } from '@/components/DialogError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import { useDialogAction } from '@/hooks/useDialogAction'
import { useLogout } from '@/hooks/useLogout'
import { usePolled } from '@/hooks/usePolled'
import { sortLogins, usedWords } from '@/lib/devices'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'

const EVERY_MS = 30_000

/** A name is what some browser sent: shown as text, and kept from turning the words around it. */
const nameOf = (login: Login) => login.name || 'Unknown browser'
const isGone = (error: unknown) => error instanceof APIError && error.status === 404
const day = (iso: string) => new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' })

function NameEditor({ login, onDone, toast }: { login: Login; onDone: (changed: boolean) => void; toast: ToastFn }) {
  const [draft, setDraft] = useState(login.name)
  const [saving, setSaving] = useState(false)
  const save = async () => {
    const name = draft.trim()
    if (!name || name === login.name) return onDone(false)
    setSaving(true)
    try {
      await renameLogin(login.id, name)
      onDone(true)
    } catch (error) {
      if (isGone(error)) {
        toast({ title: 'That login is gone already', variant: 'warning' })
        return onDone(true)
      }
      toast({ title: 'Rename failed', description: errorMessage(error), variant: 'destructive' })
      setSaving(false)
    }
  }
  return (
    <Input
      autoFocus
      dir="auto"
      maxLength={60}
      value={draft}
      readOnly={saving}
      onChange={(event) => setDraft(event.target.value)}
      onKeyDown={(event) => {
        if (event.key === 'Enter') {
          event.preventDefault()
          void save()
        } else if (event.key === 'Escape') {
          event.preventDefault()
          onDone(false)
        }
      }}
      onBlur={() => {
        if (!saving) onDone(false)
      }}
      aria-label="Name of this login"
      className="min-tap-44 h-9"
    />
  )
}

function EndDialog({ login, onClose, onEnded, toast }: { login: Login; onClose: () => void; onEnded: () => void; toast: ToastFn }) {
  const { pending, error, run, onOpenChange } = useDialogAction(onClose)
  const leave = useLogout(toast)
  const end = () =>
    run(async () => {
      // This browser goes as with the Log out button, which also forgets what it kept.
      if (login.current) await leave()
      else {
        try {
          await endLogin(login.id)
        } catch (failure) {
          if (!isGone(failure)) throw failure
        }
        onEnded()
      }
      onClose()
    })
  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="[overflow-wrap:anywhere]">
            Log out <bdi>{nameOf(login)}</bdi>?
          </DialogTitle>
          <DialogDescription>
            {login.current
              ? 'This logs this browser out. To come back, it needs a new login code.'
              : 'It loses its connections and its alerts at once. To come back, it needs a new login code.'}
          </DialogDescription>
        </DialogHeader>
        <DialogError title="Log out failed" error={error} />
        <DialogFooter>
          <Button variant="outline" className="min-tap-44" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button variant="destructive" className="min-tap-44" onClick={() => void end()} disabled={pending}>
            Log out
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The browsers that are logged in, and the way to end each. */
export function DevicesPanel({ toast }: { toast: ToastFn }) {
  const { data, error, reload } = usePolled('devices', '', EVERY_MS, getLogins)
  const [renaming, setRenaming] = useState('')
  const [ending, setEnding] = useState<Login>()
  return (
    <section aria-label="Devices">
      <h3 className="mb-2 px-1.5 text-sm font-semibold">Devices</h3>
      <div className="glass rounded-[1.375rem] px-4">
        {error && (
          <p role="alert" className="break-words py-3 text-sm text-destructive-text">
            The devices could not be read: {error}
          </p>
        )}
        {!data && !error && <p className="animate-pulse py-3 text-sm text-muted-foreground">Loading the devices…</p>}
        {data && (
          <ul aria-label="Devices" className="divide-y divide-border">
            {sortLogins(data).map((login) => (
              <li key={login.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
                <div className="min-w-0 flex-1 basis-48">
                  {renaming === login.id ? (
                    <NameEditor
                      login={login}
                      toast={toast}
                      onDone={(changed) => {
                        setRenaming('')
                        if (changed) reload()
                      }}
                    />
                  ) : (
                    <p className="flex flex-wrap items-center gap-x-2 text-sm font-medium">
                      <bdi className="min-w-0 [overflow-wrap:anywhere]">{nameOf(login)}</bdi>
                      {login.current && (
                        <span className="shrink-0 rounded-full border border-primary/50 bg-primary/10 px-1.5 text-[11px] leading-[1.125rem]">This device</span>
                      )}
                    </p>
                  )}
                  <p className="text-xs text-muted-foreground">
                    {usedWords(login)} · First logged in {day(login.created_at)}
                  </p>
                </div>
                <div className="ml-auto flex shrink-0 items-center gap-1">
                  <Tip label="Rename">
                    <Button variant="ghost" size="sm" className="min-tap-44 h-9 w-9 p-0 text-muted-foreground" aria-label={`Rename ${nameOf(login)}`} onClick={() => setRenaming(login.id)}>
                      <Pencil aria-hidden="true" className="h-4 w-4" />
                    </Button>
                  </Tip>
                  <Button variant="outline" size="sm" className="min-tap-44" aria-label={`Log out ${nameOf(login)}`} onClick={() => setEnding(login)}>
                    Log out
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
      <p className="mt-2 px-1.5 text-xs text-muted-foreground">
        A login can do everything that you can do on this computer, so end those that you do not know. <code className="font-mono">helmyard logout</code> ends all of them.
      </p>
      {ending && <EndDialog login={ending} toast={toast} onClose={() => setEnding(undefined)} onEnded={reload} />}
    </section>
  )
}
