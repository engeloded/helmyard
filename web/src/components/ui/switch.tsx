import { cn } from '@/lib/utils'

interface Props {
  id?: string
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  'aria-label'?: string
  'aria-describedby'?: string
}

/** On or off, at once. */
export function Switch({ checked, onChange, ...props }: Props) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={() => onChange(!checked)}
      className="group/switch relative inline-flex min-tap-44 shrink-0 items-center rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50"
      {...props}
    >
      <span className={cn('flex h-7 w-12 items-center rounded-full border p-0.5 transition-colors', checked ? 'border-primary bg-primary' : 'border-input bg-background')}>
        <span className={cn('h-5 w-5 rounded-full transition-transform', checked ? 'translate-x-5 bg-primary-foreground' : 'bg-muted-foreground')} />
      </span>
    </button>
  )
}
