const CHOICES = [
  { skips: true, label: 'Skip the check (recommended)', about: 'You update Codex yourself, with codex update.' },
  { skips: false, label: 'Keep it', about: 'Codex can ask at the start of a session. Answer in its terminal.' },
]

/** The choice about the look of Codex for its own new versions. */
export function CodexUpdates({ skips, onChange }: { skips: boolean; onChange: (skips: boolean) => void }) {
  return (
    <fieldset className="space-y-2">
      <legend className="font-medium">Codex’s update check</legend>
      <p className="text-muted-foreground">
        Accepting an update inside a session closes it. This is only for sessions that SessionBay starts, and nothing is written into Codex’s config.
      </p>
      {CHOICES.map((choice) => (
        <label key={choice.label} className="flex min-h-11 cursor-pointer items-start gap-2 py-1">
          <input type="radio" name="codex-updates" className="mt-1 accent-primary" checked={skips === choice.skips} onChange={() => onChange(choice.skips)} />
          <span>
            <span className="block">{choice.label}</span>
            <span className="block text-muted-foreground">{choice.about}</span>
          </span>
        </label>
      ))}
    </fieldset>
  )
}
