import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Check, Cpu } from 'lucide-react'
import { answerChatModel, chooseChatModel, getChatModels } from '@/api/client'
import type { AgentModel, AgentSetup, ChatRefusal, ModelChosen, ModelQuestion } from '@/api/types'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Sheet, SheetContent, SheetDescription, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { errorMessage } from '@/lib/errorMessage'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'
import { ChatModes } from './ChatModes'
import type { Notice } from './chatOutbox'
import { effortName } from './chatSetup'
import { menuProblem } from './menuProblem'
import { Tip } from '@/components/ui/tip'

const REFUSALS: Partial<Record<ChatRefusal, string>> = {
  'not-found': 'SessionBay cannot type into this session. Change it in Terminal.',
  dead: 'The session has ended.',
  busy: 'The agent works, or something else is on its screen. Try again when it is done.',
  question: 'The agent asks you something. Answer that first.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there first.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there first.',
}

const refusalOf = (reason: ChatRefusal | undefined) => (reason && REFUSALS[reason]) ?? 'SessionBay could not check whether the agent is ready. Nothing was changed.'

/** What the user has to know when the agent does not run with the choice. */
function problemOf({ outcome, reason }: ModelChosen): string {
  if (outcome === 'refused') return refusalOf(reason)
  if (outcome === 'gone') return 'The question of the agent is no longer there, so nothing was answered. See which model the agent has.'
  if (outcome === 'kept') return 'The menu of the agent opened, but the choice was not found in it, so nothing was changed. Change the model in Terminal.'
  if (outcome === 'unopened' || outcome === 'typed') return menuProblem(outcome)
  if (outcome === 'open') return 'A menu of the agent may still be open in Terminal. Close it there, and see which model the agent has.'
  return 'It is not known whether the model was changed. Look in Terminal.'
}

const isSame = (a: string, b: string | undefined) => a.toLowerCase() === b?.toLowerCase()

/** A model without what a gateway or a provider adds to its name. */
const bare = (model: string) =>
  model
    .toLowerCase()
    .replace(/^.*\//, '')
    .replace(/\[[^\]]*\]$|\s*\(1m context\)$/, '')
    .replace(/-\d{8}$/, '')
    .replace(/^claude[- ]/, '')
    .replace(/[^\p{L}\p{N}]/gu, '')

/** The one that runs. Some lists have a model twice, such as also as the default. A gateway can list
 *  it by another name than it answers with: that counts only when a single entry fits. */
export function currentOf(models: AgentModel[], model: string | undefined, modelId?: string): AgentModel | undefined {
  const named = models.find((m) => isSame(m.name, model)) ?? models.find((m) => isSame(m.id, modelId)) ?? models.find((m) => isSame(m.runs, model))
  if (named) return named
  const wanted = [model, modelId].flatMap((name) => (name ? [bare(name)] : []))
  const alike = models.filter((m) => [m.id, m.name, m.runs].some((name) => wanted.includes(bare(name))))
  if (alike.length > 0) return alike.length === 1 ? alike[0] : undefined
  // "From gateway (claude-sonnet-5-5)"
  const told = models.filter((m) => modelId && m.description?.toLowerCase().includes(`(${modelId.toLowerCase()})`))
  return told.length === 1 ? told[0] : undefined
}

/** useInSight scrolls a list to its current entry when it opens, and again while the list gets its
 *  size, until the user takes hold of it. */
function useInSight() {
  const stop = useRef<() => void>(() => {})
  return useCallback((list: HTMLElement | null) => {
    stop.current()
    stop.current = () => {}
    if (!list) return
    const show = () => {
      const entry = list.querySelector('[aria-checked="true"]')?.getBoundingClientRect()
      const frame = list.getBoundingClientRect()
      if (entry && (entry.top < frame.top || entry.bottom > frame.bottom)) list.scrollTop += (entry.top + entry.bottom - frame.top - frame.bottom) / 2
    }
    const sizes = new ResizeObserver(show)
    const end = () => {
      sizes.disconnect()
      HOLDS.forEach((type) => list.removeEventListener(type, end))
    }
    HOLDS.forEach((type) => list.addEventListener(type, end, { passive: true }))
    stop.current = end
    sizes.observe(list)
    show()
  }, [])
}

const HOLDS = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const

interface ChatModelsProps {
  sessionId: string
  setup: AgentSetup
  open: boolean
  onOpen: (open: boolean) => void
  /** Why nothing can be changed now, null when it can. */
  blocked: string | null
  restartBlocked: boolean
  /** What the agent asks about a choice, null when nothing. Each look at its screen sets it too, so
   *  it does not stay when someone answered in Terminal. */
  question: ModelQuestion | null
  onQuestion: (question: ModelQuestion | null) => void
  onModel: (model: string, effort?: string) => void
  onNotice: (notice: Notice | null) => void
  /** Gets the permission mode that the agent showed after a change, in the words of the daemon. */
  onMode: (mode: string) => void
}

/** ChatModels is the button for the model of a session, with the list that its agent offers: a
 *  sheet under a finger, a menu elsewhere. It stays open after a choice, for the next one. The
 *  agent's own menu opens only for a choice. */
export function ChatModels({ sessionId, setup, open, onOpen, blocked, restartBlocked, question, onQuestion: setQuestion, onNotice, onMode, onModel }: ChatModelsProps) {
  const touch = useCoarsePointer()
  const [models, setModels] = useState<AgentModel[] | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [choosing, setChoosing] = useState<{ id: string; effort?: string } | null>(null)
  /** A model for which the agent has to be started again, until the user has confirmed that. */
  const [asked, setAsked] = useState<{ model: AgentModel; effort?: string } | null>(null)
  const [goingBack, setGoingBack] = useState(false)
  const [changingMode, setChangingMode] = useState(false)
  const [applied, setApplied] = useState(false)
  /** The choice that the agent took, until the conversation tells what it runs with. */
  const [taken, setTaken] = useState<{ model: AgentModel; effort?: string } | null>(null)
  // Claude's answer to the choice names the model, but not always the effort.
  useEffect(() => setTaken((last) => (last && currentOf([last.model], setup.model, setup.model_id) && (!setup.effort || setup.effort === last.effort) ? last : null)), [setup.model, setup.model_id, setup.effort])
  const inSight = useInSight()
  const isOpen = useRef(open)
  isOpen.current = open

  useEffect(() => {
    if (!open) return
    let left = false
    setProblem(null)
    setAsked(null)
    setApplied(false)
    getChatModels(sessionId).then(
      (found) => {
        if (!left) setModels(found)
      },
      (error) => {
        if (!left) setProblem(`The agent did not tell its models. ${error instanceof TypeError ? 'The connection was lost.' : errorMessage(error)}`)
      },
    )
    return () => {
      left = true
    }
  }, [open, sessionId])

  /** Nothing can be chosen: not now, or one choice or answer is on its way. A look at the screen can
   *  find the question gone before the answer no has arrived, and the agent is busy until then. */
  const off = Boolean(blocked || choosing || goingBack || changingMode || question)
  /** A notice of a choice, also said here: the list is over the conversation. */
  const notice = (next: Notice | null) => {
    setApplied(Boolean(next?.calm))
    onNotice(next)
  }

  /** What came of a choice, or of the answer yes to a question about it. */
  const settle = async (model: AgentModel, effort: string | undefined, sure: boolean, answering: boolean, request: () => Promise<ModelChosen>) => {
    setProblem(null)
    notice(null) // of the choice before
    let failed: string | null
    let has = effort
    try {
      const result = await request()
      if (result.outcome === 'asks' && result.question) {
        setQuestion({ ...result.question, model: model.id, effort })
        setChoosing(null)
        // The user chose, and the agent waits: the list comes back if it was closed meanwhile.
        if (!isOpen.current) onOpen(true)
        return
      }
      failed = result.outcome === 'changed' ? null : problemOf(result)
      has = result.effort ?? effort
      // A refused answer leaves the question where it is.
      if (answering && result.outcome !== 'refused') setQuestion(null)
    } catch (error) {
      failed = error instanceof TypeError ? 'The connection was lost, so it is not known whether the model was changed.' : errorMessage(error)
    }
    setChoosing(null)
    setAsked(null)
    if (failed === null) {
      setTaken({ model, effort: has })
      onModel(model.runs, has)
      notice({ text: `${sure ? model.name : model.runs}${effort ? ` with ${effortName(effort)} effort` : ''}, in this session only.`, calm: true })
    } else if (isOpen.current) setProblem(failed)
    else onNotice({ text: failed })
  }

  const choose = async (model: AgentModel, effort?: string, sure = false) => {
    if (off || (model.restart && restartBlocked)) return
    if (model.restart && !sure) return setAsked({ model, effort })
    setChoosing({ id: model.id, effort })
    await settle(model, effort, sure, false, () => (sure ? chooseChatModel(sessionId, model.id, effort, true) : chooseChatModel(sessionId, model.id, effort)))
  }

  /** The model that the question is about. */
  const askedFor = question && (models?.find((m) => m.id === question.model) ?? { id: question.model, name: question.model, runs: question.model })

  // Not held back by blocked: it is this question that the agent waits with.
  const answer = async (yes: boolean) => {
    if (!question || !askedFor || choosing || goingBack) return
    const { model, effort } = question
    if (yes) {
      setChoosing({ id: model, effort })
      return settle(askedFor, effort, false, true, () => answerChatModel(sessionId, model, effort, 'yes'))
    }
    setGoingBack(true)
    setProblem(null)
    let failed: string | null = null
    try {
      const result = await answerChatModel(sessionId, model, effort, 'no')
      if (result.outcome !== 'refused') setQuestion(null)
      if (result.outcome !== 'kept') failed = problemOf(result)
    } catch {
      failed = 'The connection was lost. The question of the agent may still be open.'
    }
    setGoingBack(false)
    if (failed && isOpen.current) setProblem(failed)
    else if (failed) onNotice({ text: failed })
  }

  /** Closing the list is no answer: the agent goes on asking, and the list shows it again. */
  const openList = (next: boolean) => {
    // The menu closes by itself when the window loses the focus. The question stays in sight.
    if (next || !question || document.hasFocus()) onOpen(next)
  }
  /** A stray tap beside the list does not close it while the agent asks. */
  const holdOpen = question ? (e: Event) => e.preventDefault() : undefined

  const running = currentOf(models ?? [], setup.model, setup.model_id)
  // The list can have been read again since the choice.
  const current = taken ? (models?.find((m) => m.id === taken.model.id) ?? taken.model) : running
  // The effort of the model before says nothing about the one that was chosen.
  const effortNow = taken?.effort ?? (taken && current !== running ? undefined : setup.effort)
  const modelNow = taken && current !== running ? taken.model.runs : setup.model
  const hasEfforts = (current?.efforts?.length ?? 0) > 1
  const now = modelNow ? [modelNow, effortNow ? `${effortName(effortNow)} effort` : hasEfforts && 'default effort'].filter(Boolean).join(' · ') : 'not known yet'
  const name = setup.model ?? 'Model'
  const button = (
    <Tip label="Change the model or the permission mode">
      <Button
        variant="ghost"
        size="sm"
        className="min-tap-44 h-9 w-9 shrink-0 gap-1.5 p-0 text-[13px] font-medium md:w-auto md:px-2"
        aria-label={setup.model ? `Model: ${setup.model}` : 'Model'}
        data-asks={question ? true : undefined}
      >
        <Cpu className={cn('h-4 w-4', question && 'text-warning-foreground')} />
        <span className="hidden max-w-36 truncate md:inline">{name}</span>
      </Button>
    </Tip>
  )
  const nowLine = (
    <p data-model-now className="min-w-0 break-words text-sm">
      <span className="text-muted-foreground">Current: </span>
      <span className="font-medium">{now}</span>
    </p>
  )
  const list = (Item: typeof SheetItem) => (
    <>
      {((blocked && !question) || problem || applied) && (
        <p role="status" className={cn('px-2 py-1.5 text-sm', problem ? 'text-warning-foreground' : 'text-muted-foreground')}>
          {problem ?? blocked ?? 'Applied.'}
        </p>
      )}
      {models === null && !problem && <p role="status" className="px-2 py-1.5 text-sm text-muted-foreground">Asking the agent for its models…</p>}
      {models?.length === 0 && <p className="px-2 py-1.5 text-sm text-muted-foreground">This agent offers no choice of models.</p>}
      {asked && (
        <div className="shrink-0 px-2 py-1.5">
          <p role="alert" className="pb-2 text-sm text-warning-foreground">
            {asked.model.name}{asked.effort && ` with ${effortName(asked.effort)} effort`} needs a restart of the agent: the conversation goes on, but commands still running end.
          </p>
          <div className="flex flex-wrap gap-1.5">
            <Item chip checked={false} disabled={off} onChoose={() => setAsked(null)}>Cancel</Item>
            <Item chip checked={false} disabled={off || restartBlocked} onChoose={() => void choose(asked.model, asked.effort, true)}>
              {choosing ? 'Restarting…' : `Restart with ${asked.model.name}`}
            </Item>
          </div>
        </div>
      )}
      {question && askedFor && (
        <div className="shrink-0 px-2 py-1.5">
          <div role="alert" className="pb-2 text-sm">
            <p className="font-medium">{question.title}</p>
            {question.text.map((paragraph) => (
              <p key={paragraph} className="pt-1.5 text-warning-foreground">{paragraph}</p>
            ))}
          </div>
          <div className="flex flex-wrap gap-1.5">
            <Item chip checked={false} disabled={Boolean(choosing) || goingBack} onChoose={() => void answer(false)}>No, go back</Item>
            <Item chip checked={false} disabled={Boolean(choosing) || goingBack} onChoose={() => void answer(true)}>
              {choosing ? 'Changing…' : `Yes, switch to ${askedFor.runs}`}
            </Item>
          </div>
        </div>
      )}
      {!asked && !question && models && models.length > 0 && (
        // The efforts below stay in sight. Where that leaves less than two models, all of it scrolls.
        <div ref={inSight} data-models className={cn('scroll-hint overflow-y-auto', models.length > 2 ? 'min-h-[6.5rem]' : 'shrink-0')}>
          {models.map((m) => (
            <Item key={m.id} checked={m === current} disabled={off || Boolean(m.restart && restartBlocked)} onChoose={() => void choose(m)}>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{m.name}</span>
                {m.description && <span className="block text-[13px] text-muted-foreground">{m.description}</span>}
                {m.restart && m !== current && <span className="block text-[13px] text-muted-foreground">{restartBlocked ? 'Available after the turn' : 'Restarts the agent'}</span>}
              </span>
              {choosing?.id === m.id && !choosing.effort ? <span className="shrink-0 text-[13px] text-muted-foreground">Changing…</span> : m === current && <Check className="h-4 w-4 shrink-0" aria-hidden="true" />}
            </Item>
          ))}
        </div>
      )}
      {!asked && !question && current && hasEfforts && (
        <div role="group" aria-label={`Effort of ${current.runs}`} className="shrink-0 border-t border-border px-2 pb-1 pt-2">
          <p className="pb-1.5 text-[13px] text-muted-foreground" aria-hidden="true">Effort of {current.runs}</p>
          <div className="flex flex-wrap gap-1.5">
            {/* Which level that is the agent has not told. It is no choice. */}
            {!effortNow && <span className="flex items-center rounded-md border border-ring bg-accent px-3 py-1 text-[13px] font-medium">default</span>}
            {current.efforts?.map((effort) => (
              <Item key={effort} chip checked={effort === effortNow} disabled={off || Boolean(current.restart && restartBlocked)} onChoose={() => void choose(current, effort)}>
                {choosing?.effort === effort ? 'Changing…' : effortName(effort)}
              </Item>
            ))}
          </div>
        </div>
      )}
      <ChatModes sessionId={sessionId} shown={setup.mode} Item={Item} blocked={off} refusal={refusalOf} onNotice={notice} onChanged={onMode} onChoosing={setChangingMode} />
    </>
  )
  const hint = 'Model changes apply to this session only. The next answer may take longer or use more tokens after switching models.'

  if (touch) {
    return (
      <Sheet open={open} onOpenChange={openList}>
        <SheetTrigger asChild>{button}</SheetTrigger>
        <SheetContent onInteractOutside={holdOpen} side="bottom" className="flex max-h-[85dvh] flex-col gap-0 rounded-t-xl px-2 pt-4">
          {/* It stays, and Close beside it: only what is below scrolls. */}
          <div className="shrink-0 px-2 pb-1 pr-12">
            <SheetTitle className="text-base">Model</SheetTitle>
            {nowLine}
          </div>
          <div className="scroll-hint flex min-h-0 flex-col overflow-y-auto pb-[max(0.75rem,env(safe-area-inset-bottom))]">
            <SheetDescription className="shrink-0 px-2 pb-2 pt-1 text-[13px]">{hint}</SheetDescription>
            {list(SheetItem)}
          </div>
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <DropdownMenu open={open} onOpenChange={openList}>
      <DropdownMenuTrigger asChild>{button}</DropdownMenuTrigger>
      <DropdownMenuContent onInteractOutside={holdOpen} side="top" align="start" aria-label="Model" className="max-h-[min(34rem,var(--radix-dropdown-menu-content-available-height))] scroll-hint flex w-80 flex-col overflow-y-auto">
        <div className="sticky -top-1 z-10 -mx-1 -mt-1 shrink-0 border-b border-border bg-popover px-3 py-2">{nowLine}</div>
        <p className="px-2 py-1.5 text-[13px] text-muted-foreground">{hint}</p>
        {list(MenuItem)}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

interface ItemProps {
  checked: boolean
  disabled: boolean
  /** A small one beside others. */
  chip?: boolean
  onChoose: () => void
  children: ReactNode
}

const CHIP = 'min-tap-44 justify-center rounded-md border border-input px-3 py-1 text-[13px] aria-checked:border-ring aria-checked:bg-accent aria-checked:font-medium'

function SheetItem({ checked, disabled, chip, onChoose, children }: ItemProps) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={checked}
      disabled={disabled}
      onClick={onChoose}
      className={cn(
        'flex items-center text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60',
        chip ? CHIP : 'min-h-12 w-full shrink-0 gap-3 rounded-md px-2 py-2 aria-checked:bg-accent',
      )}
    >
      {children}
    </button>
  )
}

function MenuItem({ checked, disabled, chip, onChoose, children }: ItemProps) {
  return (
    <DropdownMenuItem
      role="menuitemradio"
      aria-checked={checked}
      disabled={disabled}
      // It stays open until the agent has the choice.
      onSelect={(e) => {
        e.preventDefault()
        onChoose()
      }}
      className={chip ? CHIP : 'gap-3'}
    >
      {children}
    </DropdownMenuItem>
  )
}
