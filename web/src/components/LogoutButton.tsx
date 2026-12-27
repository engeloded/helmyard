import { useRouter } from '@tanstack/react-router'
import { LogOut } from 'lucide-react'
import { clearDrafts } from '@/components/advanced/commandDraft'
import { forgetOutboxes } from '@/components/chat/chatOutbox'
import { Button } from '@/components/ui/button'
import { logOut } from '@/api/client'
import { errorMessage } from '@/lib/errorMessage'
import type { ToastFn } from '@/routes/shellContext'
import { Tip } from '@/components/ui/tip'

/** Logs this browser out. Other browsers stay logged in. */
export function LogoutButton({ toast }: { toast: ToastFn }) {
  const router = useRouter()
  const leave = async () => {
    try {
      await logOut()
    } catch (error) {
      toast({ title: 'Log out failed', description: errorMessage(error), variant: 'destructive' })
      return
    }
    clearDrafts()
    forgetOutboxes()
    await router.navigate({ to: '/login', replace: true })
  }
  return (
    <Tip label="Log out">
      <Button
        variant="ghost"
        size="sm"
        className="min-tap-44 h-8 w-8 shrink-0 p-0 text-muted-foreground"
        aria-label="Log out"
        onClick={() => void leave()}
      >
        <LogOut aria-hidden="true" className="h-4 w-4" />
      </Button>
    </Tip>
  )
}
