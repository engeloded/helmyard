import { useState, useCallback } from 'react'

export interface ToastMessage {
  id: string
  title: string
  description?: string
  variant?: 'default' | 'destructive' | 'warning'
  // Optional action button (rendered as a ToastAction) — e.g. the PWA update
  // prompt's "Reload". Kept optional so every existing call site (none of
  // which pass one today) is unaffected.
  action?: { label: string; onClick: () => void }
  // A page elsewhere that says more, opened beside this one.
  link?: { label: string; href: string }
  // A second button that only closes it, such as "Later".
  decline?: string
  // The user closed it, or took its action.
  onDismiss?: () => void
  // Stays until the user dismisses it, for a prompt that is easy to miss. An error always does.
  sticky?: boolean
  // Says the same thing as an earlier toast with this key, and takes its place.
  key?: string
}

let toastIdCounter = 0

export function useToast() {
  const [toasts, setToasts] = useState<ToastMessage[]>([])

  const toast = useCallback((msg: Omit<ToastMessage, 'id'>) => {
    const id = msg.key ?? String(++toastIdCounter)
    setToasts((prev) => [...prev.filter((t) => t.id !== id), { ...msg, id }])
    if (!msg.sticky && msg.variant !== 'destructive') {
      setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id))
      }, 5000)
    }
  }, [])

  const dismiss = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id))
  }, [])

  return { toasts, toast, dismiss }
}
