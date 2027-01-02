import { Clipboard } from 'lucide-react'
import { useEffect, useRef, useState, type RefObject } from 'react'
import type { BrowserCommand } from '@/api/browser'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { Tip } from '@/components/ui/tip'

export function BrowserClipboard({ trigger, selection, send }: {
  trigger: RefObject<HTMLButtonElement | null>
  selection?: string
  send: (command: BrowserCommand) => boolean
}) {
  const [open, setOpen] = useState(false)
  const [paste, setPaste] = useState('')
  const [status, setStatus] = useState('')
  const copied = useRef<HTMLTextAreaElement>(null)
  useEffect(() => { if (open) copied.current?.select() }, [open, selection])

  const show = (next: boolean) => {
    setOpen(next)
    setPaste('')
    setStatus('')
    if (next) send({ kind: 'copy' })
  }

  const copy = async () => {
    if (!selection) return
    try {
      await navigator.clipboard.writeText(selection)
      setStatus('Copied.')
    } catch {
      copied.current?.select()
      setStatus('Use your browser’s Copy command on the selected text.')
    }
  }

  return (
    <Dialog open={open} onOpenChange={show}>
      <Tip label="Browser clipboard" side="bottom">
        <DialogTrigger asChild>
          <Button ref={trigger} type="button" variant="ghost" size="icon" aria-label="Browser clipboard">
            <Clipboard aria-hidden="true" className="size-4" />
          </Button>
        </DialogTrigger>
      </Tip>
      <DialogContent>
        <DialogTitle>Browser clipboard</DialogTitle>
        <label className="grid gap-1 text-sm">
          Selected text
          <textarea ref={copied} className="rounded-md border bg-background p-2 text-base md:text-sm" readOnly value={selection ?? ''} />
        </label>
        <Button type="button" variant="outline" disabled={!selection} onClick={() => { void copy() }}>Copy</Button>
        {status && <p role="status" className="text-sm">{status}</p>}
        <label className="grid gap-1 text-sm">
          Text to paste into the page
          <textarea className="rounded-md border bg-background p-2 text-base md:text-sm" value={paste} onChange={(event) => setPaste(event.target.value)} maxLength={8000} />
        </label>
        <Button type="button" disabled={!paste} onClick={() => {
          for (const part of paste.match(/.{1,4000}/gsu) ?? []) send({ kind: 'text', text: part })
          show(false)
        }}>Paste into page</Button>
      </DialogContent>
    </Dialog>
  )
}
