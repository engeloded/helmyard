import { ChevronDown, Copy } from 'lucide-react'
import { useId, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { copyToast, writeClipboardText } from '@/lib/clipboard'
import { cn } from '@/lib/utils'
import { useShell } from '@/routes/shellContext'

const COMMAND = 'helmyard servers add user@host'
// What follows the ID is the name of this computer. The command line shows the real line.
const LINE = 'restrict,command="…/helmyard bridge --peer ID" ssh-ed25519 KEY helmyard-peer ID NAME'

const Code = ({ children }: { children: string }) => <code className="break-words font-mono text-[0.92em] text-foreground">{children}</code>
const box = 'rounded-xl border border-border bg-background/40'

/** How to connect another Helmyard, and what that changes there, behind a button. It is done in a
 *  terminal, where SSH can ask what it has to. It names no machine: what it says is true of any. */
export function AddServer() {
  const [isOpen, setIsOpen] = useState(false)
  const id = useId()
  return (
    <div className="text-sm">
      <Button variant="outline" size="sm" className="min-tap-44" aria-expanded={isOpen} aria-controls={isOpen ? id : undefined} onClick={() => setIsOpen(!isOpen)}>
        How to add a server
        <ChevronDown aria-hidden="true" className={cn('ml-1.5 h-4 w-4', isOpen && 'rotate-180')} />
      </Button>
      {isOpen && (
        <div id={id} className="glass mt-2 space-y-5 rounded-[1.375rem] p-4 text-muted-foreground md:p-5">
          <ol className="list-decimal space-y-3 pl-5">
            <li>
              Install Helmyard on the other server and start it. <Code>ssh user@host</Code> must work from this computer, the one that Helmyard runs on.
            </li>
            <li>
              Run this in a terminal on this computer:
              <CopyCommand />
            </li>
            <li>It shows what it would change on the other server and asks. Nothing changes there before you answer “y”. The server then shows here.</li>
          </ol>
          <div className="space-y-2.5">
            <h4 className="font-medium text-foreground">What it changes on the other server</h4>
            <p>
              It adds one line to <Code>~/.ssh/authorized_keys</Code>:
            </p>
            <p className={cn(box, 'break-words px-3 py-2 font-mono text-xs text-foreground')}>{LINE}</p>
            <ul className="list-disc space-y-1.5 pl-5">
              <li>The key only starts Helmyard’s bridge. By itself it opens no shell, no terminal and no port forwarding.</li>
              <li>
                Whoever is logged in here can start sessions there and type into them, <strong className="font-medium text-foreground">so they can run programs there as you</strong>.
              </li>
              <li>The text of those sessions passes through this computer.</li>
              <li>The private key is made for this connection only and stays on this computer.</li>
              <li>
                To undo it, remove the server here, or run <Code>helmyard peers remove NAME</Code> there. <Code>helmyard peers</Code> lists the names.
              </li>
              <li>
                With <Code>--use-my-ssh</Code> nothing is written there. It uses your own SSH setup, which must work without typing.
              </li>
            </ul>
          </div>
        </div>
      )}
    </div>
  )
}

function CopyCommand() {
  const { toast } = useShell()
  return (
    <span className={cn(box, 'mt-1.5 flex items-center gap-2 py-1 pl-3 pr-1')}>
      <code className="min-w-0 flex-1 break-words font-mono text-foreground">{COMMAND}</code>
      <Tip label="Copy">
        <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 shrink-0 p-0" aria-label="Copy the command" onClick={() => void writeClipboardText(COMMAND).then((result) => toast(copyToast(result)))}>
          <Copy aria-hidden="true" className="h-4 w-4" />
        </Button>
      </Tip>
    </span>
  )
}

/** What the other server calls this one, as the command line makes it of the name. */
export const peerName = (name: string): string => name.replace(/[^0-9A-Za-z._-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60) || 'helmyard'
