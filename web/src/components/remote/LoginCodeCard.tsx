import { useEffect, useRef, useState } from 'react'
import { Copy } from 'lucide-react'
import type { LoginCode } from '@/api/remote'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { copyToast, writeClipboardText } from '@/lib/clipboard'
import { countdown, groupCode } from '@/lib/remote'
import type { ToastFn } from '@/routes/shellContext'
import { QrCode } from './QrCode'

/** Counted from the clock at each tick: a phone lets no timer run while its screen is off. */
function useTimeLeft(ends: number, onEnd: () => void) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const look = () => setNow(Date.now())
    const timer = setInterval(look, 1000)
    document.addEventListener('visibilitychange', look)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', look)
    }
  }, [])
  const left = ends - now
  useEffect(() => {
    if (left <= 0) onEnd()
  }, [left, onEnd])
  return left
}

export function LoginCodeCard({ code, ends, onExpired, toast }: { code: LoginCode; ends: number; onExpired: (hadFocus: boolean) => void; toast: ToastFn }) {
  // The button that was pressed is gone, so the focus goes to what it made.
  const card = useRef<HTMLDivElement>(null)
  const left = useTimeLeft(ends, () => onExpired(card.current?.contains(document.activeElement) ?? false))
  const link = code.links[0]
  useEffect(() => card.current?.focus(), [])
  const copy = async (text: string) => toast(copyToast(await writeClipboardText(text)))
  return (
    <div ref={card} tabIndex={-1} role="group" aria-label="Login code for a device" className="flex flex-wrap items-start gap-4 outline-none">
      <QrCode squares={code.squares} label="QR code that logs a device in" />
      <div className="min-w-0 flex-1 basis-60 space-y-3">
        <p>Scan it with the phone’s camera, or with Scan QR code on the login page, or type the code there. An app on an iPhone’s Home Screen needs a code of its own.</p>
        <div className="flex flex-wrap items-center gap-2">
          <code className="font-mono text-xl font-semibold tracking-wider">{groupCode(code.code)}</code>
          <Tip label="Copy the code">
            <Button variant="outline" size="sm" className="min-tap-44" aria-label="Copy the code" onClick={() => void copy(code.code)}>
              <Copy aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
        <div className="flex items-center gap-2">
          <code className="min-w-0 break-all font-mono text-xs text-muted-foreground">{link}</code>
          <Tip label="Copy the link">
            <Button variant="outline" size="sm" className="min-tap-44 shrink-0" aria-label="Copy the link" onClick={() => void copy(link)}>
              <Copy aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
        </div>
        <p className="text-xs text-muted-foreground">
          Good for one login, for <span className="tabular-nums text-foreground">{countdown(left)}</span> more.
        </p>
      </div>
    </div>
  )
}
