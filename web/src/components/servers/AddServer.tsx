import { Plus } from 'lucide-react'
import { useRef, useState, type FormEvent } from 'react'
import { enrollServer } from '@/api/client'
import { DialogError } from '@/components/DialogError'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { useDialogAction } from '@/hooks/useDialogAction'
import { isCommonName } from '@/lib/loginAddress'
import { useShell } from '@/routes/shellContext'

export function AddServer() {
  const [open, setOpen] = useState(false)
  const { pending, error, run, onOpenChange, clearError } = useDialogAction(() => setOpen(false))
  return (
    <Dialog open={open} onOpenChange={(next) => {
      if (next) {
        clearError()
        setOpen(true)
      } else onOpenChange(false)
    }}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="min-tap-44 gap-1.5">
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add server
        </Button>
      </DialogTrigger>
      {open && <AddServerForm pending={pending} error={error} run={run} onClose={() => setOpen(false)} />}
    </Dialog>
  )
}

interface AddServerFormProps {
  pending: boolean
  error: string | null
  run: (action: () => Promise<void>) => Promise<void>
  onClose: () => void
}

function AddServerForm({ pending, error, run, onClose }: AddServerFormProps) {
  const { refreshServers, toast } = useShell()
  const passwordField = useRef<HTMLInputElement>(null)
  const { protocol, hostname } = window.location
  const canSendPassword = window.isSecureContext && (protocol === 'https:' || protocol === 'http:' &&
    (isCommonName(hostname) || hostname.endsWith('.helmyard.localhost')))
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (pending) return
    const data = new FormData(event.currentTarget)
    const host = String(data.get('host')).trim()
    const user = String(data.get('user')).trim()
    const port = String(data.get('port')).trim()
    const name = String(data.get('name')).trim()
    const password = passwordField.current?.value ?? ''
    if (passwordField.current) passwordField.current.value = ''
    void run(async () => {
      const added = await enrollServer({ host, user, ...(port && { port: Number(port) }), ...(name && { name }), ...(password && { password }) })
      refreshServers?.()
      toast({ title: `${added.name} was added` })
      onClose()
    })
  }
  const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const
  return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>Add server</DialogTitle>
        <DialogDescription>
          Helmyard must be running on the other server, and this hub must already trust its SSH host key.
        </DialogDescription>
      </DialogHeader>
      <form className="space-y-4" onSubmit={submit} aria-busy={pending}>
        <fieldset disabled={pending} className="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
          <label className="space-y-1 text-sm">
            <span className="block font-medium">Host</span>
            <input name="host" className={inputClass} placeholder="server.example.com" required maxLength={253} {...plain} />
          </label>
          <label className="space-y-1 text-sm">
            <span className="block font-medium">SSH port</span>
            <input name="port" className={inputClass} type="number" placeholder="22" min={1} max={65535} {...plain} />
          </label>
          <label className="col-span-2 space-y-1 text-sm">
            <span className="block font-medium">SSH user</span>
            <input name="user" className={inputClass} required maxLength={64} {...plain} />
          </label>
          <label className="col-span-2 space-y-1 text-sm">
            <span className="block font-medium">Display name <span className="font-normal text-muted-foreground">(optional)</span></span>
            <input name="name" className={inputClass} maxLength={60} />
          </label>
          {canSendPassword && (
            <label className="col-span-2 space-y-1 text-sm">
              <span className="block font-medium">SSH password <span className="font-normal text-muted-foreground">(optional)</span></span>
              <input ref={passwordField} type="password" className={inputClass} autoComplete="off" maxLength={1024} />
              <span className="block text-muted-foreground">Used once for a direct SSH login. Leave it blank to use the hub’s SSH credentials.</span>
            </label>
          )}
        </fieldset>
        {!canSendPassword && <p className="text-sm text-muted-foreground">Open Helmyard over HTTPS or on this machine to use an SSH password.</p>}
        <p className="text-sm text-muted-foreground">
          Connecting adds a restricted key to <code className="break-words">~/.ssh/authorized_keys</code> for the SSH user on the other server.
          Anyone signed in to this hub can use sessions on that server and run programs as that user. Remove the server in Settings to revoke the key.
        </p>
        <DialogError title="Server could not be added" error={error} />
        <DialogFooter>
          <Button type="button" variant="outline" disabled={pending} onClick={onClose}>Cancel</Button>
          <Button type="submit" disabled={pending}>{pending ? 'Connecting…' : 'Connect over SSH'}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
