import { useEffect, useState } from 'react'
import { getRemote } from '@/api/client'
import type { RemoteStatus } from '@/api/remote'
import { ClosePlainAddress } from '@/components/remote/ClosePlainAddress'
import { useShell } from '@/routes/shellContext'

const STORAGE_KEY = 'sessionbay-close-plain-dismissed'

/** The offer on Home, until "Not now". The daemon is asked once a visit, and not after that. */
export function HomeClosePlain() {
  const { toast } = useShell()
  const [hidden, setHidden] = useState(() => window.localStorage.getItem(STORAGE_KEY) === '1')
  const [status, setStatus] = useState<RemoteStatus | null>(null)
  useEffect(() => {
    if (hidden) return
    let gone = false
    // A page that cannot ask has nothing to offer, and says nothing of it.
    Promise.resolve()
      .then(() => getRemote())
      .then(
        (now) => !gone && setStatus(now),
        () => {},
      )
    return () => {
      gone = true
    }
  }, [hidden])
  if (hidden || !status) return null
  const dismiss = () => {
    window.localStorage.setItem(STORAGE_KEY, '1')
    setHidden(true)
  }
  return <ClosePlainAddress status={status} toast={toast} onDismiss={dismiss} />
}
