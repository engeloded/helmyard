import type { AccessRule } from '@/api/remote'
import type { ToastFn } from '@/routes/shellContext'
import { AccessSteps } from './AccessSteps'
import { Field } from './Field'
import { hostOf } from './hostOf'

export type Values = AccessRule & { origin: string }

interface Props {
  values: Values
  /** The tunnel has its name already. */
  named: boolean
  busy: boolean
  toast: ToastFn
  onChange: (name: keyof Values, value: string) => void
}

/** What the user gives, in the order in which it comes to be: the name, the application, and what that shows. */
export function CloudflareFields({ values, named, busy, toast, onChange }: Props) {
  const field = (name: keyof Values) => ({ value: values[name], readOnly: busy, onChange: (value: string) => onChange(name, value) })
  return (
    <>
      <Field
        label="The https address of this SessionBay"
        type="url"
        inputMode="url"
        placeholder="https://sessionbay.example.com"
        hint={named ? 'To use another name, remove this address first.' : 'A new name in your domain at Cloudflare, with one part before the domain.'}
        {...field('origin')}
        readOnly={busy || named}
      />
      <AccessSteps host={hostOf(values.origin)} toast={toast} />
      <Field label="Team name" placeholder="my-team" hint="In Zero Trust, under Settings." {...field('team')} />
      <Field
        label="Application Audience (AUD) Tag"
        hint="64 digits and letters. In Access controls > Applications > Edit > Additional settings."
        {...field('audience')}
      />
      <Field label="Your e-mail address" type="email" inputMode="email" placeholder="me@example.com" hint="The one that the policy allows." {...field('email')} />
    </>
  )
}
