import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Check, Cpu } from 'lucide-react'
import { chooseChatModel, getChatModels } from '@/api/client'
import type { AgentModel, AgentSetup, ChatRefusal, ModelChosen } from '@/api/types'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Sheet, SheetContent, SheetDescription, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { errorMessage } from '@/lib/errorMessage'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'
import { ChatModes } from './ChatModes'
import type { Notice } from './chatOutbox'
import { effortName } from './chatSetup'
import { Tip } from '@/components/ui/tip'

const REFUSALS: Partial<Record<ChatRefusal, string>> = {
  'not-found': 'Helmyard cannot type into this session. Change it in Terminal.',
  dead: 'The session has ended.',
  busy: 'The agent works, or something else is on its screen. Try again when it is done.',
  question: 'The agent asks you something. Answer that first.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there first.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there first.',
}

const refusalOf = (reason: ChatRefusal | undefined) => (reason && REFUSALS[reason]) ?? 'Helmyard could not check whether the agent is ready. Nothing was changed.'

/** What the user has to know when the agent does not run with the choice. */
function problemOf({ outcome, reason }: ModelChosen): string {
  if (outcome === 'refused') return refusalOf(reason)
  if (outcome === 'kept') return 'The menu of the agent was not as expected, or Terminal is too small for it, so nothing was changed. Change the model in Terminal.'
  if (outcome === 'open') return 'A menu of the agent may still be open in Terminal. Close it there, and see which model the agent has.'
  return 'It is not known whether the model was changed. Look in Terminal.'
}

const isSame = (a: string, b: string | undefined) => a.toLowerCase() === b?.toLowerCase()

/** The one that runs. Some lists have a model twice, such as also as the default. */
export const currentOf = (models: AgentModel[], model: string | undefined) => models.find((m) => isSame(m.name, model)) ?? models.find((m) => isSame(m.runs, model))

interface ChatModelsProps {
  sessionId: string
  setup: AgentSetup
  /** What the session runs with, in one line. */
  line: string
  open: boolean
  onOpen: (open: boolean) => void
  /** Why nothing can be changed now, null when it can. */
  blocked: string | null
  onNotice: (notice: Notice | null) => void
  /** Gets the permission mode that the agent showed after a change, in the words of the daemon. */
  onMode: (mode: string) => void
}

/** ChatModels is the button for the model of a session, with the list that its agent offers: a
 *  sheet under a finger, a menu elsewhere. It stays open after a choice, for the next one. The
 *  agent's own menu opens only for a choice. */
export function ChatModels({ sessionId, setup, line, open, onOpen, blocked, onNotice, onMode }: ChatModelsProps) {
  const touch = useCoarsePointer()
  const [models, setModels] = useState<AgentModel[] | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [choosing, setChoosing] = useState<{ id: string; effort?: string } | null>(null)
  /** A model for which the agent has to be started again, until the user has confirmed that. */
  const [asked, setAsked] = useState<{ model: AgentModel; effort?: string } | null>(null)
  const [changingMode, setChangingMode] = useState(false)
  const [applied, setApplied] = useState(false)
  /** The choice that the agent took, until the conversation tells what it runs with. */
  const [taken, setTaken] = useState<{ model: AgentModel; effort?: string } | null>(null)
  useEffect(() => setTaken(null), [setup.model, setup.effort])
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

  /** Nothing can be chosen: not now, or one choice is on its way. */
  const off = Boolean(blocked || choosing || changingMode)
  /** A notice of a choice, also said here: the list is over the conversation. */
  const notice = (next: Notice | null) => {
    setApplied(Boolean(next?.calm))
    onNotice(next)
  }

  const choose = async (model: AgentModel, effort?: string, sure = false) => {
    if (off) return
    if (model.restart && !sure) return setAsked({ model, effort })
    setChoosing({ id: model.id, effort })
    setProblem(null)
    notice(null) // of the choice before
    let failed: string | null
    try {
      const result = await (sure ? chooseChatModel(sessionId, model.id, effort, true) : chooseChatModel(sessionId, model.id, effort))
      failed = result.outcome === 'changed' ? null : problemOf(result)
    } catch (error) {
      failed = error instanceof TypeError ? 'The connection was lost, so it is not known whether the model was changed.' : errorMessage(error)
    }
    setChoosing(null)
    setAsked(null)
    if (failed === null) {
      setTaken({ model, effort })
      notice({ text: `${sure ? model.name : model.runs}${effort ? ` with ${effortName(effort)} effort` : ''}, in this session only.`, calm: true })
    } else if (isOpen.current) setProblem(failed)
    else onNotice({ text: failed })
  }

  const current = taken?.model ?? currentOf(models ?? [], setup.model)
  const effortNow = taken?.effort ?? setup.effort
  const name = setup.model ?? 'Model'
  const button = (
    <Tip label="Change the model or the permission mode">
      <Button
        variant="ghost"
        size="sm"
        className="min-tap-44 h-9 w-9 shrink-0 gap-1.5 p-0 text-[13px] font-medium md:w-auto md:px-2"
        aria-label={setup.model ? `Model: ${setup.model}` : 'Model'}
      >
        <Cpu className="h-4 w-4" />
        <span className="hidden max-w-36 truncate md:inline">{name}</span>
      </Button>
    </Tip>
  )
  const list = (Item: typeof SheetItem) => (
    <>
      {(blocked || problem || applied) && (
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
            <Item chip checked={false} disabled={off} onChoose={() => void choose(asked.model, asked.effort, true)}>
              {choosing ? 'Restarting…' : `Restart with ${asked.model.name}`}
            </Item>
          </div>
        </div>
      )}
      {!asked && models && models.length > 0 && (
        // The efforts below stay in sight. Where that leaves less than two models, all of it scrolls.
        <div data-models className={cn('overflow-y-auto', models.length > 2 ? 'min-h-[6.5rem]' : 'shrink-0')}>
          {models.map((m) => (
            <Item key={m.id} checked={m === current} disabled={off} onChoose={() => void choose(m)}>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{m.name}</span>
                {m.description && <span className="block text-[13px] text-muted-foreground">{m.description}</span>}
                {m.restart && m !== current && <span className="block text-[13px] text-muted-foreground">Restarts the agent</span>}
              </span>
              {choosing?.id === m.id && !choosing.effort ? <span className="shrink-0 text-[13px] text-muted-foreground">Changing…</span> : m === current && <Check className="h-4 w-4 shrink-0" aria-hidden="true" />}
            </Item>
          ))}
        </div>
      )}
      {!asked && current && (current.efforts?.length ?? 0) > 1 && (
        <div role="group" aria-label={`Effort of ${current.runs}`} className="shrink-0 border-t border-border px-2 pb-1 pt-2">
          <p className="pb-1.5 text-[13px] text-muted-foreground" aria-hidden="true">Effort of {current.runs}</p>
          <div className="flex flex-wrap gap-1.5">
            {current.efforts?.map((effort) => (
              <Item key={effort} chip checked={effort === effortNow} disabled={off} onChoose={() => void choose(current, effort)}>
                {choosing?.effort === effort ? 'Changing…' : effortName(effort)}
              </Item>
            ))}
          </div>
        </div>
      )}
      <ChatModes sessionId={sessionId} shown={setup.mode} Item={Item} blocked={off} refusal={refusalOf} onNotice={notice} onChanged={onMode} onChoosing={setChangingMode} />
    </>
  )
  const hint = 'Another model counts in this session only. The next answer then reads the whole conversation again, which is slower and uses more tokens.'

  if (touch) {
    return (
      <Sheet open={open} onOpenChange={onOpen}>
        <SheetTrigger asChild>{button}</SheetTrigger>
        <SheetContent side="bottom" className="flex max-h-[85dvh] flex-col gap-0 overflow-y-auto rounded-t-xl px-2 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-4">
          <SheetTitle className="px-2 pr-12 text-base">Model</SheetTitle>
          <p className="px-2 pr-12 pt-0.5 text-sm">{line}</p>
          <SheetDescription className="px-2 pb-2 pt-1 text-[13px]">{hint}</SheetDescription>
          {list(SheetItem)}
        </SheetContent>
      </Sheet>
    )
  }
  return (
    <DropdownMenu open={open} onOpenChange={onOpen}>
      <DropdownMenuTrigger asChild>{button}</DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="start" aria-label="Model" className="max-h-[min(34rem,var(--radix-dropdown-menu-content-available-height))] flex w-80 flex-col overflow-y-auto">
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
