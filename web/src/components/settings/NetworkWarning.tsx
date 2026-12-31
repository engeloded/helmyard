import { TriangleAlert } from 'lucide-react'

/** What it means that others on the network reach the app over plain HTTP. */
export function NetworkWarning() {
  return (
    <div role="note" className="flex gap-3 rounded-2xl border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm">
      <TriangleAlert aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-destructive-text" />
      <p>
        <strong className="font-semibold">Others on the network can reach SessionBay here, over plain HTTP.</strong>{' '}
        <span className="text-muted-foreground">
          A login is still needed. But whoever can read the traffic can read that login and all you type, and with it has a shell as you. Use this only on a network that you trust, such as a VPN, or put an HTTPS proxy in
          front and add its address under Other addresses. Web push from another machine needs HTTPS.
        </span>
      </p>
    </div>
  )
}
