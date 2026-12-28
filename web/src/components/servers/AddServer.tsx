import { Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { copyToast, writeClipboardText } from '@/lib/clipboard'
import { useShell } from '@/routes/shellContext'

const COMMAND = 'helmyard servers add my-vm'

const Code = ({ children }: { children: string }) => <code className="break-words font-mono text-[0.92em] text-foreground">{children}</code>

/** How to connect another Helmyard, and what that changes there. It is done in a terminal, where SSH
 *  can ask what it has to. */
export function AddServer({ selfName }: { selfName: string }) {
  const { toast } = useShell()
  const here = selfName || 'this server'
  return (
    <section aria-label="Add a server" className="space-y-1.5">
      <h3 className="px-1.5 text-sm font-medium text-muted-foreground">Add a server</h3>
      <div className="glass space-y-4 rounded-[1.375rem] p-4 text-sm text-muted-foreground">
        <ol className="list-decimal space-y-3 pl-5">
          <li>
            Install Helmyard on the other server and start it there. <Code>ssh my-vm</Code> must work in a terminal on {here}, with your server’s address in place of <Code>my-vm</Code>.
          </li>
          <li>
            Run this in a terminal on {here}:
            <span className="mt-1.5 flex items-center gap-2 rounded-xl border border-border bg-background/40 py-1 pl-3 pr-1">
              <code className="min-w-0 flex-1 break-words font-mono text-foreground">{COMMAND}</code>
              <Tip label="Copy">
                <Button variant="ghost" size="sm" className="min-tap-44 h-8 w-8 shrink-0 p-0" aria-label="Copy the command" onClick={() => void writeClipboardText(COMMAND).then((result) => toast(copyToast(result)))}>
                  <Copy aria-hidden="true" className="h-4 w-4" />
                </Button>
              </Tip>
            </span>
          </li>
          <li>It shows what it would change on the other server and asks. Only your “y” changes anything. Then the server shows here by itself.</li>
        </ol>
        <div className="space-y-2 border-t border-border pt-3">
          <h4 className="font-medium text-foreground">What is written on the other server</h4>
          <p>
            One line, at the end of <Code>~/.ssh/authorized_keys</Code>. The command shows you the exact one:
          </p>
          <p className="break-all rounded-xl border border-border bg-background/40 px-3 py-2 font-mono text-xs text-foreground">
            restrict,command="…/helmyard bridge --peer ID" ssh-ed25519 KEY helmyard-peer ID {peerName(selfName)}
          </p>
          <ul className="list-disc space-y-1.5 pl-5">
            <li>The key only starts Helmyard’s bridge. It opens no shell of its own, no terminal and no port forwarding.</li>
            <li>
              Whoever is logged in here can then start sessions on that server and type into them, <strong className="font-medium text-foreground">so they can run programs as you there</strong>. The text of its sessions passes through {here}.
            </li>
            <li>The private key is made for this connection only and stays on {here}.</li>
            <li>
              To take it back, remove the server here, or run <Code>{`helmyard peers remove ${peerName(selfName)}`}</Code> there. <Code>helmyard peers</Code> lists the names.
            </li>
          </ul>
          <p>
            With <Code>--use-my-ssh</Code> nothing is written there, and your own SSH setup is used. It must work without typing.
          </p>
        </div>
      </div>
    </section>
  )
}

/** What the other server calls this one, as the command line makes it of the name. */
export const peerName = (name: string): string => name.replace(/[^0-9A-Za-z._-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60) || 'helmyard'
