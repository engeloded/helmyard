import { inputClass } from '@/components/settings/inputClass'
import { Switch } from '@/components/ui/switch'
import { randomTopic } from '@/lib/ntfy'
import type { Draft } from '@/lib/setupText'
import { LinkNote, NtfyTest } from './Ntfy'

const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

interface Props {
  draft: Draft
  onChange: (next: Draft) => void
  origins: string[]
  /** The address that the remote access adds, if any. */
  remote?: string
  listen: string
  /** The configuration with what is chosen here. */
  text: () => string
}

/** Alerts to a phone through ntfy. Off unless the user turns it on. */
export function NtfyStep({ draft, onChange, origins, remote, listen, text }: Props) {
  const { ntfy } = draft
  const set = (change: Partial<Draft['ntfy']>) => onChange({ ...draft, ntfy: { ...ntfy, ...change } })
  const field = (label: string, detail: string, value: string, put: (next: string) => void, placeholder: string) => (
    <label className="block space-y-1">
      <span className="font-medium">{label}</span>
      <input className={`${inputClass} font-mono md:text-[13px]`} aria-label={label} placeholder={placeholder} value={value} onChange={(e) => put(e.target.value.trim())} {...plain} />
      <span className="block text-muted-foreground">{detail}</span>
    </label>
  )
  const check = (label: string, checked: boolean, put: (next: boolean) => void) => (
    <div className="flex min-h-11 items-center justify-between gap-3">
      <span className="font-medium">{label}</span>
      <Switch aria-label={label} checked={checked} onChange={put} />
    </div>
  )
  return (
    <div className="space-y-4 text-sm">
      <p className="text-muted-foreground">The ntfy app can tell your phone when an agent needs you or has finished. You can leave this off.</p>
      {check('Send alerts through ntfy', ntfy.enabled, (enabled) => set({ enabled, topic: ntfy.topic || (enabled ? randomTopic() : '') }))}
      {ntfy.enabled && (
        <>
          {field('Server', 'ntfy.sh, or one of your own.', ntfy.server, (server) => set({ server }), 'https://ntfy.sh')}
          {field('Topic', 'Subscribe to it in the ntfy app. On a public server anyone who knows the topic can read it, so keep it long and random.', ntfy.topic, (topic) => set({ topic }), 'a long random name')}
          {field('Token variable', 'Only for a protected topic: the name of the variable that holds the access token, set for the daemon. Never the token itself.', ntfy.tokenEnv, (tokenEnv) => set({ tokenEnv }), 'NTFY_TOKEN')}
          <div>
            {check('Include what the agent said', ntfy.includeText, (includeText) => set({ includeText }))}
            <p className="text-muted-foreground">This text goes to the ntfy server. The session’s name is sent even with this off.</p>
          </div>
          {field('Public URL', 'Where you open SessionBay from your phone. You can leave this empty.', draft.publicUrl, (publicUrl) => onChange({ ...draft, publicUrl }), 'https://sessionbay.example.com')}
          <LinkNote publicUrl={draft.publicUrl} origins={origins} remote={remote} listen={listen} />
          <NtfyTest text={text} />
        </>
      )}
    </div>
  )
}
