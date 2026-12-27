import { useState, type ReactNode } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { Check, LoaderCircle, X } from 'lucide-react'
import { EditorSetup } from '@/components/editor/EditorSetup'
import { AgentHooks } from '@/components/setup/AgentHooks'
import { CodexUpdates } from '@/components/setup/CodexUpdates'
import { agentName } from '@/lib/agentNames'
import { FolderStep } from '@/components/setup/FolderStep'
import { NetworkWarning } from '@/components/settings/NetworkWarning'
import { ListenStep } from '@/components/setup/ListenStep'
import { NtfyStep } from '@/components/setup/NtfyStep'
import { Button } from '@/components/ui/button'
import { useAgentHooks } from '@/hooks/useAgentHooks'
import { useEditorSetup } from '@/hooks/useEditorSetup'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useSetup, type Outcome } from '@/hooks/useSetup'
import { errorMessage } from '@/lib/errorMessage'
import { isLoopback, writeListen } from '@/lib/listen'
import { applyDraft, wrongDraft } from '@/lib/setupText'

const STEPS = ['Agents', 'Shell and folders', 'Address', 'Phone alerts', 'Editor', 'Finish'] as const

function Result({ outcome, look }: { outcome: Outcome; look: string }) {
  const command = (text: string) => <code className="break-all font-mono text-foreground">{text}</code>
  switch (outcome.kind) {
    case 'restarting':
      return (
        <p role="status" data-restarting className="flex items-center gap-2 font-medium">
          <LoaderCircle aria-hidden="true" className="h-4 w-4 animate-spin" />
          Helmyard restarts. This page goes on by itself. The sessions keep running.
        </p>
      )
    case 'moved':
      return (
        <p role="status" data-restarting>
          <strong className="font-semibold">Saved. Helmyard moves to port {outcome.port}, so this page ends here.</strong> Run {command('helmyard login')} on the machine and open the link it prints.
        </p>
      )
    case 'by-hand':
      return (
        <p role="status" className="break-words">
          <strong className="font-semibold">Saved, but not in force yet.</strong> Restart it yourself: {outcome.how}.
        </p>
      )
    case 'late':
      return (
        <p role="alert">
          <strong className="font-semibold">Helmyard has not come back.</strong> Look at it on the machine: {command(look)}. The old configuration is kept beside the new one.
        </p>
      )
  }
}

/** The setup of a new install. Each step can be passed over, and the Settings lead back here. */
export function SetupPage() {
  const navigate = useNavigate()
  const setup = useSetup(() => void navigate({ to: '/' }))
  const hooks = useAgentHooks()
  const editor = useEditorSetup()
  const hasEditor = editor.setup?.supported ?? false
  const steps = STEPS.filter((name) => name !== 'Editor' || hasEditor)
  const [step, setStep] = useState(0)
  const name = steps[step]
  usePageTitle('Setup')
  const { info, file, settings, draft, setDraft, failure, saving, outcome } = setup

  let body: ReactNode = <p className="animate-pulse py-10 text-center text-muted-foreground">Looking around…</p>
  let wrong = ''
  if (file && !settings) {
    body = <p className="break-words">The configuration cannot be changed from here: {file.withheld ?? 'it is not valid'}. Its file is {file.path}. The Settings say more.</p>
    wrong = 'unusable'
  } else if (info && file && settings && draft) {
    wrong = wrongDraft(draft)
    if (name === 'Agents') {
      body = (
        <div className="space-y-4">
          <ul className="space-y-2">
            {info.agents.map(({ harness, program }) => (
              <li key={harness} className="flex items-start gap-2">
                {program ? <Check aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-primary" /> : <X aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />}
                <span className="min-w-0">
                  <span className="font-medium">{agentName(harness)}</span>{' '}
                  <span className="break-all text-muted-foreground">{program ? program : 'is not found. Install it, then open this page again.'}</span>
                </span>
              </li>
            ))}
          </ul>
          {info.agents.some(({ harness, program }) => harness === 'codex' && program) && (
            <CodexUpdates skips={draft.codexSkipsUpdates} onChange={(codexSkipsUpdates) => setDraft({ ...draft, codexSkipsUpdates })} />
          )}
          {!hooks.items && !hooks.failure && <p className="animate-pulse text-muted-foreground">Looking at the hooks…</p>}
          <AgentHooks hooks={hooks} />
          {hooks.items && hooks.items.length > 0 && hooks.items.every((item) => item.state === 'ok') && <p>The hooks are in place, so Helmyard can tell when an agent needs you.</p>}
        </div>
      )
    } else if (name === 'Shell and folders') {
      body = <FolderStep draft={draft} onChange={setDraft} />
    } else if (name === 'Address') {
      body = <ListenStep info={info} listen={draft.listen} onChange={(listen) => setDraft({ ...draft, listen })} />
    } else if (name === 'Phone alerts') {
      body = (
        <NtfyStep
          draft={draft}
          onChange={setDraft}
          origins={settings.allowed_origins}
          listen={info.listen.by === '' ? writeListen(draft.listen) : info.listen.address}
          text={() => applyDraft(file.text, settings, draft, info).text}
        />
      )
    } else if (name === 'Editor') {
      body = <EditorSetup editor={editor} />
    } else {
      let changes: { what: string; is: string }[] = []
      try {
        if (!wrong) changes = applyDraft(file.text, settings, draft, info).changes
      } catch (error) {
        wrong = errorMessage(error)
      }
      body = (
        <div className="space-y-3">
          {changes.length === 0 && !wrong && <p>Nothing changes in the configuration.</p>}
          {changes.length > 0 && (
            <>
              <p className="break-words">
                This is written to <code className="break-all font-mono text-[13px]">{file.path}</code>, and Helmyard restarts. The sessions keep running.
              </p>
              <ul className="space-y-2">
                {changes.map(({ what, is }) => (
                  <li key={what}>
                    <span className="text-muted-foreground">{what}</span>
                    <code className="mt-0.5 block break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{is}</code>
                  </li>
                ))}
              </ul>
              {info.listen.by === '' && !isLoopback(draft.listen.host) && <NetworkWarning />}
            </>
          )}
        </div>
      )
    }
  }

  const isLast = step === steps.length - 1
  // Finishing restarts the daemon, which would cut the install off.
  const editorBusy = editor.setup?.supported === true && editor.setup.job?.running === true
  return (
    <div className="mx-auto max-w-2xl space-y-5">
      <h1 className="text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">Setup</h1>
      <ol aria-label="Steps" className="flex flex-wrap gap-x-4 gap-y-1 px-1.5 text-sm text-muted-foreground">
        {steps.map((name, i) => (
          <li key={name} aria-current={i === step ? 'step' : undefined} className="aria-[current]:font-semibold aria-[current]:text-foreground">
            {i + 1}. {name}
          </li>
        ))}
      </ol>
      <section aria-label={name} className="glass rounded-[1.375rem] p-4 text-sm md:p-6">
        {outcome ? <Result outcome={outcome} look={file?.restart.look ?? 'helmyard doctor'} /> : body}
      </section>
      {(failure || (wrong && wrong !== 'unusable' && step > 0)) && !outcome && (
        <div role="alert" className="space-y-2 break-words rounded-2xl border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive-text">
          <p>{failure ?? wrong}</p>
          {!file && (
            <Button variant="outline" size="sm" className="text-foreground" onClick={() => void setup.load()}>
              Try again
            </Button>
          )}
        </div>
      )}
      {!outcome && (
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="ghost" onClick={() => void setup.skip()} disabled={saving}>
            Skip the setup
          </Button>
          <span className="flex-1" />
          {step > 0 && (
            <Button variant="outline" onClick={() => setStep(step - 1)} disabled={saving}>
              Back
            </Button>
          )}
          {isLast ? (
            <Button onClick={() => void setup.finish()} disabled={saving || editorBusy || wrong !== '' || !draft}>
              {saving ? 'Saving…' : 'Finish'}
            </Button>
          ) : (
            <Button onClick={() => setStep(step + 1)} disabled={!draft || wrong !== ''}>
              Next
            </Button>
          )}
        </div>
      )}
      {!outcome && isLast && editorBusy && <p className="px-1.5 text-sm text-muted-foreground">You can finish once VS Code is done, since Helmyard may restart then.</p>}
    </div>
  )
}
