import { useState, type KeyboardEvent, type ReactNode } from 'react'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { useBackLayer } from '@/lib/backLayers'
import { useIsMobile } from '@/lib/useIsMobile'

interface ChatListProps {
  title: string
  /** For a screen reader. */
  says: string
  /** Nothing in the list takes the focus, so the list does, to be scrolled with the keys. */
  readOnly?: boolean
  onClose: () => void
  /** The rows. */
  children: ReactNode
}

/** ChatList opens from the row above the message box: there on a computer, in a sheet on a phone. */
export function ChatList({ title, says, readOnly, onClose, children }: ChatListProps) {
  const isMobile = useIsMobile()
  const [opener] = useState(() => document.activeElement)
  // The sheet of a phone is a layer of its own.
  useBackLayer(!isMobile, onClose)
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key !== 'Escape') return
    onClose()
    if (opener instanceof HTMLElement) opener.focus()
  }
  const rows = (
    <ul aria-label={title} tabIndex={readOnly ? 0 : undefined} className="min-h-0 overflow-y-auto overscroll-contain py-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">
      {children}
    </ul>
  )
  if (!isMobile) {
    return (
      <section aria-label={title} className="mb-1 flex max-h-[min(calc(0.4*var(--chat-height)),20rem)] flex-col overflow-hidden rounded-lg border border-border bg-card" onKeyDown={onKeyDown}>
        {rows}
      </section>
    )
  }
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent side="bottom" className="flex max-h-[80dvh] flex-col gap-0 rounded-t-xl pb-[env(safe-area-inset-bottom)] outline-none [&>button:last-child]:top-0.5">
        <div className="flex h-12 shrink-0 items-center border-b border-border pl-4 pr-14">
          <SheetTitle className="text-sm font-semibold">{title}</SheetTitle>
          <SheetDescription className="sr-only">{says}</SheetDescription>
        </div>
        {rows}
      </SheetContent>
    </Sheet>
  )
}
