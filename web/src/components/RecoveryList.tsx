import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { DialogError } from '@/components/DialogError'
import { Button } from '@/components/ui/button'
import { killSession, listRecovery, resumeSession } from '@/api/client'
import type { RecoveryItem } from '@/api/types'
import { useDialogAction } from '@/hooks/useDialogAction'
import { errorMessage } from '@/lib/errorMessage'
import { sessionLabel } from '@/lib/sessionName'

/** The sessions that did not come back after a reboot, or whose agent crashed. The list is read
 *  again when `stamp` changes. */
export function RecoveryList({ stamp, onChanged }: { stamp: string; onChanged: () => void }) {
  const [items, setItems] = useState<RecoveryItem[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let left = false
    listRecovery().then(
      (list) => {
        if (left) return
        setItems(list)
        setError('')
      },
      (failure: unknown) => !left && setError(errorMessage(failure)),
    )
    return () => {
      left = true
    }
  }, [stamp])

  return (
    <div className="space-y-3">
      <DialogError title="The list could not be read" error={error || null} />
      {!items && !error && <p className="animate-pulse py-10 text-center text-sm text-muted-foreground">Loading…</p>}
      {items?.length === 0 && <p className="py-10 text-center text-sm text-muted-foreground">Nothing waits to be recovered.</p>}
      {items && items.length > 0 && (
        <ul className="grid items-start gap-3 md:grid-cols-2">
          {items.map((item) => (
            <RecoveryRow key={item.session.id} item={item} onChanged={onChanged} />
          ))}
        </ul>
      )}
    </div>
  )
}

function RecoveryRow({ item, onChanged }: { item: RecoveryItem; onChanged: () => void }) {
  const { pending, error, run } = useDialogAction(() => {})
  const { session } = item
  const name = sessionLabel(session)
  const act = (action: (id: string) => Promise<unknown>) =>
    run(async () => {
      await action(session.id)
      onChanged()
    })
  return (
    <li className="glass min-w-0 space-y-1 rounded-[1.375rem] px-4 py-3.5" aria-label={name}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Link
          to="/sessions/$sessionId"
          params={{ sessionId: session.id }}
          className="inline-flex min-w-0 min-tap-44 items-center text-sm font-semibold underline-offset-2 hover:underline"
        >
          <span className="truncate">{name}</span>
        </Link>
        <div className="ml-auto flex gap-1">
          {session.resumable && (
            <Button size="sm" className="min-tap-44 h-8" disabled={pending} onClick={() => void act(resumeSession)}>
              Resume
            </Button>
          )}
          <Button size="sm" variant="outline" className="min-tap-44 h-8" disabled={pending} onClick={() => void act(killSession)}>
            Dismiss
          </Button>
        </div>
      </div>
      <p className="break-words text-sm">{item.reason}</p>
      <p className="break-all text-xs text-muted-foreground">
        {item.after_reboot ? 'closed by a reboot' : 'ended on its own'}
        {item.waiting && ', may still be reopened by itself'} · {session.agent} · {session.cwd}
      </p>
      <DialogError title="It failed" error={error} />
    </li>
  )
}
