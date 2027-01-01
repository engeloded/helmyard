import { useEffect, useState, type ReactNode } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { Bell, ChevronRight, X, CheckCheck, CircleCheck, CircleX, Eye, GitPullRequest, MonitorSmartphone } from 'lucide-react'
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
import { AlertSwitches } from '@/components/advanced/AlertSwitches'
import { useAlertSwitches } from '@/hooks/useAlertSwitches'
import { ServerTag } from '@/components/ServerLabel'
import { PushNotice } from '@/components/advanced/PushNotice'
import { usePushSubscription } from '@/hooks/usePushSubscription'
import { StateDot } from '@/components/StateDot'
import { answerView } from '@/lib/answerView'
import { LOOKS } from '@/lib/sessionState'
import { shownSwitches } from '@/lib/alertKinds'
import { pullPage } from '@/lib/pulls'
import type { ServerStatus } from '@/api/servers'
import type { AlertSwitch, Bell as BellItem, Wait } from '@/api/types'
import { formatRelative } from '@/lib/relativeTime'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/tip'

// NotificationBell holds the questions the daemon announced: the history of GET /api/notifications
// and, live, the /api/notifications/ws feed. Each links to its session.

interface Props {
  // className lets the shell tune the bell's header slot sizing.
  className?: string
  /** Changes when the daemon reconnects or what it can do changes, so that push is asked anew. */
  daemon?: string
  /** Whether pull requests are read, and when they last changed. */
  github?: 'off' | 'on'
  pulls?: string
  /** What waits for the user now, null while that is not known. */
  waits?: Wait[] | null
  /** The other servers, absent until they are known, and what this one is called beside them. */
  servers?: ServerStatus[]
  selfName?: string
}

export function NotificationBell({ className, daemon, github, pulls, waits, servers, selfName }: Props) {
  const [open, setOpen] = useState(false)
  const { items, unread, dismiss, clearAll } = useNotifications(open, waits, servers, pulls)
  // Close the sheet on any navigation — mirrors the same pathname effect
  // RootLayout uses for its own overlays. Without this, following a deep-link
  // out of the bell (e.g. "Open session") leaves the sheet open floating over
  // the destination route.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  useEffect(() => {
    setOpen(false)
  }, [pathname])

  // Held here, not by the line in the sheet: the daemon learns again of this device at each look.
  const push = usePushSubscription({ look: `${open}|${daemon}` })
  const alerts = useAlertSwitches(open)
  const [choosing, setChoosing] = useState(false)
  const questionsOff = alerts.switches?.some((one) => one.kind === 'question' && !one.on) ?? false

  // Amber only for what the user has to act on.
  const urgent = items.some((item) => item.asks !== 'message')

  return (
    <>
      <Tip label={unread > 0 ? `${unread} unread notification${unread === 1 ? '' : 's'}` : 'Notifications'}>
        <Button
          variant="ghost"
          size="sm"
          className={cn('relative h-8 w-8 shrink-0 p-0 min-tap-44', className)}
          aria-label={unread > 0 ? `Notifications (${unread} unread)` : 'Notifications'}
          aria-pressed={open}
          onClick={() => {
            setChoosing(false)
            setOpen(true)
          }}
        >
          <Bell className={cn('h-4 w-4', unread > 0 && (urgent ? 'text-warning-foreground animate-pulse' : 'text-news-text'))} />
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
      </Tip>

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
                <Bell className={cn('h-4 w-4 shrink-0', urgent ? 'text-warning-foreground' : 'text-muted-foreground')} />
                <SheetTitle className="text-base">Notifications</SheetTitle>
                {unread > 0 && (
                  <Badge variant={urgent ? 'warning' : 'news'} className="text-[10px]">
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
              What needs you, what has finished, what a usage or rate limit stopped and new devices, newest first.
            </SheetDescription>
          </SheetHeader>

          <PushNotice push={push} onLeave={() => setOpen(false)} />

          {alerts.switches ? (
            <button
              type="button"
              aria-expanded={choosing}
              onClick={() => setChoosing(!choosing)}
              className="min-tap-44 flex w-full items-center justify-between gap-2 border-b border-border px-4 py-3 text-left text-sm text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
            >
              <span>
                Notify me about: <strong className="font-semibold text-foreground">{summaryOf(shownSwitches(alerts.switches, github))}</strong>
              </span>
              <ChevronRight aria-hidden="true" className={cn('h-4 w-4 shrink-0 transition-transform', choosing && 'rotate-90')} />
            </button>
          ) : (
            alerts.error && <p className="border-b border-border px-3 py-1.5 text-xs text-muted-foreground">{alerts.error}</p>
          )}

          <div className="flex flex-1 flex-col overflow-y-auto px-3 py-3">
            {choosing && alerts.switches && (
              <div className="mb-4">
                <AlertSwitches {...alerts} github={github} rowClassName="py-3" />
              </div>
            )}
            {items.length === 0 ? (
              <EmptyState questionsOff={questionsOff} />
            ) : (
              <ul className="space-y-2" aria-label="Notification history">
                {items.map((n) => (
                  <NotificationItem
                    key={n.id}
                    item={n}
                    label={<ServerTag server={n.server ?? ''} servers={servers} selfName={selfName} className="text-[11px]" />}
                    onDismiss={() => void dismiss(n.id)}
                    onFollow={() => setOpen(false)}
                  />
                ))}
              </ul>
            )}
          </div>
        </SheetContent>
      </Sheet>
    </>
  )
}

/** How much of what can be told the user wants to hear. */
function summaryOf(switches: AlertSwitch[]): string {
  const on = switches.filter((one) => one.on).length
  if (on === switches.length) return 'everything'
  return on === 0 ? 'nothing' : `${on} of ${switches.length} kinds`
}

function EmptyState({ questionsOff }: { questionsOff: boolean }) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2 py-12 text-center text-muted-foreground">
      <Bell className="h-8 w-8 opacity-30" />
      <p className="text-sm">No notifications</p>
      <p className="text-xs opacity-70">
        {questionsOff ? 'Questions are turned off above.' : 'A question shows here until it is answered.'}
      </p>
    </div>
  )
}

// The bells of pull requests look as their rows on the page do.
const PULL_ICONS: Partial<Record<BellItem['asks'], [typeof Bell, string]>> = {
  pr_failed: [CircleX, 'text-destructive-text'],
  pr_ready: [CircleCheck, 'text-success'],
  pr_review: [Eye, 'text-primary'],
}

// NotificationItem is one question, with a link to its session and a button that dismisses it.
// The news of a new device leads to the list of devices instead.
function NotificationItem({ item, label, onDismiss, onFollow }: { item: BellItem; label: ReactNode; onDismiss: () => void; onFollow: () => void }) {
  const hasSession = !!item.ledger_id
  const isDevice = item.asks === 'new_device'
  // A pull request waits for nothing that only an answer ends, so its card is the usual one.
  const isPull = item.asks.startsWith('pr_')
  const pull = isPull ? pullPage(item.page) : undefined
  const tone = isPull ? 'text-foreground' : 'text-warning-foreground'
  const [PullIcon, pullTone] = PULL_ICONS[item.asks] ?? [GitPullRequest, tone]
  const Icon = isDevice ? MonitorSmartphone : isPull ? PullIcon : Bell
  const text = item.prompt || item.message

  const finished = item.asks === 'message'
  const loud = finished ? 'text-foreground' : tone

  const body = (
    <Card
      data-waits={(!finished && !isPull) || undefined}
      className={cn('transition-all', !finished && !isPull && 'border-warning bg-warning-soft')}
    >
      <CardContent className="px-3 py-2.5 space-y-1">
        <div className="flex items-start justify-between gap-2">
          <div className="flex items-center gap-1.5 min-w-0">
            {finished ? <StateDot {...LOOKS.finished} /> : <Icon aria-hidden="true" className={cn('h-3.5 w-3.5 shrink-0', isPull ? pullTone : tone, !isPull && 'animate-pulse')} />}
            <span className={cn('truncate text-xs font-semibold', loud)}>{item.title || (finished ? 'Finished' : 'Needs you')}</span>
          </div>
          <Tip label="Dismiss notification">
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
          </Tip>
        </div>

        {/* The actual prompt / message — the user-visible reason for the ping. */}
        {text && (
          <p dir="auto" className={cn('text-sm [overflow-wrap:anywhere]', loud)}>
            {text}
          </p>
        )}

        {item.cwd && (
          <p className="text-[11px] font-mono text-muted-foreground truncate">{item.cwd}</p>
        )}
        <div className="flex items-center justify-between gap-2 pt-0.5">
          <span className="flex min-w-0 items-center gap-2 text-[10px] text-muted-foreground">
            <span className="shrink-0">{formatRelative(item.timestamp)}</span>
            {label}
          </span>
          {(hasSession || isDevice || pull) && (
            <span className={cn('shrink-0 text-[10px] underline-offset-2 hover:underline', loud)}>
              {pull ? 'Open pull request' : isDevice ? 'Show devices' : 'Open session'}
            </span>
          )}
        </div>
      </CardContent>
    </Card>
  )

  if (pull) {
    return (
      <li>
        <Link to="/pulls" search={{ pr: pull }} onClick={onFollow} className="block transition hover:opacity-90" title="Open pull request">
          {body}
        </Link>
      </li>
    )
  }

  if (isDevice) {
    return (
      <li>
        {/* The sheet closes by itself only when the page changes, which it may not here. */}
        <Link to="/settings/$section" params={{ section: 'remote' }} onClick={onFollow} className="block transition hover:opacity-90">
          {body}
        </Link>
      </li>
    )
  }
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
