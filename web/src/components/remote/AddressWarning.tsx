import { useState } from 'react'
import { lookAtRemote } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { errorMessage } from '@/lib/errorMessage'
import { isClosed } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { Alert } from '@/components/ui/alert'

/** What is wrong with the address in force. A public one is closed by the daemon until that is undone. */
export function AddressWarning({ status, toast, reload }: { status: RemoteStatus; toast: ToastFn; reload: () => void }) {
  const [looking, setLooking] = useState(false)
  if (!status.warning) return null
  const look = async () => {
    setLooking(true)
    try {
      await lookAtRemote()
    } catch (error) {
      toast({ title: 'SessionBay could not look again', description: errorMessage(error), variant: 'destructive' })
    }
    setLooking(false)
    reload()
  }
  return (
    <Alert size="compact" className="space-y-2 text-foreground">
      <p className="font-semibold text-destructive-text">{isClosed(status) ? 'This address is closed' : 'Something is wrong with this address'}</p>
      <p>{status.warning}.</p>
      <Button variant="outline" className="min-tap-44" disabled={looking} onClick={() => void look()}>
        Look again
      </Button>
    </Alert>
  )
}
