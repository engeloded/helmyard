import { ServerCrash } from 'lucide-react'

interface Props {
  lastContactAgo: number | null
}

export function DaemonDownOverlay({ lastContactAgo }: Props) {
  return (
    <div
      role="alert"
      className="fixed inset-0 z-[200] flex flex-col items-center justify-center bg-background/95 text-foreground"
    >
      <div className="flex flex-col items-center gap-6 max-w-md text-center px-6">
        <ServerCrash className="h-16 w-16 text-muted-foreground" />
        <div>
          <h1 className="text-3xl font-bold text-foreground mb-2">Daemon Unreachable</h1>
          <p className="text-muted-foreground text-lg">
            {lastContactAgo !== null
              ? `Last contact ${Math.floor(lastContactAgo)}s ago`
              : 'No contact established'}
          </p>
        </div>
        <p className="text-muted-foreground text-sm">
          The SessionBay daemon is not responding.
          <br />
          Start the daemon and this page will automatically reconnect.
        </p>
        <div className="flex gap-2 items-center text-muted-foreground text-xs">
          <span className="inline-block h-2 w-2 rounded-full bg-muted-foreground animate-pulse" />
          checking every 5s
        </div>
      </div>
    </div>
  )
}
