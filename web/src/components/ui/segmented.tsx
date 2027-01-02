import { useId, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

interface Props {
  options: { value: string; label: ReactNode; disabled?: boolean }[]
  /** One that is not among the options leaves all unselected. */
  value: string
  onChange: (value: string) => void
  id?: string
  'aria-label'?: string
  'aria-labelledby'?: string
  'aria-describedby'?: string
}

/** One of a few, all in sight. */
export function Segmented({ options, value, onChange, ...props }: Props) {
  const name = useId()
  return (
    <div role="radiogroup" className="flex w-full rounded-full border border-input bg-background p-0.5" {...props}>
      {options.map((option) => (
        <label
          key={option.value}
          className={cn(
            'relative flex min-h-10 min-w-0 flex-1 cursor-pointer items-center justify-center rounded-full px-2 text-center text-sm font-medium leading-tight text-muted-foreground hover:text-foreground md:min-h-8',
            'has-[:checked]:bg-accent has-[:checked]:text-foreground has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-50 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring',
          )}
        >
          <input type="radio" name={name} value={option.value} checked={option.value === value} disabled={option.disabled} onChange={() => onChange(option.value)} className="absolute inset-0 cursor-pointer opacity-0" />
          {option.label}
        </label>
      ))}
    </div>
  )
}
