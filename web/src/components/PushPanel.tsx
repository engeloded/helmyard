import { Smartphone } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { usePushSubscription } from '@/hooks/usePushSubscription'
import { macNotificationHint } from '@/lib/macNotifications'
import { cn } from '@/lib/utils'

/** What state push to this device is in, in one line, when it can be turned on. */
function stateOf(isSubscribed: boolean): string {
  if (isSubscribed) return 'On for this device.'
  return typeof Notification !== 'undefined' && Notification.permission === 'default'
    ? 'Not on yet: the browser has not been asked for permission.'
    : 'Not on yet: this device is not subscribed.'
}

// PushPanel turns push to this device on and off, in the bell, the settings and the setup. It
// shows the real state, and where push cannot be, why.
export function PushPanel({ look, className }: { look?: unknown; className?: string }) {
  return <PushView push={usePushSubscription({ look })} className={className} />
}

/** The same, for who keeps the state while the block is not shown. */
export function PushView({ push, className }: { push: ReturnType<typeof usePushSubscription>; className?: string }) {
  if (!push.available && !push.reason) return null
  const isSubscribed = push.status === 'subscribed'
  const isBusy = push.status === 'subscribing'
  const onMac = macNotificationHint()
  return (
    <div className={cn('flex flex-col gap-1', className)}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 min-w-0">
          <Smartphone className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          <span className="text-xs text-muted-foreground">
            {isSubscribed ? 'Push enabled' : 'Push to this device'}
          </span>
        </div>
        <Button
          variant={isSubscribed ? 'outline' : 'secondary'}
          size="sm"
          className="min-tap-44 h-7 gap-1 px-2 text-xs"
          disabled={isBusy || !push.available}
          aria-label={isSubscribed ? 'Disable push notifications' : 'Enable push notifications'}
          aria-pressed={isSubscribed}
          title={isSubscribed ? 'Disable push' : 'Enable push (works with the tab closed)'}
          onClick={() => {
            if (isSubscribed) {
              void push.disable()
            } else {
              void push.enable()
            }
          }}
        >
          {isBusy ? '…' : isSubscribed ? 'Disable' : 'Enable'}
        </Button>
      </div>
      {push.available ? (
        <p className="text-[11px] text-muted-foreground">{stateOf(isSubscribed)}</p>
      ) : (
        <p className="text-[11px] text-warning-foreground">{push.reason}</p>
      )}
      {!isSubscribed && push.available && onMac && <p className="text-[11px] text-muted-foreground">{onMac}</p>}
      {isSubscribed && push.lastError && (
        <p className="text-[11px] text-destructive-text" role="alert">
          The last notification to this device did not arrive: {push.lastError}.
        </p>
      )}
      {isSubscribed && (
        <>
          <Button variant="ghost" size="sm" className="min-tap-44 h-7 self-start px-2 text-xs" onClick={() => void push.test()}>
            Send a test notification
          </Button>
          {push.sent && (
            <p className="text-[11px] text-muted-foreground" role="status">
              {push.sent}
            </p>
          )}
          {onMac && <p className="text-[11px] text-muted-foreground">Nothing arrived? {onMac}</p>}
          <details className="text-[11px] text-muted-foreground">
            <summary className="cursor-pointer">{onMac ? 'More to check' : 'Nothing shows?'}</summary>
            <p>
              {onMac && 'On this Mac: choose Banners or Alerts there, and turn Focus off. '}
              In Chrome: the icon left of the address, Site settings, Notifications, Allow. On an iPhone or iPad: Settings → Notifications → the app.
            </p>
          </details>
        </>
      )}
      {push.error && (
        <p className="text-[11px] text-destructive-text" role="alert">
          {push.error}
        </p>
      )}
    </div>
  )
}
