import * as React from 'react'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { useMediaQuery } from '@/lib/useMediaQuery'

/** Whether the focus came from the keyboard. A browser that cannot say counts as yes. */
function fromKeyboard(element: Element) {
  try {
    return element.matches(':focus-visible')
  } catch {
    return true
  }
}

type TipProps = React.HTMLAttributes<HTMLElement> & {
  /** What the control does; none where it says so in words. */
  label?: React.ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
  children: React.ReactElement
}

/** Tip names a control that shows only an icon, to a pointer that rests on it and to the keyboard
 *  focus. The control keeps its own accessible name. A touch screen has no hover, so it shows none
 *  there: it would stay after the tap. Put it inside a `*Trigger asChild`, around the control. */
export const Tip = React.forwardRef<HTMLButtonElement, TipProps>(({ label, side, children, onFocus, ...props }, ref) => {
  const touch = useMediaQuery('(hover: none)')
  const [open, setOpen] = React.useState(false)
  return (
    <TooltipProvider delayDuration={300}>
      <Tooltip open={open && !touch && !!label} onOpenChange={setOpen}>
        <TooltipTrigger
          ref={ref}
          asChild
          // For the style sheet: a disabled control still says what it is.
          data-tip=""
          {...props}
          onFocus={(event: React.FocusEvent<HTMLButtonElement>) => {
            onFocus?.(event)
            // A focus that a tap, a click or a closed dialog gave back shows nothing.
            if (!fromKeyboard(event.currentTarget)) event.preventDefault()
          }}
        >
          {children}
        </TooltipTrigger>
        <TooltipContent side={side} className="z-[400] max-w-[min(20rem,calc(100vw-1rem))]" collisionPadding={8}>
          {label}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
})
Tip.displayName = 'Tip'
