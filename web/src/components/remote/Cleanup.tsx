/** What SessionBay cannot delete when a tunnel goes, said before it does. */
export function Cleanup({ origin }: { origin: string }) {
  const host = origin.replace(/^https:\/\//, '')
  return (
    <p className="text-sm [overflow-wrap:anywhere]">
      After that, delete these at Cloudflare yourself, since SessionBay cannot: the DNS record of {host} and the Access application for it. The file{' '}
      <code className="font-mono text-[13px]">~/.cloudflared/cert.pem</code> stays on this computer. Once the tunnel is gone, delete it if nothing else uses it.
    </p>
  )
}
