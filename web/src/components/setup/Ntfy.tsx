import { useState } from 'react'
import { testNtfy } from '@/api/client'
import { Button } from '@/components/ui/button'
import { setValue, valueAt, type Group } from '@/lib/config/configText'
import { errorMessage } from '@/lib/errorMessage'
import { linkBase, randomTopic } from '@/lib/ntfy'

/** Says which address the links in alerts open. */
export function LinkNote({ publicUrl, origins, remote = '', listen }: { publicUrl: string; origins: string[]; remote?: string; listen: string }) {
  const { base, from } = linkBase(publicUrl, origins, remote, listen)
  return (
    <p className="break-words text-muted-foreground">
      Links in alerts open <code className="break-all font-mono text-foreground">{base}</code>, from {from}. A phone has to be able to reach it.
    </p>
  )
}

/** Sends a test message as the configuration in text would. */
export function NtfyTest({ text }: { text: () => string }) {
  const [result, setResult] = useState<{ failed: boolean; says: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const send = async () => {
    setBusy(true)
    setResult(null)
    try {
      await testNtfy(text())
      setResult({ failed: false, says: 'Sent. It shows in the ntfy app when you are subscribed to the topic.' })
    } catch (error) {
      setResult({ failed: true, says: errorMessage(error) })
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="space-y-1.5">
      <Button variant="outline" size="sm" onClick={() => void send()} disabled={busy}>
        Send test
      </Button>
      {result && (
        <p role={result.failed ? 'alert' : 'status'} className={result.failed ? 'break-words text-destructive-text' : 'break-words text-muted-foreground'}>
          {result.says}
        </p>
      )}
    </div>
  )
}

/** Under the alerts of the Settings, while ntfy is on. */
export function NtfySettings({ text, root, remote, edit }: { text: string; root: Group; remote?: string; edit: (make: (text: string) => string) => void }) {
  if (valueAt(root, ['alerts', 'ntfy', 'enabled']) !== true) return null
  const origins = valueAt(root, ['allowed_origins'])
  const word = (path: string[]) => {
    const value = valueAt(root, path)
    return typeof value === 'string' ? value : ''
  }
  return (
    <div className="space-y-2 py-3 text-sm">
      <Button variant="outline" size="sm" onClick={() => edit((now) => setValue(now, ['alerts', 'ntfy', 'topic'], randomTopic()))}>
        Use a random topic
      </Button>
      <LinkNote publicUrl={word(['public_url'])} origins={Array.isArray(origins) ? origins.map(String) : []} remote={remote} listen={word(['listen']) || '127.0.0.1:7171'} />
      <NtfyTest text={() => text} />
    </div>
  )
}
