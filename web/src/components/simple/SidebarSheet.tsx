import { useRef, type ReactNode } from 'react'
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/components/ui/sheet'
import { passFocus } from '@/lib/passFocus'
import { cn } from '@/lib/utils'

// In short windows the whole sidebar scrolls, including the controls above and below the list.
export const SHORT_SCROLL = '[@media(max-height:32rem)]:overflow-y-auto [@media(max-height:32rem)]:overscroll-contain'

export function SidebarSheet({ children, open, onOpenChange, trigger, phone = false }: {
  children: ReactNode
  open: boolean
  onOpenChange: (open: boolean) => void
  trigger?: ReactNode
  phone?: boolean
}) {
  const hasChosen = useRef(false)
  const content = useRef<HTMLDivElement>(null)
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      {trigger}
      <SheetContent
        data-sidebar-sheet
        ref={content}
        side="left"
        className={cn(
          'flex w-72 max-w-[calc(100vw-2rem)] flex-col gap-0 p-0',
          SHORT_SCROLL,
          // Keep the whole sheet and its absolute Close button inside the visible area.
          phone && 'top-[env(safe-area-inset-top)] left-[env(safe-area-inset-left)] h-[calc(100dvh-env(safe-area-inset-top))] max-w-[calc(100vw-env(safe-area-inset-left)-env(safe-area-inset-right)-2rem)] pb-safe',
        )}
        onOpenAutoFocus={(event) => {
          const row = trigger && content.current?.querySelector<HTMLElement>('[data-session-list] [data-item][tabindex="0"]')
          if (!row) return
          event.preventDefault()
          row.focus()
        }}
        onKeyDownCapture={(event) => {
          // One Escape closes it from a row. A portal-based menu has its own Escape handling.
          if (event.key !== 'Escape' || !(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return
          event.preventDefault()
          event.stopPropagation()
          onOpenChange(false)
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault()
          passFocus(hasChosen.current ? '#main-content' : trigger ? '[data-phone-sessions]' : '[data-sidebar-toggle]')
          hasChosen.current = false
        }}
        onClick={(event) => {
          if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || !(event.target instanceof Element)) return
          const link = event.target.closest('a[href]')
          if (link && event.currentTarget.contains(link) && !link.getAttribute('target')) {
            hasChosen.current = true
            onOpenChange(false)
          }
        }}
      >
        <SheetTitle className={trigger ? 'flex h-14 shrink-0 items-center px-4 pr-14' : 'sr-only'}>{phone ? 'Sessions' : 'Sidebar'}</SheetTitle>
        <SheetDescription className="sr-only">{phone ? 'Browse and open active sessions.' : 'Your sessions and the pages of SessionBay.'}</SheetDescription>
        {children}
      </SheetContent>
    </Sheet>
  )
}
