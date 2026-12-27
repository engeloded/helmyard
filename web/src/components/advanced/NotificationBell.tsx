import { useEffect, useState } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { Bell, X, CheckCheck, Smartphone } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useNotifications } from '@/hooks/useNotifications'
import { usePushSubscription } from '@/hooks/usePushSubscription'
import { answerView } from '@/lib/answerView'
import type { Bell as BellItem } from '@/api/types'
import { formatRelative } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'

// NotificationBell holds the questions the daemon announced: the history of GET /api/notifications
// and, live, the /api/notifications/ws feed. Each links to its session.

interface Props {
  // className lets the shell tune the bell's header slot sizing.
  className?: string
}

export function NotificationBell({ className }: Props) {
  const [open, setOpen] = useState(false)
  const { items, unread, dismiss, clearAll } = useNotifications(open)
  // Close the sheet on any navigation — mirrors the same pathname effect
  // RootLayout uses for its own overlays. Without this, following a deep-link
  // out of the bell (e.g. "Open session") leaves the sheet open floating over
  // the destination route.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  useEffect(() => {
    setOpen(false)
  }, [pathname])
  const push = usePushSubscription()

  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        className={cn('relative h-8 w-8 shrink-0 p-0 min-tap-44', className)}
        aria-label={unread > 0 ? `Notifications (${unread} unread)` : 'Notifications'}
        aria-pressed={open}
        title={unread > 0 ? `${unread} unread notification${unread === 1 ? '' : 's'}` : 'Notifications'}
        onClick={() => setOpen(true)}
      >
        <Bell className={cn('h-4 w-4', unread > 0 && 'text-warning-foreground animate-pulse')} />
        {unread > 0 && (
          <span
            aria-hidden="true"
            className={cn(
              'absolute -right-0.5 -top-0.5 flex h-4 min-w-[1rem] items-center justify-center rounded-full bg-primary px-1 text-[10px] font-semibold leading-none text-primary-foreground',
              unread > 9 && 'px-1.5',
            )}
          >
            {unread > 99 ? '99+' : unread}
          </span>
        )}
      </Button>

      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="right" className="w-full max-w-md flex flex-col gap-0 p-0">
          {/* pr-16: this header's own px-4 (16px) overrides SheetHeader's default
              pr-10 clearance (tailwind-merge lets a later `px-*`/`pr-*` win the
              padding-right slot), so it must restate enough right-side clearance
              itself for the absolutely-positioned min-tap-44 Close button — this
              row's "N unread" badge + title can otherwise render under it. This
              SheetContent is also `p-0` (no outer content padding, unlike
              dialog.tsx's `p-6`), so the button's ~52px footprint (right-2 inset +
              44px width) is measured straight from the panel edge — pr-16 (64px)
              clears it with a buffer, matching DialogHeader's clearance margin. */}
          <SheetHeader className="px-4 py-3 pr-16 border-b border-border">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <Bell className="h-4 w-4 shrink-0 text-warning-foreground" />
                <SheetTitle className="text-base">Notifications</SheetTitle>
                {unread > 0 && (
                  <Badge variant="warning" className="text-[10px]">
                    {unread} unread
                  </Badge>
                )}
              </div>
              {items.length > 0 && (
                <Button
                  variant="ghost"
                  size="sm"
                  className="min-tap-44 h-7 shrink-0 gap-1 px-2 text-xs"
                  aria-label="Clear all notifications"
                  title="Clear all"
                  onClick={() => void clearAll()}
                >
                  <CheckCheck className="h-3.5 w-3.5" />
                  Clear all
                </Button>
              )}
            </div>
            <SheetDescription className="sr-only">
              What waited for you and what a usage limit paused, newest first.
            </SheetDescription>
          </SheetHeader>

          {push.available && (
            <PushControl push={push} />
          )}
          {!push.available && push.reason && (
            <p className="border-b border-border px-3 py-2.5 text-xs text-muted-foreground">{push.reason}</p>
          )}

          <div className="flex-1 overflow-y-auto px-3 py-3">
            {items.length === 0 ? (
              <EmptyState />
            ) : (
              <ul className="space-y-2" aria-label="Notification history">
                {items.map((n) => (
                  <NotificationItem key={n.id} item={n} onDismiss={() => void dismiss(n.id)} />
                ))}
              </ul>
            )}
          </div>
        </SheetContent>
      </Sheet>
    </>
  )
}

// PushControl turns push to this device on and off. It is shown only when the daemon and the
// browser can do it.
export function PushControl({ push }: { push: ReturnType<typeof usePushSubscription> }) {
  const isSubscribed = push.status === 'subscribed'
  const isBusy = push.status === 'subscribing'
  return (
    <div className="flex flex-col gap-1 border-b border-border px-3 py-2.5">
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
          disabled={isBusy}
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
      {push.error && (
        <p className="text-[11px] text-destructive-text" role="alert">
          {push.error}
        </p>
      )}
    </div>
  )
}

function EmptyState() {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 py-12 text-center text-muted-foreground">
      <Bell className="h-8 w-8 opacity-30" />
      <p className="text-sm">No notifications yet</p>
      <p className="text-xs opacity-70">
        The bell shows a question once, when a session needs you.
      </p>
    </div>
  )
}

// NotificationItem is one question, with a link to its session and a button that dismisses it.
function NotificationItem({ item, onDismiss }: { item: BellItem; onDismiss: () => void }) {
  const hasSession = !!item.ledger_id

  const body = (
    <Card
      className="border-warning bg-warning-soft transition-all"
    >
      <CardContent className="px-3 py-2.5 space-y-1">
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-1.5 min-w-0">
            <Bell className="h-3.5 w-3.5 text-warning-foreground animate-pulse" />
            <span className="truncate text-xs font-semibold text-warning-foreground">{item.title || 'Needs you'}</span>
          </div>
          <button
            type="button"
            onClick={(e) => {
              e.preventDefault()
              e.stopPropagation()
              onDismiss()
            }}
            aria-label={`Dismiss notification ${item.id}`}
            className="min-tap-44 inline-flex shrink-0 items-center justify-center rounded-sm text-muted-foreground transition hover:text-foreground focus:outline-none focus:ring-2 focus:ring-ring"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        {/* The actual prompt / message — the user-visible reason for the ping. */}
        <p className="text-sm text-warning-foreground [overflow-wrap:anywhere]">
          {item.prompt || item.message}
        </p>

        {item.cwd && (
          <p className="text-[11px] font-mono text-muted-foreground truncate">{item.cwd}</p>
        )}
        <div className="flex items-center justify-between gap-2 pt-0.5">
          <span className="text-[10px] text-muted-foreground">{formatRelative(item.timestamp)}</span>
          {hasSession && (
            <span className="text-[10px] text-warning-foreground underline-offset-2 hover:underline">
              Open session
            </span>
          )}
        </div>
      </CardContent>
    </Card>
  )

  if (hasSession) {
    return (
      <li>
        <Link
          to="/sessions/$sessionId"
          params={{ sessionId: item.ledger_id! }}
          search={answerView(item)}
          className="block transition hover:opacity-90"
          title="Open session detail"
        >
          {body}
        </Link>
      </li>
    )
  }
  return <li>{body}</li>
}
