import type { Recovery } from '@/api/types'
import { Control } from '@/components/settings/controls'
import { wordOf } from '@/lib/config/words'
import type { Draft } from '@/lib/setupText'

const CHOICES: { value: Recovery; about: string }[] = [
  { value: 'resume', about: 'Each session opens again with its conversation, and waits for you.' },
  { value: 'continue', about: 'Each session opens again, and its agent is told to carry on. This costs a model turn for every session that comes back.' },
  { value: 'ask', about: 'Sessions stay closed, and SessionBay offers to reopen each one.' },
  { value: 'off', about: 'Sessions stay closed.' },
]

/** What happens to the sessions that a reboot closed. */
export function RecoveryStep({ draft, onChange }: { draft: Draft; onChange: (next: Draft) => void }) {
  return (
    <div className="space-y-4 text-sm">
      <fieldset className="space-y-2">
        <legend className="font-medium">What should happen to your sessions after this machine reboots?</legend>
        {CHOICES.map(({ value, about }) => (
          <label key={value} className="flex min-h-11 cursor-pointer items-start gap-3 rounded-2xl border border-input bg-background/60 px-3.5 py-2.5 has-[:checked]:border-primary has-[:checked]:bg-accent/60">
            <input type="radio" name="recovery" className="mt-0.5 h-4 w-4 shrink-0 accent-[hsl(var(--primary))]" checked={draft.recovery === value} onChange={() => onChange({ ...draft, recovery: value })} />
            <span className="min-w-0">
              <span className="block font-medium">
                {wordOf(value)}
                {value === 'resume' && ' (recommended)'}
              </span>
              <span className="block text-xs text-muted-foreground">{about}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {draft.recovery === 'continue' && (
        <div className="space-y-1">
          <label htmlFor="setup-go-on" className="font-medium">
            Prompt to go on with
          </label>
          <p id="setup-go-on-about" className="text-muted-foreground">
            The agent is told this after a note that the host rebooted.
          </p>
          <Control
            id="setup-go-on"
            describedBy="setup-go-on-about"
            field={{ path: 'recovery.prompt', type: 'text', default: draft.defaultPrompt, description: '' }}
            value={draft.prompt}
            onSet={(next) => onChange({ ...draft, prompt: typeof next === 'string' ? next : draft.defaultPrompt })}
          />
        </div>
      )}
      <p className="text-muted-foreground">A shell only opens anew in its folder. You can change all of this later in the Settings.</p>
    </div>
  )
}
