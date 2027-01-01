import { LogOut } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { useLogout } from '@/hooks/useLogout'
import type { ToastFn } from '@/routes/shellContext'

/** Logs this browser out. */
export function LogoutButton({ toast }: { toast: ToastFn }) {
  const leave = useLogout(toast)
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
