import type { ToastFn } from '@/routes/shellContext'
import { CopyCommand } from '@/components/ui/copy-command'

interface Props {
  step: { do?: string; command?: string; link?: string }
  toast: ToastFn
}

/** The one thing that only the user can do next. */
export function NextStep({ step, toast }: Props) {
  return (
    <div role="status" className="space-y-2">
      <p>{step.do}.</p>
      {step.command && <CopyCommand command={step.command} toast={toast} />}
      {step.link && (
        <a href={step.link} target="_blank" rel="noreferrer" className="min-tap-44 inline-flex items-center break-all underline underline-offset-2">
          {step.link}
        </a>
      )}
    </div>
  )
}
