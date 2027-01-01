import { useId, type ComponentProps, type ReactNode } from 'react'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

type Props = Omit<ComponentProps<typeof Input>, 'onChange'> & { label: string; hint: ReactNode; onChange: (value: string) => void }

/** A field of a value that is taken over from elsewhere, so nothing corrects or completes it. */
export function Field({ label, hint, onChange, ...input }: Props) {
  const id = useId()
  return (
    <div className="space-y-2">
      <Label htmlFor={id} className="block leading-snug">
        {label}
      </Label>
      <Input
        id={id}
        autoCapitalize="none"
        autoCorrect="off"
        autoComplete="off"
        spellCheck={false}
        aria-describedby={`${id}-hint`}
        onChange={(event) => onChange(event.target.value)}
        className="min-tap-44 font-mono read-only:text-muted-foreground"
        {...input}
      />
      <p id={`${id}-hint`} className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
        {hint}
      </p>
    </div>
  )
}
