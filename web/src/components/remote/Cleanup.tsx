import { Button } from '@/components/ui/button'

/** What Helmyard cannot delete when a tunnel goes. */
export function Cleanup({ origin }: { origin: string }) {
  const host = origin.replace(/^https:\/\//, '')
  return (
    <p className="text-sm [overflow-wrap:anywhere]">
      Delete these at Cloudflare yourself, since Helmyard cannot: the DNS record of {host} and the Access application for it. The file{' '}
      <code className="font-mono text-[13px]">~/.cloudflared/cert.pem</code> stays on this computer: delete it if nothing else uses it.
    </p>
  )
}

/** Said after the removal, until the user has seen it. */
export function Removed({ origin, onDone }: { origin: string; onDone: () => void }) {
  return (
    <div role="status" className="space-y-2 rounded-md border border-primary/50 px-3 py-2">
      <p className="font-semibold">Still to delete</p>
      <Cleanup origin={origin} />
      <Button variant="outline" className="min-tap-44" onClick={onDone}>
        Done
      </Button>
    </div>
  )
}
