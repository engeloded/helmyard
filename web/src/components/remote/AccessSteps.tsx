import type { ToastFn } from '@/routes/shellContext'
import { CopyCommand } from '@/components/ui/copy-command'

const DASHBOARD = 'https://one.dash.cloudflare.com'

/** The Access application, which the user makes before the address exists. `host` is "" while none is typed. */
export function AccessSteps({ host, toast }: { host: string; toast: ToastFn }) {
  return (
    <div className="space-y-2 rounded-xl border border-input px-3 py-2 [overflow-wrap:anywhere]">
      <p className="font-medium">First make an Access application for this name</p>
      <ol className="list-decimal space-y-1 pl-5">
        <li>
          Open{' '}
          <a href={DASHBOARD} target="_blank" rel="noreferrer" className="break-all underline underline-offset-2">
            {DASHBOARD}
          </a>
          , then Access controls &gt; Applications &gt; Create new application.
        </li>
        <li>
          Choose Self-hosted and private, then Add public hostname: exactly {host ? 'this name.' : 'the name of your address.'}
          {host && (
            <div className="mt-1">
              <CopyCommand command={host} label="Copy the name" toast={toast} />
            </div>
          )}
        </li>
        <li>Add a policy: Action Allow, Include &gt; Emails, with only your own e-mail address.</li>
        <li>Save it.</li>
      </ol>
      <p className="text-xs text-muted-foreground">A one-time PIN by e-mail works as the sign-in without any other provider: Integrations &gt; Identity providers.</p>
    </div>
  )
}
