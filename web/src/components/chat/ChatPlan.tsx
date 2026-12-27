import { useEffect, useLayoutEffect, useRef, useSyncExternalStore, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { FileCheck } from 'lucide-react'
import type { ChatPlan, ChatPlanChoice } from '@/api/types'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { MAX_ANSWER } from './chatAnswer'
import { TAKES_KEYS } from './chatDialog'
import { planFormOf, type PlanForm, type PlanState } from './chatPlan'
import { ChatText } from './ChatText'
import { isKeyInSight } from './keyInSight'

interface ChatPlanCardProps {
  sessionId: string
  /** null while it is not known yet. */
  plan: ChatPlan | null
  /** The conversation has the text, right above. */
  isAbove: boolean
  canWrite: boolean
  onTerminal: () => void
}

/** ChatPlanCard is the agent's plan, for the user to read and to approve or send back. */
export function ChatPlanCard({ sessionId, plan, isAbove, canWrite, onTerminal }: ChatPlanCardProps) {
  if (!plan) return <Frame><p role="status" className="px-4 py-3.5 text-sm text-muted-foreground">Reading the plan…</p></Frame>
  return (
    <Frame>
      {!plan.id && <Unmatched where={plan.text ? 'below' : isAbove ? 'above' : null} maybeAnswered={plan.maybeAnswered || !plan.text} />}
      {plan.text && (
        <div className="px-4 pt-4 md:px-5">
          <ChatText text={plan.text} />
          {plan.cut && <p className="pt-2 text-[13px] text-muted-foreground">This is the first part. The rest is too long to show here.</p>}
        </div>
      )}
      {plan.id && plan.clipped && (
        <p className="px-4 pt-3 text-[13px] text-warning-foreground md:px-5">
          The session is open in a small window, which has no room for all the choices. Answer in Terminal, or close it there.
        </p>
      )}
      {/* Nobody approves here what they could not read here. */}
      {canWrite && plan.id && !plan.cut && plan.choices.length > 0 ? (
        <Answer plan={plan} form={planFormOf(sessionId, plan.id)} onTerminal={onTerminal} />
      ) : (
        <TerminalOnly onTerminal={onTerminal} />
      )}
    </Frame>
  )
}

/** What Chat knows of a plan that it cannot find on the agent's screen, and where its text is. */
function Unmatched({ where, maybeAnswered }: { where: 'above' | 'below' | null; maybeAnswered: boolean }) {
  if (!where) return <p className="px-4 pt-3.5">Chat does not have the text of this plan. Read it in Terminal, and answer there.</p>
  return (
    <p className="px-4 pt-3.5 text-warning-foreground">
      Chat cannot tell whether the plan {where} is the one on the agent’s screen.{maybeAnswered && ' You may have answered it already.'} Compare it in Terminal, and answer there.
    </p>
  )
}

const TITLE = 'The agent wants your approval for its plan'

const Frame = ({ children }: { children: ReactNode }) => (
  <section aria-label={TITLE} data-asks className="mt-5 overflow-clip rounded-lg border border-warning-border bg-card">
    <h2 className="flex items-center gap-2.5 bg-warning-soft px-4 py-2 text-sm font-semibold text-warning-foreground">
      <FileCheck className="h-4 w-4 shrink-0" />
      {TITLE}
    </h2>
    {children}
  </section>
)

const TerminalOnly = ({ onTerminal }: { onTerminal: () => void }) => (
  <div className="px-4 pb-4 pt-3.5">
    <Button size="sm" className="min-tap-44 max-md:w-full" onClick={onTerminal}>Answer in Terminal</Button>
  </div>
)

function Answer({ plan, form, onTerminal }: { plan: ChatPlan; form: PlanForm; onTerminal: () => void }) {
  const state = useSyncExternalStore(form.subscribe, form.get)
  const { step, ready, problem } = state
  const open = step === 'open'
  usePhysicalKeys(plan, form, open)

  if (step === 'unsure') {
    return (
      <div className="mt-4 border-t border-border px-4 pb-4 pt-3.5">
        <p role="alert" className="text-warning-foreground">Your answer may not have arrived. Look in Terminal to see what the agent has.</p>
        <div className="flex flex-wrap gap-1.5 pt-2.5">
          <Button size="sm" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
          <Button size="sm" variant="ghost" className="min-tap-44" onClick={form.reopen}>Back to the choices</Button>
        </div>
      </div>
    )
  }
  return (
    <>
      <div className="mt-4 grid gap-1.5 border-t border-border px-3 pb-1 pt-3">
        {plan.choices.map((c) => <Choice key={c.number} choice={c} state={state} form={form} />)}
      </div>
      {(problem || !open) && (
        <p role={problem ? 'alert' : 'status'} className={cn('px-4 pt-1.5 text-sm', problem ? 'text-warning-foreground' : 'text-muted-foreground')}>
          {problem ?? (step === 'sending' ? 'Sending your answer. Each step is checked on the agent’s screen.' : 'The agent has your answer')}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-1.5 p-1.5">
        {open && (
          <Button data-key="Escape" size="sm" variant="ghost" className="min-tap-44 gap-2 aria-disabled:cursor-default aria-disabled:opacity-45" aria-disabled={!ready} onClick={form.cancel}>
            Cancel
            <kbd aria-hidden="true" className="hidden rounded-sm border border-current/25 px-1 font-mono text-[11px] font-normal leading-4 opacity-70 pointer-fine:inline">Esc</kbd>
          </Button>
        )}
        <Button size="sm" variant="ghost" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
      </div>
    </>
  )
}

function Choice({ choice, state, form }: { choice: ChatPlanChoice; state: PlanState; form: PlanForm }) {
  const words = useRef<HTMLTextAreaElement>(null)
  const { ready, step, chosen, writing, own, sentBefore } = state
  const open = step === 'open'
  const isWriting = Boolean(choice.own) && writing
  const wasWriting = useRef(isWriting)
  // Before the tap is over, or a phone does not open its keyboard.
  useLayoutEffect(() => {
    if (isWriting && !wasWriting.current) {
      words.current?.focus()
      words.current?.parentElement?.scrollIntoView({ block: 'nearest' })
    }
    wasWriting.current = isWriting
  }, [isWriting])
  return (
    <div className={cn('rounded-md border border-input transition-opacity', chosen === choice.number && 'border-primary', !open && chosen !== choice.number && 'opacity-50')}>
      <button
        type="button"
        data-key={choice.number}
        disabled={!open}
        // One that is off for a moment still has to notice the finger.
        aria-disabled={!ready}
        aria-expanded={choice.own ? isWriting : undefined}
        onClick={() => flushSync(() => form.choose(choice))}
        className="flex min-h-11 w-full items-baseline gap-3 rounded-md px-3.5 py-2.5 text-left font-medium leading-snug enabled:hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring aria-disabled:cursor-default"
      >
        <span className="font-normal text-muted-foreground">{choice.number}</span>
        <span className="min-w-0 flex-1 break-words">
          {choice.label}
          {choice.detail && <span className="block text-sm font-normal text-muted-foreground">{choice.detail}</span>}
        </span>
      </button>
      {isWriting && (
        <div className="px-3 pb-3">
          <textarea
            ref={words}
            rows={2}
            disabled={!open}
            aria-label={choice.label}
            placeholder="What should be different?"
            maxLength={MAX_ANSWER}
            value={own}
            onChange={(e) => form.write(e.target.value)}
            className="block max-h-40 w-full resize-none rounded-sm border border-input bg-background px-2.5 py-2 text-base leading-normal [field-sizing:content] placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-70"
          />
          {sentBefore && open && <p className="pt-1.5 text-sm text-warning-foreground">The agent may have this already.</p>}
          <Button size="sm" className="mt-2 min-tap-44 max-md:w-full" disabled={!open || !own.trim()} onClick={() => form.sendOwn(choice)}>
            Send changes
          </Button>
        </div>
      )}
    </div>
  )
}

/** The keys of a real keyboard do what they do in the agent's own dialog, while no field takes them. */
function usePhysicalKeys(plan: ChatPlan, form: PlanForm, open: boolean) {
  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      const at = e.target instanceof Element ? e.target : null
      if (e.defaultPrevented || e.repeat || e.ctrlKey || e.metaKey || e.altKey || at?.closest(TAKES_KEYS)) return
      // Who still types what they were writing has not read it.
      form.settle()
      const choice = plan.choices.find((c) => String(c.number) === e.key)
      if ((!choice && e.key !== 'Escape') || !isKeyInSight(e.key)) return
      e.preventDefault()
      if (choice) form.choose(choice)
      else form.cancel()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [plan, form, open])
}
