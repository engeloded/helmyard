import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import type { PushSubscriptionState } from '@/hooks/usePushSubscription'
import { cn } from '@/lib/utils'

/** What push needs from the user that only the Settings can show, if anything. */
function troubleOf({ obstacle, status, lastError }: PushSubscriptionState): string {
  if (obstacle === 'blocked') return 'Notifications are blocked for this site.'
  if (obstacle === 'restart') return 'Web push needs a restart.'
  return status === 'subscribed' && lastError ? 'The last push to this device did not arrive.' : ''
}

// PushNotice is the bell's one line about push, with one action. It says nothing while push
// works, is turned off, or cannot be had here.
export function PushNotice({ push, onLeave }: { push: PushSubscriptionState; onLeave: () => void }) {
  const trouble = troubleOf(push)
  const canEnable = push.available && push.status !== 'subscribed'
  if (!trouble && !canEnable) return null
  const failure = canEnable ? push.error : ''
  return (
    <div className="flex items-center justify-between gap-2 border-b border-border px-3 py-1.5">
      <p className={cn('min-w-0 text-muted-foreground', trouble || failure ? 'text-sm' : 'text-xs')} role={failure ? 'alert' : undefined}>
        {trouble || failure || 'Push is off on this device.'}
      </p>
      {trouble ? (
        <Link to="/settings/$section" params={{ section: 'notifications' }} onClick={onLeave} className="min-tap-44 inline-flex shrink-0 items-center text-xs underline underline-offset-2">
          Fix in Settings
        </Link>
      ) : (
        <Button
          variant="secondary"
          size="sm"
          className="min-tap-44 h-7 shrink-0 px-2 text-xs"
          disabled={push.status === 'subscribing'}
          aria-label="Enable push notifications"
          onClick={() => void push.enable()}
        >
          {push.status === 'subscribing' ? '…' : 'Enable'}
        </Button>
      )}
    </div>
  )
}
