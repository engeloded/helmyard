import { Plus } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { openServerEnrollment } from '@/api/serverEnrollment'
import type { EnrollmentConnection, EnrollmentEvent, EnrollmentPrompt, EnrollmentReply, EnrollmentReview, ServerEnrollment } from '@/api/servers'
import { DialogError } from '@/components/DialogError'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { isCommonName } from '@/lib/loginAddress'
import { useShell } from '@/routes/shellContext'

export function AddServer() {
  const [open, setOpen] = useState(false)
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="min-tap-44 gap-1.5">
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add server
        </Button>
      </DialogTrigger>
      {open && <AddServerForm onClose={() => setOpen(false)} />}
    </Dialog>
  )
}

type Step = 'address' | 'waiting' | EnrollmentPrompt | EnrollmentReview

function AddServerForm({ onClose }: { onClose: () => void }) {
  const { refreshServers, toast } = useShell()
  const connection = useRef<EnrollmentConnection>(undefined)
  const [server, setServer] = useState<ServerEnrollment>({ address: '' })
  const [step, setStep] = useState<Step>('address')
  const [notice, setNotice] = useState('')
  const [error, setError] = useState<string | null>(null)
  const close = useCallback(() => {
    connection.current?.close()
    connection.current = undefined
  }, [])
  useEffect(() => close, [close])

  const fail = (message: string) => {
    close()
    setError(message)
    setStep('address')
  }
  const onEvent = (event: EnrollmentEvent) => {
    switch (event.type) {
      case 'error':
        fail(event.error)
        break
      case 'added':
        refreshServers?.()
        toast({ title: `${event.name} was added` })
        onClose()
        break
      case 'prompt':
        if (!canAnswerPrompt()) {
          fail('Open SessionBay over HTTPS or on this machine to answer SSH prompts')
          break
        }
        setStep(event)
        break
      case 'review':
        setNotice('')
        setStep(event)
        break
      case 'notice':
        setNotice((last) => (last ? `${last}\n${event.text}` : event.text).slice(-4096))
        break
    }
  }
  const start = (draft: ServerEnrollment) => {
    setServer(draft)
    setError(null)
    setNotice('')
    setStep('waiting')
    try {
      connection.current = openServerEnrollment(draft, onEvent)
    } catch {
      fail('SessionBay could not open the SSH setup connection')
    }
  }
  const reply = (answer: EnrollmentReply) => {
    setStep('waiting')
    connection.current?.send(answer)
  }
  return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>Add server</DialogTitle>
        <DialogDescription>Connect another SessionBay over SSH.</DialogDescription>
      </DialogHeader>
      <DialogError title="Server could not be added" error={error} />
      {step === 'address' && <AddressForm server={server} onStart={start} onClose={onClose} />}
      {notice && step !== 'address' && <p role="status" className="max-h-32 overflow-y-auto whitespace-pre-wrap break-words text-sm text-muted-foreground">{notice}</p>}
      {step === 'waiting' && (
        <>
          {!notice && <p role="status" className="text-sm text-muted-foreground">Waiting for SSH…</p>}
          <DialogFooter><Button variant="outline" onClick={onClose}>Cancel</Button></DialogFooter>
        </>
      )}
      {typeof step !== 'string' && step.type === 'prompt' && <PromptForm key={step.id} step={step} onReply={reply} onClose={onClose} />}
      {typeof step !== 'string' && step.type === 'review' && <Review step={step} onReply={reply} onClose={onClose} />}
    </DialogContent>
  )
}

function canAnswerPrompt(): boolean {
  const { protocol, hostname } = window.location
  return window.isSecureContext && (protocol === 'https:' || protocol === 'http:' &&
    (isCommonName(hostname) || hostname.endsWith('.sessionbay.localhost')))
}

function AddressForm({ server, onStart, onClose }: { server: ServerEnrollment; onStart: (server: ServerEnrollment) => void; onClose: () => void }) {
  const addressHint = useId()
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const address = String(data.get('address')).trim()
    const name = String(data.get('name')).trim()
    const ownSSH = data.has('use_own_ssh')
    onStart({ address, ...(name && { name }), ...(ownSSH && { use_own_ssh: true }) })
  }
  return (
    <form className="space-y-4" onSubmit={submit}>
      <div className="space-y-1 text-sm">
        <label className="block space-y-1">
          <span className="block font-medium">SSH address</span>
          <input name="address" className={inputClass} placeholder="user@server" defaultValue={server.address} required maxLength={257}
            autoComplete="off" autoCapitalize="none" spellCheck={false} aria-describedby={addressHint} />
        </label>
        <p id={addressHint} className="text-muted-foreground">Use an SSH config alias, user@host, or ssh://user@host:2222 for a custom port.</p>
      </div>
      <label className="block space-y-1 text-sm">
        <span className="block font-medium">Display name <span className="font-normal text-muted-foreground">(optional)</span></span>
        <input name="name" className={inputClass} defaultValue={server.name} maxLength={60} />
      </label>
      <label className="flex items-start gap-2 text-sm">
        <input name="use_own_ssh" type="checkbox" defaultChecked={server.use_own_ssh} className="mt-1 accent-primary" />
        <span>
          <span className="block font-medium">Use existing SSH setup</span>
          <span className="block text-muted-foreground">Reuse the hub’s SSH credentials for reconnects instead of creating a restricted key. Reconnects must work without prompts.</span>
        </span>
      </label>
      {!canAnswerPrompt() && <p className="text-sm text-muted-foreground">Open SessionBay over HTTPS or on this machine to answer SSH prompts.</p>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit">Connect over SSH</Button>
      </DialogFooter>
    </form>
  )
}

interface EnrollmentStepProps {
  onReply: (reply: EnrollmentReply) => void
  onClose: () => void
}

function PromptForm({ step, onReply, onClose }: EnrollmentStepProps & { step: EnrollmentPrompt }) {
  const confirm = step.kind === 'confirm'
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const value = String(data.get('response') ?? '')
    event.currentTarget.reset()
    onReply({ type: 'answer', id: step.id, value: confirm && !value ? 'yes' : value })
  }
  return (
    <form className="space-y-4" onSubmit={submit}>
      <p className="whitespace-pre-wrap break-words text-sm">{step.text}</p>
      {confirm && <p className="text-sm text-muted-foreground">Verify the fingerprint before trusting this host.</p>}
      <label className="block space-y-1 text-sm">
        <span className="block font-medium">{confirm ? 'Verified fingerprint (optional)' : 'SSH response'}</span>
        <input name="response" type={step.kind === 'secret' ? 'password' : 'text'} className={inputClass} maxLength={1022}
          autoComplete="off" autoCapitalize="none" spellCheck={false} />
      </label>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>
        <Button type="submit">{confirm ? 'Trust host key' : 'Continue'}</Button>
      </DialogFooter>
    </form>
  )
}

function Review({ step, onReply, onClose }: EnrollmentStepProps & { step: EnrollmentReview }) {
  return (
    <>
      <p className="break-words text-sm">Connect to <strong>{step.name}</strong> at <code>{step.address}</code>.</p>
      {step.use_own_ssh ? (
        <p className="text-sm text-muted-foreground">This connection will use the hub’s existing SSH setup.</p>
      ) : (
        <>
          <p className="break-words text-sm text-muted-foreground">
            SessionBay will {step.new_file ? 'create' : 'add one restricted key to'} <code>{step.file}</code>{step.new_file ? ' and add this restricted key' : ''}.
            Remove this server in Settings to revoke the key.
          </p>
          <pre className="max-h-32 overflow-y-auto whitespace-pre-wrap break-all rounded-md border p-3 text-xs">{step.line}</pre>
        </>
      )}
      <p className="text-sm text-muted-foreground">Anyone signed in here can use sessions on that server and run programs as the remote SSH user.</p>
      <DialogFooter>
        <Button variant="outline" onClick={onClose}>Cancel</Button>
        <Button onClick={() => onReply({ type: 'approve', id: step.id, approve: true })}>{step.use_own_ssh ? 'Add connection' : 'Install key and add server'}</Button>
      </DialogFooter>
    </>
  )
}
