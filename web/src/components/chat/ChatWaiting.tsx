import { useId, useRef, useSyncExternalStore, type KeyboardEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronDown, ListChecks, Mail, MessageCircleQuestionMark, Server, ShieldAlert, TriangleAlert } from 'lucide-react'
import type { ChatKey, ChatQuestion, ChatQuestionRef, ScreenAnswer, ServersPage, Wait } from '@/api/types'
import { Button } from '@/components/ui/button'
import { useBackLayer } from '@/lib/backLayers'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'
import { answerFormOf, canType, isComplete, MAX_ANSWER, type AnswerForm, type Draft } from './chatAnswer'
import type { AgentDialog, DialogOption } from './chatDialog'
import type { Outgoing } from './chatOutbox'
import { ChatServers, isOnlyPage, serversTitle } from './ChatServers'
import { ScreenText } from './ScreenText'

interface CardProps {
  title: string
  icon?: ReactNode
  /** Nothing holds the agent. */
  calm?: boolean
  /** What goes on, '' for nothing now. It has a place of its own, so that nothing moves when it goes. */
  says?: string
  children: ReactNode
}

// "clip" lets the line with the progress stick to the top of the list.
const CARD = 'mt-5 overflow-clip rounded-lg border'

function Card({ title, icon, calm, says, children }: CardProps) {
  return (
    <section aria-label={title} data-asks className={cn(CARD, 'bg-card', calm ? 'border-telemetry-border' : 'border-warning-border')}>
      <div className={cn('flex items-center gap-2.5 px-4 py-2 text-sm', calm ? 'bg-telemetry-soft text-telemetry' : 'bg-warning-soft text-warning-foreground')}>
        <h2 className="flex min-w-0 items-center gap-2.5 font-semibold">
          {icon || <MessageCircleQuestionMark className="h-4 w-4 shrink-0" />}
          {title}
        </h2>
        {says !== undefined && <span role="status" className="ml-auto w-[4.5rem] shrink-0 text-right">{says}</span>}
      </div>
      {children}
    </section>
  )
}

const OPENING = 'Opening…'

const Footer = ({ children }: { children: ReactNode }) => <div className="flex flex-wrap items-center gap-1.5 px-4 pb-4 pt-2.5">{children}</div>

interface ChatQuestionsProps {
  sessionId: string
  /** Where the conversation has the questions. */
  conversation: string
  entry: string
  questions: ChatQuestion[]
  /** The agent goes on without the answer. */
  calm?: boolean
  /** SessionBay can type into the session. */
  canWrite: boolean
  onTerminal: () => void
}

/** ChatQuestions is where the user answers what the agent asks. */
export function ChatQuestions({ sessionId, conversation, entry, questions, calm, canWrite: writes, onTerminal }: ChatQuestionsProps) {
  const canWrite = writes && (calm || canType(questions))
  const ref: ChatQuestionRef = { conversation, entry }
  const form = answerFormOf(sessionId, ref, questions)
  const { drafts, step, declined, problem } = useSyncExternalStore(form.subscribe, form.get)
  const card = useRef<HTMLDivElement>(null)
  const done = drafts.filter(isComplete).length

  if (step === 'unsure') {
    return (
      <Card title={declined ? 'The question may still be open' : 'Your answer may not have arrived'} icon={<TriangleAlert className="h-4 w-4 shrink-0" />}>
        <p className="px-4 pt-3.5">
          {declined
            ? 'The agent’s conversation does not say that it was closed. Look in Terminal to see what the agent has.'
            : 'The agent’s conversation does not have it. A part of it may be filled in already: look in Terminal, and finish it there.'}
        </p>
        <Footer>
          <Button size="sm" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
          <Button size="sm" variant="ghost" className="min-tap-44" onClick={form.reopen}>Back to the question</Button>
        </Footer>
      </Card>
    )
  }

  const goOn = () => show(card.current?.querySelectorAll('fieldset')[drafts.findIndex((d) => !isComplete(d))])
  const show = (question?: Element) => {
    question?.scrollIntoView({ block: 'start', behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }
  /** Enter in the user's own words: sends once nothing is left to answer. */
  const enter = (from: number) => {
    if (!isComplete(drafts[from])) return
    const open = drafts.flatMap((d, i) => (isComplete(d) ? [] : [i]))
    if (open.length === 0) return void form.send()
    const next = card.current?.querySelectorAll('fieldset')[open.find((i) => i > from) ?? open[0]]
    const field = next?.querySelector<HTMLElement>('textarea') ?? next?.querySelector<HTMLElement>('input')
    field?.focus({ preventScroll: true })
    show(next)
  }
  const given = step !== 'open'
  const title = step === 'sending' ? (declined ? 'Closing the question' : 'Sending your answer') : step === 'sent' ? (declined ? 'The question was closed' : 'Your answer was sent') : calm ? 'The agent has a question' : 'Waiting for your choice'
  return (
    <Card title={title} calm={calm || given} icon={step === 'sending' && <span aria-hidden="true" className="h-4 w-4 shrink-0 animate-spin rounded-full border-2 border-current/30 border-t-current motion-reduce:animate-none" />}>
      <div ref={card}>
        {canWrite && !given && questions.length > 1 && (
          <button
            type="button"
            onClick={goOn}
            disabled={done === questions.length}
            className="sticky top-[var(--chat-pin)] z-[1] flex min-h-11 w-full items-center justify-between gap-3 border-b border-border bg-card px-4 text-sm font-medium enabled:hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
          >
            <span className="tabular-nums">{done} of {questions.length} answered</span>
            {done < questions.length && (
              <span className="flex items-center gap-1.5 text-primary">
                Next question
                <ChevronDown className="h-4 w-4" />
              </span>
            )}
          </button>
        )}
        <div className="divide-y divide-border">
          {questions.map((q, i) => (
            <Question key={i} question={q} index={i} draft={drafts[i]} form={form} disabled={given || !canWrite} canWrite={canWrite} onEnter={() => enter(i)} />
          ))}
        </div>
      </div>
      {problem && <p role="alert" className="px-4 pt-2 text-sm text-warning-foreground">{problem}</p>}
      <Footer>
        {!canWrite ? (
          <Button size="sm" className="min-tap-44 max-md:w-full" onClick={onTerminal}>Answer in Terminal</Button>
        ) : given ? (
          <p role="status" className="py-1.5 text-sm text-muted-foreground">{step === 'sending' ? 'Each step is checked on the agent’s screen' : 'The agent has it'}</p>
        ) : (
          <>
            <Button size="sm" className="min-tap-44" disabled={done < questions.length} onClick={() => void form.send()}>
              {questions.length > 1 ? `Send ${questions.length} answers` : 'Send answer'}
            </Button>
            {!calm && (
              <>
                <Button size="sm" variant="ghost" className="min-tap-44" onClick={() => void form.decline()}>Don’t answer</Button>
                <Button size="sm" variant="ghost" className="min-tap-44" onClick={onTerminal}>Terminal</Button>
              </>
            )}
          </>
        )}
      </Footer>
    </Card>
  )
}

interface QuestionProps {
  question: ChatQuestion
  index: number
  draft: Draft
  form: AnswerForm
  disabled: boolean
  canWrite: boolean
  /** Enter in the user's own words, where it is no new line. */
  onEnter: () => void
}

function Question({ question, index, draft, form, disabled, canWrite, onEnter }: QuestionProps) {
  const name = useId()
  const own = useRef<HTMLTextAreaElement>(null)
  const touch = useCoarsePointer()
  const onKeyDown = (e: KeyboardEvent) => {
    // As in the message box: not the Enter that ends the composition of a character.
    if (e.key !== 'Enter' || e.nativeEvent.isComposing || e.keyCode === 229 || touch || e.shiftKey || e.altKey) return
    e.preventDefault()
    onEnter()
  }
  const type = question.multi ? 'checkbox' : 'radio'
  const options = question.options ?? []
  return (
    <fieldset disabled={disabled} className="min-w-0 scroll-mt-[calc(var(--chat-pin)+2.75rem)] px-4 pb-1.5 pt-3.5">
      <legend className="float-left mb-2 w-full whitespace-pre-wrap break-words text-base font-medium leading-snug">
        {question.text}
        {question.multi && <span className="mt-0.5 block text-[13px] font-normal text-muted-foreground">Choose one or more</span>}
      </legend>
      <div className="clear-both space-y-0.5">
        {options.map((o, n) => (
          <Option key={n} type={type} name={name} checked={draft.choices.includes(n)} faded={disabled && canWrite} onChange={() => form.choose(index, n)} label={o.label}>
            {o.description && <span className="block text-sm text-muted-foreground">{o.description}</span>}
          </Option>
        ))}
        {canWrite && (
          <div>
            {options.length > 0 && (
              <Option
                type={type}
                name={name}
                checked={draft.ownChosen}
                faded={disabled}
                onChange={() => form.chooseOwn(index)}
                onTap={() => {
                  // At once, so that a phone opens its keyboard. Arrow keys only pass by.
                  flushSync(() => form.chooseOwn(index))
                  own.current?.focus()
                }}
                label="Something else"
              />
            )}
            {draft.ownChosen && (
              <textarea
                ref={own}
                rows={2}
                aria-label={`Your own answer to: ${question.text}`}
                placeholder="Write your answer"
                maxLength={MAX_ANSWER}
                value={draft.own}
                onChange={(e) => form.write(index, e.target.value)}
                onKeyDown={onKeyDown}
                className="mb-2 mt-1 block w-full resize-none rounded-sm border border-input bg-background px-2.5 py-2 text-base leading-normal [field-sizing:content] max-h-40 placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-70"
              />
            )}
          </div>
        )}
      </div>
    </fieldset>
  )
}

interface OptionProps {
  type: 'checkbox' | 'radio'
  name: string
  checked: boolean
  /** What was not chosen steps back once the answer is on its way. */
  faded: boolean
  onChange: () => void
  /** Takes a tap in place of onChange. */
  onTap?: () => void
  label: string
  children?: ReactNode
}

function Option({ type, name, checked, faded, onChange, onTap, label, children }: OptionProps) {
  return (
    <label
      onClick={onTap && ((e) => {
        if (e.target instanceof HTMLInputElement || e.currentTarget.control?.matches(':disabled')) return
        // Else WebKit gives the focus to the input, after all handlers.
        e.preventDefault()
        onTap()
      })}
      className={cn(
        '-mx-2 flex min-h-11 gap-3 rounded-md px-2.5 py-2 leading-normal has-[:enabled]:cursor-pointer has-[:enabled]:hover:bg-accent/60 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring',
        checked && 'bg-primary/10 shadow-[inset_0_0_0_1.5px_hsl(var(--primary))]',
        faded && !checked && 'opacity-50',
      )}
    >
      <input type={type} name={name} checked={checked} onChange={onChange} className={cn(
          'mt-[3px] grid h-[18px] w-[18px] shrink-0 appearance-none place-items-center border-[1.5px] border-muted-foreground checked:border-primary checked:bg-primary focus-visible:outline-none',
          onTap && 'pointer-events-none',
          type === 'radio'
            ? "rounded-full checked:after:h-1.5 checked:after:w-1.5 checked:after:rounded-full checked:after:bg-primary-foreground checked:after:content-['']"
            : "rounded-[4px] checked:after:h-[5px] checked:after:w-[9px] checked:after:-translate-y-px checked:after:-rotate-45 checked:after:border-b-2 checked:after:border-l-2 checked:after:border-primary-foreground checked:after:content-['']",
        )} />
      <span className="min-w-0 flex-1 break-words">
        <span className="font-medium">{label}</span>
        {children}
      </span>
    </label>
  )
}

interface ChatDialogProps {
  /** What the session is known to wait for. */
  wait?: Wait
  /** The command that opened a menu there. */
  menu: string | null
  screen: AgentDialog
  canWrite: boolean
  /** The session's folder, which a question about trusting it is about. */
  folder?: string
  onTerminal: () => void
}

/** ChatDialog shows what holds the agent on its screen only, such as a permission, or a menu that
 *  a command opened. */
export function ChatDialog({ wait, menu, screen, canWrite, folder, onTerminal }: ChatDialogProps) {
  const servers = screen.dialog?.servers
  if (servers) {
    return (
      <Card title={serversTitle(servers)} calm says={screen.opening ? OPENING : ''} icon={<Server className="h-4 w-4 shrink-0" />}>
        <ChatServers key={`${servers.kind} ${servers.title}`} page={servers} screen={screen} />
        {screen.dialog?.waits && <p role="status" className="px-4 pt-2 text-sm text-warning-foreground">The agent waits for an answer behind this menu. Close the menu to see what it asks.</p>}
        <Footer>
          {canWrite && <CloseDialog screen={screen} does={isOnlyPage(servers) ? 'Close' : 'Back'} />}
          <Button size="sm" variant="ghost" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
        </Footer>
      </Card>
    )
  }
  if (screen.hold === 'low') {
    return (
      <Card title="The terminal is too low" icon={<TriangleAlert className="h-4 w-4 shrink-0" />}>
        <p className="px-4 pt-3.5">
          {wait ? 'The agent waits for your answer, but a terminal' : 'A terminal'} that is open for this session has too few rows to show it, so Chat cannot tell what is there. Make that terminal larger or close it. Then you can go on here.
        </p>
        <Footer>
          <Button size="sm" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
        </Footer>
      </Card>
    )
  }
  const { isMenu } = screen
  const cutOff = !isMenu && screen.dialog?.whole === false
  const here = canWrite && !cutOff
  const answers = here && screen.dialog !== null
  const footer = (
    <>
      {cutOff && <p className="px-4 pt-3 text-base font-medium leading-snug">{screen.dialog?.unread ? 'Chat does not know this kind of question, so it cannot answer it. Read it in Terminal and answer there.' : 'Not all of this is on the agent’s screen. Read the rest in Terminal and answer there.'}</p>}
      {!cutOff && !isMenu && screen.dialog?.shortened && <p className="px-4 pt-3 text-sm font-medium leading-snug">The agent shows only part of this, in Terminal too.</p>}
      {screen.timeLeft && !screen.spent && <p className="px-4 pt-2 text-sm font-medium leading-snug">The agent goes on without you in {screen.timeLeft}.</p>}
      {answers && (
        <p role="status" className={cn('min-h-5 px-4 pt-2 text-[13px]', screen.problem ? 'text-warning-foreground' : 'text-muted-foreground')}>
          {screen.problem ?? (screen.spent ? 'Answered. Waiting for the agent to go on.' : screen.settling && !screen.opening ? 'This is new on the screen. Read it first.' : null)}
        </p>
      )}
      <div className={cn('flex flex-wrap items-center gap-1.5', here ? 'p-1.5' : 'px-4 pb-4 pt-2.5')}>
        {answers && !screen.stays && <DialogControls screen={screen} close={isMenu ? 'Close' : 'Cancel'} />}
        <Button size="sm" variant={here ? 'ghost' : 'default'} className={cn('min-tap-44', !here && 'max-md:w-full')} onClick={onTerminal}>
          {here || isMenu ? 'Open Terminal' : 'Answer in Terminal'}
        </Button>
      </div>
    </>
  )
  const text = (
    <>
      {screen.start && folder && <p className="break-all px-4 pt-3 text-sm text-muted-foreground">Folder: {folder}</p>}
      <DialogScreen screen={screen} canWrite={canWrite} />
    </>
  )
  // Of a long text the end is out of sight, so the way on comes first.
  const body = cutOff ? <>{footer}<div className="pb-2 md:pb-4 [&>*]:mt-0">{text}</div></> : <>{text}{isMenu ? <div className="sticky bottom-0 z-[1] bg-card">{footer}</div> : footer}</>
  if (isMenu) return <Card title={menu ?? 'Open on the agent’s screen'} calm says={screen.opening ? OPENING : ''} icon={<ListChecks className="h-4 w-4 shrink-0" />}>{body}</Card>
  if (screen.hold === 'message') return <Card title="Message from another session" icon={<Mail className="h-4 w-4 shrink-0" />}>{body}</Card>
  if (wait?.asks !== 'dialog' || wait.in_terminal) {
    return (
      <Card title={wait ? 'Waiting for your answer' : 'Waiting on the agent’s screen'}>
        {wait?.prompt && <p className="whitespace-pre-wrap break-words px-4 pt-3.5 text-base font-medium leading-snug">{wait.prompt}</p>}
        {body}
      </Card>
    )
  }
  return (
    <section aria-label="Permission request" data-asks className={cn(CARD, 'border-warning-border bg-warning-soft')}>
      <div className="flex items-start gap-3 px-4 pt-3.5">
        <span className="grid h-10 w-10 shrink-0 place-items-center rounded-md bg-warning text-warning-soft">
          <ShieldAlert className="h-[22px] w-[22px]" />
        </span>
        <div className="min-w-0">
          <h2 className="font-semibold text-warning-foreground">Permission request</h2>
          {wait.prompt && <p className="break-words text-sm">{wait.prompt}</p>}
        </div>
      </div>
      {body}
    </section>
  )
}

/** ChatSaid is what a command wrote on the agent's screen, where it is not in the conversation. */
export function ChatSaid({ said, outgoing, onRun, onClose, onTerminal }: { said: ScreenAnswer & { servers?: ServersPage | null }; outgoing?: Outgoing['state']; onRun: (command: string) => void; onClose: () => void; onTerminal: () => void }) {
  const { servers } = said
  useBackLayer(true, onClose)
  return (
    <Card title={servers ? serversTitle(servers) : said.command} calm says={servers?.more && (outgoing === 'sending' ? OPENING : '')} icon={servers ? <Server className="h-4 w-4 shrink-0" /> : <ListChecks className="h-4 w-4 shrink-0" />}>
      {servers ? <ChatServers page={servers} /> : <ScreenText whole text={said.text} aria-label="On the agent's screen" className="agent-screen mx-2 mt-3 rounded-sm px-3 py-2.5 font-mono text-xs leading-relaxed md:mx-4 md:text-[12.5px]" />}
      {said.cut && <p className="px-4 pt-2 text-[13px] text-muted-foreground">Only the last part is shown. The start is further up in Terminal.</p>}
      <Footer>
        {servers?.more && <Button size="sm" variant="outline" className="min-tap-44" disabled={outgoing !== undefined} onClick={() => onRun(servers.more!)}>Show tools</Button>}
        <Button size="sm" variant="ghost" className="min-tap-44" onClick={onClose}>Close</Button>
        <Button size="sm" variant="ghost" className="min-tap-44" onClick={onTerminal}>Open Terminal</Button>
      </Footer>
    </Card>
  )
}

/** DialogScreen is what the agent's terminal asks now. Its numbered lines can be tapped. */
function DialogScreen({ screen: { hold, dialog, isMenu, ready, aim, choose }, canWrite }: { screen: AgentDialog; canWrite: boolean }) {
  if (!dialog) return null
  const text = 'whitespace-pre-wrap break-words [overflow-wrap:anywhere]'
  const usable = dialog.whole || isMenu
  return (
    <div role="group" aria-label="The agent's screen" className="agent-screen mx-2 mt-3 rounded-sm px-3 py-2.5 font-mono text-xs leading-relaxed md:mx-4 md:text-[12.5px]">
      {dialog.before && <ScreenText whole={hold === 'page'} text={dialog.before} className="font-[inherit]" />}
      {!usable && dialog.options.length > 0 && <pre className={cn('mt-2.5 font-[inherit]', text)}>{dialog.options.map(textOf).join('\n')}</pre>}
      {usable && dialog.options.length > 0 && (
        <div className="my-2.5 space-y-1.5" {...aim}>
          {dialog.options.map((o) => (
            <button
              key={o.key ?? o.line}
              type="button"
              data-key={o.key}
              data-current={o.current || undefined}
              disabled={!canWrite}
              // One that is off for a moment still has to notice the finger.
              aria-disabled={!ready}
              aria-label={textOf(o).replace(/\s+/g, ' ')}
              onClick={() => choose(o)}
              className={cn(
                'flex min-h-11 w-full items-baseline gap-[1ch] rounded-sm border px-2.5 py-3 text-left font-medium transition-opacity enabled:hover:bg-current/10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                // The words of a stranger, or what is not all in sight, get no answer that stands out.
                o.current && hold !== 'message' && (isMenu || !dialog.shortened) ? 'border-current/60' : 'border-current/25',
                canWrite && 'aria-disabled:cursor-default aria-disabled:border-dashed aria-disabled:opacity-45',
              )}
            >
              {o.key && <span>{o.key}.</span>}
              <span className={cn('min-w-0 flex-1', text)}>{o.text.replace(/ {3,}/g, '  ')}</span>
            </button>
          ))}
        </div>
      )}
      {dialog.after && <ScreenText text={dialog.after} className="font-[inherit] opacity-80" />}
    </div>
  )
}

const textOf = ({ key, text }: DialogOption) => (key ? `${key}. ${text}` : text)

const ICONS: Partial<Record<ChatKey, ReactNode>> = {
  Left: <ArrowLeft className="h-4 w-4" />,
  Up: <ArrowUp className="h-4 w-4" />,
  Down: <ArrowDown className="h-4 w-4" />,
  Right: <ArrowRight className="h-4 w-4" />,
}

const CONTROL = 'min-tap-44 aria-disabled:cursor-default aria-disabled:opacity-45'
const Key = ({ children }: { children: string }) => (
  <kbd aria-hidden="true" className="hidden rounded-sm border border-current/25 px-1 font-mono text-[11px] font-normal leading-4 opacity-70 pointer-fine:inline">{children}</kbd>
)

/** DialogControls are what a dialog needs beside its lines: the keys it names itself, and one to leave it. */
function DialogControls({ screen, close }: { screen: AgentDialog; close: string }) {
  const { dialog, ready, aim, press } = screen
  return (
    <>
      <div {...aim} className="contents">
        {dialog?.controls.map(({ key, does }) => (
          <Button key={key} data-key={key} size="sm" variant="outline" className={cn(CONTROL, 'gap-2')} aria-disabled={!ready} aria-label={ICONS[key] ? `${key}, to ${does}` : undefined} onClick={() => press(key)}>
            {ICONS[key] ?? `${does[0].toUpperCase()}${does.slice(1)}`}
            {/^[a-z]$/.test(key) && <Key>{key}</Key>}
          </Button>
        ))}
      </div>
      {dialog?.cancel !== false && <CloseDialog screen={screen} does={close} />}
    </>
  )
}

function CloseDialog({ screen: { closable, aim, press }, does }: { screen: AgentDialog; does: string }) {
  return (
    <div {...aim} className="contents">
      <Button data-key="Escape" size="sm" variant="ghost" className={cn(CONTROL, 'gap-2')} aria-disabled={!closable} onClick={() => press('Escape')}>
        {does}
        <Key>Esc</Key>
      </Button>
    </div>
  )
}
