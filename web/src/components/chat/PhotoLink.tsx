import { useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'

/** PhotoLink shows a photo over the app, so that the installed app is not left. A click with a
 *  modifier key, or with the middle button, opens a tab as on any link. */
export function PhotoLink({ url, children }: { url: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const link = useRef<HTMLAnchorElement>(null)
  const show = (e: MouseEvent) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    setOpen(true)
  }
  return (
    <>
      <a ref={link} href={url} target="_blank" rel="noopener noreferrer" aria-label="Open the photo" onClick={show}>
        {children}
      </a>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent
          aria-describedby={undefined}
          // As large as the photo, so that all around it is the dimmed area. The top is for the ×.
          className="inset-x-auto bottom-auto left-1/2 top-1/2 max-h-[calc(100dvh-1rem)] w-max min-w-32 max-w-[calc(100vw-1rem)] -translate-x-1/2 -translate-y-1/2 justify-items-center rounded-[1.25rem] p-2 pb-2 pt-12 md:max-w-[calc(100vw-4rem)] md:rounded-[1.25rem] md:p-3 md:pt-12"
          onCloseAutoFocus={(e) => {
            e.preventDefault()
            link.current?.focus()
          }}
        >
          <DialogTitle className="sr-only">Photo</DialogTitle>
          <img src={url} alt="" className="max-h-[calc(100dvh-5rem)] max-w-full object-contain" />
        </DialogContent>
      </Dialog>
    </>
  )
}
