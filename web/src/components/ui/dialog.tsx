import * as React from 'react'
import * as DialogPrimitive from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { layered } from './layered'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/tip'

const Dialog = layered(DialogPrimitive.Root)
const DialogTrigger = DialogPrimitive.Trigger
const DialogPortal = DialogPrimitive.Portal
const DialogClose = DialogPrimitive.Close

const DialogOverlay = React.forwardRef<
  React.ElementRef<typeof DialogPrimitive.Overlay>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Overlay>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Overlay
    ref={ref}
    className={cn(
      'fixed inset-0 z-50 bg-overlay/80 data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0',
      className
    )}
    {...props}
  />
))
DialogOverlay.displayName = DialogPrimitive.Overlay.displayName

const DialogContent = React.forwardRef<
  React.ElementRef<typeof DialogPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content> & {
    /** For a dialog that only its own buttons close. */
    noClose?: boolean
  }
>(({ className, children, noClose, ...props }, ref) => (
  <DialogPortal>
    <DialogOverlay />
    <DialogPrimitive.Content
      ref={ref}
      className={cn(
        // Mobile-first (< md): bottom-sheet — full width, anchored to the
        // bottom, slides up. The rounded top + top border mirror the Sheet
        // side="bottom" treatment (ui/sheet.tsx). max-h + overflow-y-auto so a
        // tall dialog scrolls INSIDE the sheet rather than off-screen. The
        // bottom padding reserves the larger of the gesture-bar floor (2rem)
        // and the actual device safe-area inset, so footer controls stay clear
        // of the home indicator on viewport-fit=cover devices.
        // md+: centered modal. The max-h-[92vh] + overflow-y-auto base is
        // deliberately RETAINED at desktop (not cleared via md:max-h-none):
        // tailwind-merge v2 cannot dedupe the `none` keyword against a
        // consumer's arbitrary max-h, so a md:max-h-none here would silently
        // clobber any consumer height cap. The bounded scroll is also better
        // UX than the original shadcn's unbounded modal (its dialogs were all
        // short forms that never hit a cap).
        'fixed z-50 grid w-full grid-cols-[minmax(0,1fr)] gap-4 border border-border bg-card shadow-lg duration-200',
        // position + size (mobile bottom-sheet base; max-h + overflow ride to desktop)
        'inset-x-0 bottom-0 top-auto max-h-[92vh] max-w-none translate-x-0 translate-y-0 overflow-y-auto rounded-t-[1.75rem] rounded-b-none p-6 pb-[max(env(safe-area-inset-bottom,0px),2rem)]',
        // animation (mobile): slide from/to bottom + fade
        'data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:slide-out-to-bottom data-[state=open]:slide-in-from-bottom',
        // md+: centered modal overrides (position, width, rounding, padding).
        // No md:max-h override — see comment above.
        'md:inset-x-auto md:bottom-auto md:left-[50%] md:top-[50%] md:max-w-lg md:translate-x-[-50%] md:translate-y-[-50%] md:rounded-[1.75rem] md:p-7',
        // It zooms in where it stands: a slide would add to the centring and carry the buttons away from a click.
        'md:data-[state=closed]:zoom-out-95 md:data-[state=open]:zoom-in-95 md:data-[state=closed]:slide-out-to-bottom-0 md:data-[state=open]:slide-in-from-bottom-0',
        className
      )}
      {...props}
    >
      {children}
      {!noClose && <Tip label="Close">
        <DialogPrimitive.Close className="min-tap-44 absolute right-2 top-2 inline-flex items-center justify-center rounded-sm opacity-70 ring-offset-background transition-opacity hover:opacity-100 focus:outline-none focus:ring-2 focus:ring-ring focus:ring-offset-2 disabled:pointer-events-none data-[state=open]:bg-accent data-[state=open]:text-muted-foreground">
          <X className="h-4 w-4" />
          <span className="sr-only">Close</span>
        </DialogPrimitive.Close>
      </Tip>}
    </DialogPrimitive.Content>
  </DialogPortal>
))
DialogContent.displayName = DialogPrimitive.Content.displayName

const DialogHeader = ({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) => (
  <div
    // pr-10: clearance for the absolutely-positioned `min-tap-44` Close button
    // (right-2 top-2, up to 44px wide on a touch/narrow viewport — see
    // DialogPrimitive.Close below) so a long/multi-word DialogTitle (e.g.
    // ChunkDispatchDialog's "Create + dispatch chunk (N tickets)") never renders
    // underneath the button's hit area. DialogContent's own p-6 already reserves
    // 24px; this adds the remaining ~40px the button's max footprint (8px inset +
    // 44px width) needs, with a small buffer.
    className={cn('flex flex-col space-y-1.5 pr-10 text-center sm:text-left', className)}
    {...props}
  />
)
DialogHeader.displayName = 'DialogHeader'

const DialogFooter = ({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) => (
  <div
    className={cn('flex flex-col-reverse gap-2 sm:flex-row sm:justify-end', className)}
    {...props}
  />
)
DialogFooter.displayName = 'DialogFooter'

const DialogTitle = React.forwardRef<
  React.ElementRef<typeof DialogPrimitive.Title>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Title>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Title
    ref={ref}
    className={cn('text-lg font-semibold leading-none tracking-tight', className)}
    {...props}
  />
))
DialogTitle.displayName = DialogPrimitive.Title.displayName

const DialogDescription = React.forwardRef<
  React.ElementRef<typeof DialogPrimitive.Description>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Description>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Description
    ref={ref}
    className={cn('text-sm text-muted-foreground', className)}
    {...props}
  />
))
DialogDescription.displayName = DialogPrimitive.Description.displayName

export {
  Dialog,
  DialogPortal,
  DialogOverlay,
  DialogClose,
  DialogTrigger,
  DialogContent,
  DialogHeader,
  DialogFooter,
  DialogTitle,
  DialogDescription,
}
