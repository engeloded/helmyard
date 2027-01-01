import { useEffect, useId, useState } from 'react'
import { getSetup } from '@/api/client'
import type { SetupInfo } from '@/api/setup'
import { Button } from '@/components/ui/button'
import { EVERY_ADDRESS, isLoopback, readListen, THIS_MACHINE, writeListen, type Listen } from '@/lib/listen'
import { NetworkWarning } from './NetworkWarning'
import { inputClass } from './inputClass'

interface Props {
  listen: Listen
  /** The addresses of this machine. */
  network: string[]
  /** The port that the page is served at now. */
  port?: string
  onChange: (next: Listen) => void
}

/** Who can reach the app: the choice first, and an address only for the choice that needs one. */
export function ListenFields({ listen, network, port, onChange }: Props) {
  const id = useId()
  // It stays chosen while an address is typed that is, or for a moment looks like, one of the others.
  const [picksOne, setPicksOne] = useState(false)
  const scope = picksOne ? 'one' : isLoopback(listen.host) ? 'this' : listen.host === EVERY_ADDRESS ? 'every' : 'one'
  const choice = (is: typeof scope, label: string, detail: string, host: string) => (
    <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-2xl border border-input bg-background/60 px-3.5 py-2.5 has-[:checked]:border-primary has-[:checked]:bg-accent/60">
      <input
        type="radio"
        name={id}
        className="mt-0.5 h-4 w-4 shrink-0 accent-[hsl(var(--primary))]"
        checked={scope === is}
        onChange={() => {
          setPicksOne(is === 'one')
          onChange({ ...listen, host })
        }}
      />
      <span className="min-w-0">
        <span className="block font-medium">{label}</span>
        <span className="block break-words text-xs text-muted-foreground">{detail}</span>
      </span>
    </label>
  )
  return (
    <div className="space-y-3 text-sm">
      <fieldset className="space-y-2">
        <legend className="sr-only">Who can open SessionBay in a browser?</legend>
        {choice('this', 'Only this machine', 'At 127.0.0.1. From elsewhere, use an SSH tunnel.', THIS_MACHINE)}
        {choice('every', 'Everyone on its networks', 'At 0.0.0.0, which is every address the machine has.', EVERY_ADDRESS)}
        {choice('one', 'One address', 'Such as the one of a VPN.', network[0] ?? '')}
      </fieldset>
      {scope === 'one' && (
        <label className="block space-y-1">
          <span className="text-xs text-muted-foreground">Address to listen at</span>
          <input className={inputClass} list={`${id}-network`} value={listen.host} spellCheck={false} autoComplete="off" onChange={(e) => onChange({ ...listen, host: e.target.value.trim() })} />
          <datalist id={`${id}-network`}>
            {network.map((ip) => (
              <option key={ip} value={ip} />
            ))}
          </datalist>
        </label>
      )}
      <label className="block space-y-1">
        <span className="text-xs text-muted-foreground">Port</span>
        <input className={inputClass} inputMode="numeric" value={listen.port} autoComplete="off" onChange={(e) => onChange({ ...listen, port: e.target.value.trim() })} />
      </label>
      {port !== undefined && listen.port !== port && (
        <p className="text-xs text-muted-foreground">
          With another port every browser has to log in anew: run <code className="font-mono text-foreground">sessionbay login</code> on the machine after the restart.
        </p>
      )}
      {!isLoopback(listen.host) && <NetworkWarning />}
    </div>
  )
}

/** Says that the address is not served, while this machine does not have it. */
export function ListenWaits({ info }: { info: SetupInfo }) {
  if (!info.listen.waits_for) return null
  return (
    <p className="break-words text-sm">
      SessionBay waits for <code className="font-mono">{info.listen.waits_for}</code>, an address that this machine does not have now (a VPN that is not up?), and will answer there once the address is there. Until then it is reached
      directly only from this machine, and from elsewhere through the remote access or an SSH tunnel, if you have one.
    </p>
  )
}

/** What sets the address over the configuration. */
export function ListenOverride({ info }: { info: SetupInfo }) {
  return (
    <div className="space-y-3">
      <ListenWaits info={info} />
      <p className="break-words text-sm">
        The address of SessionBay is <code className="font-mono">{info.listen.address}</code>. That is set by <code className="font-mono">{info.listen.by}</code> on the machine, which counts more than the configuration, so it cannot be
        changed here.
      </p>
    </div>
  )
}

interface ControlProps {
  value: string
  /** What the file has blocks every save. */
  isWrong: boolean
  /** undefined takes the key out of the file. */
  onSet: (value: string | undefined) => void
}

/** The key `listen` of the config file. */
export function ListenControl({ value, isWrong, onSet }: ControlProps) {
  // Once wrong, it can be changed until it is left: being right for a moment does not end the typing.
  const [wasWrong, setWasWrong] = useState(isWrong)
  if (isWrong && !wasWrong) setWasWrong(true)
  const [info, setInfo] = useState<SetupInfo | null>(null)
  useEffect(() => {
    let gone = false
    const ask = async () => {
      try {
        const read = await getSetup()
        if (!gone) setInfo(read)
      } catch {
        // Then there are no addresses to suggest, and the choice works all the same.
      }
    }
    void ask()
    return () => {
      gone = true
    }
  }, [])
  const isOverridden = info !== null && info.listen.by !== ''
  if (isOverridden && !wasWrong) return <ListenOverride info={info} />
  return (
    <div className="space-y-3">
      {isOverridden && (
        <p className="break-words text-sm">
          <code className="font-mono">{info.listen.by}</code> on the machine sets the address now, but the one in the file has to be right before anything can be saved.
        </p>
      )}
      {info && <ListenWaits info={info} />}
      <ListenFields
        listen={readListen(value)}
        network={info?.listen.network ?? []}
        port={info && !isOverridden ? readListen(info.listen.address).port : undefined}
        onChange={(next) => onSet(writeListen(next))}
      />
      {isWrong && (
        <Button variant="outline" size="sm" onClick={() => onSet(undefined)}>
          Take it out of the file
        </Button>
      )}
    </div>
  )
}
