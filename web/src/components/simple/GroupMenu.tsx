import { MoreHorizontal } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tip } from '@/components/ui/tip'
import { cn } from '@/lib/utils'

/** What can be done with a group as a whole. */
export interface GroupActions {
  title: string
  onNew?: () => void
  onEnd?: () => void
}

export function GroupMenuItems({ onNew, onEnd }: Omit<GroupActions, 'title'>) {
  return (
    <>
      {onNew && <DropdownMenuItem className="min-tap-44" onSelect={onNew}>New session here</DropdownMenuItem>}
      {onEnd && <DropdownMenuItem className="min-tap-44" onSelect={onEnd}>End sessions...</DropdownMenuItem>}
    </>
  )
}

/** The look of the menu button of a row or of a line. */
export const menuButtonLook = (isPhone: boolean, className?: string) =>
  cn(
    'absolute p-0 text-muted-foreground',
    isPhone ? 'right-0.5 top-2 h-11 w-11' : 'right-1.5 top-0.5 h-7 w-7 opacity-0 focus-visible:opacity-100 focus-visible:ring-offset-0 group-hover/row:opacity-100 group-has-[:focus-visible]/row:opacity-100 data-[state=open]:opacity-100 pointer-coarse:right-0.5 pointer-coarse:top-1 pointer-coarse:h-11 pointer-coarse:w-11 pointer-coarse:opacity-100',
    className,
  )

/** The menu button of a row or of a line, which shows on hover and focus, and always on touch. The
 *  element around it is `group/row relative`. */
export function RowMenu({ name, isPhone, open, onOpenChange, className, children }: {
  name: string
  isPhone: boolean
  open?: boolean
  onOpenChange?: (open: boolean) => void
  className?: string
  children: ReactNode
}) {
  return (
    <DropdownMenu open={open} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger asChild>
        <Tip label={`Actions for ${name}`}>
          <Button
            data-row-menu
            variant="ghost"
            size="sm"
            // The list is one stop of the Tab key: the right arrow leads here.
            tabIndex={isPhone ? 0 : -1}
            aria-label={`Actions for ${name}`}
            className={menuButtonLook(isPhone, className)}
          >
            <MoreHorizontal aria-hidden="true" className="h-4 w-4" />
          </Button>
        </Tip>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
