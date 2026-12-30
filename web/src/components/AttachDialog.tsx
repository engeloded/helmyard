import { useState, type RefObject } from 'react'
import { Terminal } from 'lucide-react'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from './ui/dialog'
import { CommandBox } from './CommandBox'
import { Button } from './ui/button'
import { copyToast, writeClipboardText } from '../lib/clipboard'
import type { Session } from '../api/types'

interface Props {
  session: Session
  /** The other server that it runs on. */
  serverName?: string
  open: boolean
  onClose: () => void
  returnFocus?: RefObject<HTMLElement | null>
  onToast: (msg: { title: string; description?: string; variant?: 'default' | 'destructive' | 'warning' }) => void
}

// AttachDialog gives the command that attaches the user's own terminal to a running session. The
// command is the daemon's; a session that does not run gets none, since an empty target would
// attach to whatever tmux picks.
export function AttachDialog({ session, serverName, open, onClose, onToast, returnFocus }: Props) {
  const [opener] = useState(() => document.activeElement)
  const attachable = session.tmux_session !== '' && session.state === 'running'
  // The API's target-derived command is authoritative. Presentation never
  // reconstructs a tmux command from a name, source, or target.
  const attachCmd = session.attach_command

  const handleCopy = async () => {
    if (attachable) onToast(copyToast(await writeClipboardText(attachCmd)))
  }

  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) onClose() }}>
      <DialogContent
        className="md:max-w-2xl"
        onCloseAutoFocus={(event) => {
          const target = opener !== document.body && opener?.isConnected ? opener : returnFocus?.current
          if (!(target instanceof HTMLElement)) return
          event.preventDefault()
          target.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Attach to Session</DialogTitle>
        </DialogHeader>
        {attachable ? (
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
              {serverName ? `Run this command on ${serverName} to attach to the tmux session:` : 'Run this command to attach to the tmux session:'}
            </p>
            <CommandBox command={attachCmd} />
            <div className="text-xs text-muted-foreground">
              tmux session: <span className="font-mono text-foreground">{session.tmux_session}</span>
            </div>
          </div>
        ) : (
          <div className="space-y-2">
            <p className="text-sm text-foreground">No attachable tmux session</p>
            <p className="text-xs text-muted-foreground">
              This session is not running.
            </p>
          </div>
        )}
        <DialogFooter>
          {attachable && (
            <Button variant="outline" onClick={() => void handleCopy()}>
              <Terminal className="h-4 w-4 mr-2" />
              Copy
            </Button>
          )}
          <Button onClick={onClose}>Close</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
