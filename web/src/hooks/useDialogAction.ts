import { useState } from 'react'
import { errorMessage } from '@/lib/errorMessage'

/** useDialogAction runs the action of a dialog and keeps why it failed, so that the dialog
 *  can say so and stay open. Escape, the X and a click outside close it through `onOpenChange`,
 *  but not while the action runs: its failure would then be told to nobody. */
export function useDialogAction(onClose: () => void) {
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const run = async (action: () => Promise<void>) => {
    setPending(true)
    setError(null)
    try {
      await action()
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setPending(false)
    }
  }
  const onOpenChange = (open: boolean) => {
    if (!open && !pending) onClose()
  }
  /** What failed was about something that the user has changed since. */
  const clearError = () => setError(null)
  return { pending, error, clearError, run, onOpenChange }
}
