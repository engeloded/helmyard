import { useRouter } from '@tanstack/react-router'
import { clearDrafts } from '@/components/advanced/commandDraft'
import { forgetOutboxes } from '@/components/chat/chatOutbox'
import { logOut } from '@/api/client'
import { forgetTyped } from '@/lib/tasks/origins'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'

/** Logs this browser out. Other browsers stay logged in. */
export function useLogout(toast: ToastFn) {
  const router = useRouter()
  return async () => {
    try {
      await logOut()
    } catch (error) {
      toast({ title: 'Log out failed', description: errorMessage(error), variant: 'destructive' })
      return
    }
    clearDrafts()
    forgetOutboxes()
    forgetTyped()
    await router.navigate({ to: '/login', replace: true })
  }
}
