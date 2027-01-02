import { Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { copyToast, writeClipboardText } from '@/lib/clipboard'
import type { ToastFn } from '@/routes/shellContext'

/** A command that only the user runs, on the machine that runs SessionBay, or a name to take elsewhere. */
export function CopyCommand({ command, label = 'Copy the command', toast }: { command: string; label?: string; toast: ToastFn }) {
  return (
    <div className="flex items-center gap-2 rounded-xl border border-input bg-background/60 py-1 pl-3 pr-1 text-foreground">
      <code dir="ltr" className="min-w-0 flex-1 font-mono text-[13px] [overflow-wrap:anywhere]">{command}</code>
      <Tip label={label}>
        <Button type="button" variant="ghost" size="icon" className="min-tap-44 shrink-0" aria-label={label} onClick={() => void writeClipboardText(command).then((copied) => toast(copyToast(copied)))}>
          <Copy aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
    </div>
  )
}
