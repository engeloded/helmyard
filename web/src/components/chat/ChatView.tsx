import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties } from 'react'
import { Bot, ChevronDown, ChevronUp, FileText } from 'lucide-react'
import { getChatEntry } from '@/api/client'
import type { AgentScreen, ModelQuestion, AgentSetup, ChatEntry, ChatSubagent, ScreenAnswer, UsageLimit, SessionState, Wait, WaitingLine } from '@/api/types'
import { Button } from '@/components/ui/button'
import { StateDot } from '@/components/StateDot'
import { useBackLayer } from '@/lib/backLayers'
import { errorMessage } from '@/lib/errorMessage'
import { pausedText } from '@/lib/pause'
import { cn } from '@/lib/utils'
import { isAnswered, formatDuration, runningAgents, toBlocks, type ChatBlock, type ChatCall } from './chatBlocks'
import { ChatCalls } from './ChatCalls'
import { ChatGoBack } from './ChatGoBack'
import type { ChangeViews } from './ChatChange'
import { ChatComposer } from './ChatComposer'
import { MODEL_COMMAND, useCatalogue } from './chatCommands'
import { ChatContext } from './ChatContext'
import { ChatMenu } from './ChatMenu'
import { ChatModels } from './ChatModels'
import { outboxOf, type Editing } from './chatOutbox'
import { CopyMessage } from './ChatCopy'
import { ChatSession } from './ChatPhotos'
import { ChatAnswers, ChatEdit, ChatRow, Clock } from './ChatRow'
import { useAgentDialog } from './chatDialog'
import { useAgentPlan } from './planForm'
import { ChatBesidePanel } from './ChatBeside'
import { ChatPartBoundary, ChatRowBoundary } from './ChatBoundary'
import { useBeside } from './besideFile'
import { SubagentBar, SubagentList, SubagentState } from './ChatSubagents'
import { ChatAgent, countRunning, openedNow, OpenSubagent, subagentOf, useSubagents, type Subagent } from './subagentList'
import { ChatPlanCard } from './ChatPlan'
import { RunningButton, RunningList, useRunning } from './ChatRunning'
import { useAgentSetup } from './chatSetup'
import { isOnlyPage } from './ChatServers'
import { ChatDialog, ChatQuestions, ChatSaid } from './ChatWaiting'
import { isShellLine } from './shellLine'
import { MAX_NEAR, turnRuns, type ChatWindow, type Reader } from './chatWindow'
import { withDraftBlock } from './chatDraft'
import { useAgentReady } from './useAgentReady'
import { useChat } from './useChat'
import { useKeyboardCloses } from './useKeyboardCloses'
import { useNow } from './useNow'
import { BeforeChange, READ_ON_PX, useReadingPosition } from './useReadingPosition'
import { Tip } from '@/components/ui/tip'

const READ_ON_MS = 2000
const NONE: string[] = []
const noop = () => {}
const NO_AGENTS: ChatSubagent[] = []
/** So much more than the screen holds is read at first, up to so many entries. That leaves room
 *  for a page below what the window can hold, so that filling never lets the end go. */
const FILL_PX = 600
const MAX_FILL = MAX_NEAR - 200

const COLUMN = 'mx-auto w-full max-w-[808px] px-4 md:px-6'
/** What the user reads and writes, in the size that they chose: see textSizeChoice.ts. */
// The browser makes cqh larger by the zoom too, so --chat-height takes that back.
const SIZED = '[zoom:var(--chat-text-size,1)] [--chat-height:calc(100cqh/var(--chat-text-size,1))]'

interface ChatViewProps {
  sessionId: string
  state: SessionState
  /** The usage limit that stopped the agent. */
  paused?: UsageLimit
  /** How the agent ended, when only its terminal is left. */
  ended?: string
  /** What the session waits for. */
  wait?: Wait
  /** SessionBay can type into the session. */
  canWrite: boolean
  /** Its server cannot be reached, so nobody knows what it asks. */
  isAway?: boolean
  /** The agent takes no messages, in the terminal neither. */
  headless?: boolean
  /** The folder the session runs in. */
  cwd?: string
  onTerminal: () => void
  /** The plan, or another file that the agent shows, is open. The page knows, since there is room
   *  for only one panel beside Chat. */
  besideOpen?: boolean
  onBeside?: (open: boolean) => void
  /** Gets what the agent runs with, null once Chat no longer looks. */
  onSetup?: (setup: AgentSetup | null) => void
  /** The subagent whose conversation it is, to read along. */
  reading?: Reading
}

interface Reading {
  agent: Subagent
  agents: ChatSubagent[]
  /** The main agent waits for an answer. */
  asks: boolean
  /** null goes back to the main agent. */
  onOpen: (agent: Subagent | null) => void
}

/** So long after a shell line nothing runs, and the conversation still does not have it. */
const SHELL_OVER_MS = 5000

/** ChatView is a session's conversation, and where the user goes on with it. It opens no
 *  connection to the terminal. */
export function ChatView({ sessionId, state: terminalState, ended, paused, wait: waits, canWrite, isAway, headless, cwd, onTerminal, besideOpen = false, onBeside = noop, onSetup, reading }: ChatViewProps) {
  // Without its agent a session answers nothing here, though its terminal still runs.
  const state = ended ? 'dead' : terminalState
  const told = ended ? undefined : waits
  const reader = useRef<Reader | null>(null)
  const chat = useChat(sessionId, reader, canWrite && state === 'running', reading?.agent.id)
  const { window: held, loadOlder, loadNewer } = chat
  const list = useRef<HTMLDivElement>(null)
  useKeyboardCloses(list)
  const content = useRef<HTMLDivElement>(null)
  const position = useReadingPosition(list, content, held?.atEnd ?? false, reader)
  const pin = usePinnedMessage(list)
  const stored = useMemo(() => toBlocks(held?.entries ?? [], held?.started), [held?.entries, held?.started])
  const live = state === 'running' && held !== null && held.atEnd
  const blocks = useMemo(() => withDraftBlock(stored, held && !live ? { ...held, draft: undefined } : held), [live, stored, held])
  const [openCalls, setOpenCalls] = useState<ReadonlySet<string>>(new Set())
  const [changeViews] = useState<ChangeViews>(() => new Map())
  const conversation = held?.conversation ?? ''
  const loadEntry = useCallback((id: string) => getChatEntry(sessionId, conversation, id, reading?.agent.id), [sessionId, conversation, reading?.agent.id])

  // The conversation has an answer before the daemon takes back that it waits for one.
  const wait = isAnswered(blocks, told) ? undefined : told
  const asked = blocks.findLast((b) => b.type === 'ask' && b.open)
  const question = live && asked?.type === 'ask' ? asked : null
  const holds = question !== null && !question.call.tool.async

  const listed = useSubagents(sessionId, held !== null && !reading, state === 'running')
  const subagents = reading?.agents ?? listed ?? NO_AGENTS
  const [opened, setOpened] = useState<Subagent | null>(null)
  // There is room for one list above the box.
  const [openList, setOpenList] = useState<'agents' | 'running' | null>(null)
  const running = useRunning(sessionId, held !== null && !reading && state === 'running', openList === 'running')
  const closeRunning = useCallback(() => {
    setOpenList(null)
    // The button went with the last command.
    if (document.activeElement === document.body) list.current?.focus({ preventScroll: true })
  }, [])
  const hasList = subagents.length > 0 || running.commands.length > 0
  // After /clear, or when the user went back, it belongs to a conversation that is not here.
  useEffect(() => setOpened(null), [conversation])
  const wasOpened = useRef(false)
  useEffect(() => {
    if (wasOpened.current && !opened) list.current?.focus({ preventScroll: true })
    wasOpened.current = opened !== null
  }, [opened])
  const openAgent = reading?.onOpen ?? setOpened
  useBackLayer(opened !== null, () => setOpened(null))
  const openCall = useCallback((call: ChatCall) => {
    const agent = subagentOf(call, subagents)
    return agent && (() => openAgent(agent))
  }, [subagents, openAgent])
  const agents = !live || reading ? 0 : listed ? countRunning(listed) : runningAgents(blocks)

  const outbox = outboxOf(sessionId)
  const box = useSyncExternalStore(outbox.subscribe, outbox.get)
  // What the agent asks in its conversation is answered there. All else is on its screen only,
  // where something can hold it that nobody announces, also before it has a conversation.
  const unstarted = state === 'running' && held === null && chat.none !== null
  const announced = (live || unstarted) && wait && wait.asks !== 'message' && !holds ? wait : undefined
  const canHold = state === 'running' && !holds && (live || unstarted)
  const turn = held?.entries.findLast((e) => e.kind === 'user')?.id
  const { setup, context, onScreen, onMode, onModel } = useAgentSetup(sessionId, { state, canWrite, told: held?.setup, reported: held?.reported, follows: held?.atEnd ?? false, turn })
  useEffect(() => {
    onSetup?.(setup)
    return () => onSetup?.(null)
  }, [onSetup, setup])
  const [modelsOpen, setModelsOpen] = useState(false)
  const catalogue = useCatalogue(sessionId)
  // Claude's conversation has nothing of a shell line until that ended.
  const [works, setWorks] = useState(false)
  // Nor does it have the end of a turn that was stopped before its first word.
  const [idle, setIdle] = useState(false)
  const [lineShown, setLineShown] = useState<WaitingLine | null>(null)
  const [modelQuestion, setModelQuestion] = useState<ModelQuestion | null>(null)
  const lookAt = useCallback((shown: AgentScreen) => {
    setWorks(Boolean(shown.works))
    setIdle(Boolean(shown.idle))
    const asked = shown.model_question ?? null
    setModelQuestion((was) => (JSON.stringify(was) === JSON.stringify(asked) ? was : asked))
    setLineShown((was) => (was?.id === shown.line?.id && was?.why === shown.line?.why ? was : (shown.line ?? null)))
    onScreen(shown)
  }, [onScreen])
  const { said, closeSaid, onLook } = useSaid(lookAt)
  const seen = useAgentDialog(sessionId, { active: announced !== undefined || (canWrite && canHold), canWrite: canWrite && !announced?.in_terminal, announced: announced !== undefined, menu: box.menu, sending: box.outgoing?.state === 'sending', onMenuGone: outbox.menuGone, onScreen: onLook })
  const screen = isAway ? { ...seen, hold: '' as const, dialog: null, isMenu: false } : seen
  const dialog = announced !== undefined || screen.hold !== ''
  // What is on the screen wins over what was announced: any other dialog there gets its own card.
  // So with the card of a plan there is no dialog that a key could go to.
  const isPlanAnnounced = announced?.asks === 'plan'
  const asksPlan = screen.hold === 'plan' || (isPlanAnnounced && (!canWrite || screen.dialog === null))
  const plan = useAgentPlan(sessionId, asksPlan)
  // An agent can write its plan down before it asks. The card has it then, unless it has another
  // text or none.
  const written = asksPlan ? blocks.findLast((b) => b.type === 'entry' && (b.entry.kind === 'plan' || b.entry.kind === 'user')) : undefined
  const planAbove = written?.type === 'entry' && written.entry.kind === 'plan' ? written.id : undefined
  const planInCard = !plan || plan.id || (written?.type === 'entry' && written.entry.text && plan.text.trim().startsWith(written.entry.text.trim())) ? planAbove : undefined
  const inTurn = live && turnRuns(held) && !idle
  const working = inTurn && !wait && !holds && !dialog
  const stopping = box.pending?.ask === 'stop'
  const writes = canWrite && state === 'running'
  const runs = writes && (works || box.shell !== null)
  const isDone = live && !inTurn && !runs
  useEffect(() => {
    if (isDone && box.notice?.goesOn) outbox.agentDone()
  }, [isDone, box.notice, outbox])
  // One from another page shows here too.
  const line = box.waiting ? { ...box.waiting, why: lineShown?.id === box.waiting.id ? lineShown.why : undefined } : writes && lineShown?.id !== box.lineOver ? lineShown : null
  const { shellEnded, lineSeen } = outbox
  useEffect(() => lineSeen(writes ? lineShown : null), [lineSeen, writes, lineShown])
  useEffect(() => {
    if (!box.shell || working || works) return
    const timer = setTimeout(shellEnded, SHELL_OVER_MS)
    return () => clearTimeout(timer)
  }, [box.shell, working, works, shellEnded])
  // In a menu that the user opened, Back is its Close. Back sends no key while anything is asked:
  // a plan, a permission or a question, also one that waits behind a menu.
  const asks = Boolean(wait && wait.asks !== 'message') || question !== null || Boolean(screen.dialog?.waits)
  const backCloses = writes && !asks && !asksPlan && screen.isMenu && !screen.stays
  useBackLayer(backCloses, () => {
    // The screen can ask something before the layer is gone.
    if (backCloses) screen.press('Escape')
  })
  const awaited = Boolean(wait && wait.asks !== 'message') || holds || dialog
  const ready = useAgentReady(sessionId, canWrite && state === 'running')
  const starting = canWrite && !awaited && !modelQuestion && !working && (state === 'pending' || (state === 'running' && ready === false))
  const blocked = starting
    ? 'You can send this when the agent is ready.'
    : !writes
      ? 'You can send this when the session runs.'
      : modelQuestion
        ? 'First answer what the agent asks about the model, under Model.'
      : awaited
        ? screen.hold === 'low' ? 'The terminal is too low to show the agent’s message box. Make it larger or close it, then send.' : screen.isMenu ? `Close ${box.menu ?? 'what is open on the agent’s screen'} first.` : 'You can send this when the agent has your answer.'
        : box.editing && (working || runs || held?.queued?.length)
          ? 'You can send this when the agent has finished.'
          : !box.editing && isShellLine(box.text) && line
            ? 'Another command waits already. You can run this when that is done.'
            : null
  // The line above the box has something to say.
  const busy = Boolean(chat.problem) || state !== 'running' || starting || working || runs || awaited || agents > 0 || (state === 'running' && held !== null && !held.atEnd)
  // Text that is there stays in sight. Otherwise the question has the room.
  const hasDraft = box.text !== '' || box.photos.length > 0 || Boolean(box.outgoing)
  const showsBox = canWrite && !ended && (((writes || starting) && !awaited) || hasDraft)
  const lastAt = live ? Date.parse(held.entries.findLast((e) => e.at)?.at ?? '') : NaN

  // A plan, or another file that the agent shows the user.
  const beside = useBeside(sessionId, held !== null && !reading, state === 'running')
  // What went wrong beside the conversation is said here once that is closed.
  const besideNotice = (beside && besideOpen) || box.besideNotice?.calm ? null : box.besideNotice
  const composerNotice = box.notice ?? besideNotice ?? box.commandConfirmation ?? null
  // A panel that is open for nothing would keep the other one of the page closed.
  const hadBeside = useRef(false)
  const hasBeside = beside !== null
  useEffect(() => {
    if (hadBeside.current && !hasBeside) onBeside(false)
    hadBeside.current = hasBeside
  }, [hasBeside, onBeside])
  const closeBeside = () => {
    onBeside(false)
    outbox.besideRead()
  }

  // An entry can be shown in part only.
  const edit = useCallback(
    async (entry: ChatEntry) => {
      try {
        const whole = entry.cut ? await getChatEntry(sessionId, conversation, entry.id) : entry
        if (whole.cut) throw new Error('This message is too long to edit here.')
        outbox.startEdit(conversation, whole)
      } catch (error) {
        outbox.say({ text: errorMessage(error) })
      }
    },
    [outbox, sessionId, conversation],
  )
  const [asksFor, setAsksFor] = useState<Editing>()
  const send = (now: boolean) => {
    void outbox.send(Number.isFinite(lastAt) ? lastAt : undefined, now)
    position.toEnd()
    if (held?.atEnd === false) chat.toLatest()
  }

  const queued = live ? held.queued : null
  useEffect(() => {
    if (!reading) outbox.queueRead(queued)
  }, [outbox, queued, box.outgoing, reading])
  // The agent has just queued a message, or read one.
  const { refresh } = chat
  const queueing = box.outgoing?.state === 'queued' || Boolean(box.pending)
  useEffect(() => {
    if (!queueing) return
    refresh()
    return refresh
  }, [refresh, queueing])

  // What nobody could confirm can still show up in the conversation.
  useEffect(() => {
    if (reading) return
    for (const e of held?.entries.slice(-20) ?? []) if (e.kind === 'user' && !e.from && e.at) outbox.seen(e.text ?? '', Date.parse(e.at))
  }, [held?.entries, outbox, box.outgoing?.state, reading])

  const { heading } = position
  const readOn = useCallback(() => {
    const el = list.current
    // Without anything to scroll nobody goes anywhere: there are buttons for both ends.
    if (!el || el.scrollHeight <= el.clientHeight) return
    if (heading.current === 'up') {
      if (el.scrollTop < READ_ON_PX) void loadOlder()
    } else if (el.scrollHeight - el.scrollTop - el.clientHeight < READ_ON_PX) void loadNewer()
  }, [heading, loadOlder, loadNewer])
  const readOlder = () => {
    heading.current = 'up'
    void loadOlder()
  }
  const onScroll = () => {
    position.onScroll()
    pin.look()
    readOn()
  }

  const { look } = pin
  useEffect(look, [look, blocks])

  // At either end of a part there is nothing left to scroll, so no scroll asks for the rest.
  useEffect(() => {
    if (!held || (held.atEnd && !held.older)) return
    readOn()
    const timer = setInterval(readOn, READ_ON_MS)
    return () => clearInterval(timer)
  }, [held, readOn])

  // The first pages can be shorter than the screen, or hold nothing to show. Without anything to
  // scroll nobody could ask for more. When pages brought nothing the user decides.
  const filled = useRef(-1)
  useEffect(() => {
    const el = list.current
    if (!el || !held?.older || !held.atEnd || held.entries.length >= MAX_FILL || el.scrollHeight > el.clientHeight + FILL_PX) return
    if (held.entries.length === filled.current) return
    filled.current = held.entries.length
    void loadOlder()
  }, [held, loadOlder])

  const toggle = (block: Extract<ChatBlock, { type: 'calls' }>) =>
    setOpenCalls((open) => {
      const next = new Set(open)
      // The calls before or after may still come, so the block goes by any call it has.
      if (block.calls.some((c) => open.has(c.id))) block.calls.forEach((c) => next.delete(c.id))
      else next.add(block.calls[0].id)
      return next
    })

  const row = (block: ChatBlock) => {
    switch (block.type) {
      case 'entry':
        return (
          <>
            <ChatRow entry={block.entry} conversation={conversation} />
            {block.message && held && isWhole(block.message, held) && (
              <div className="-mb-2.5 flex items-center justify-end gap-1">
                {block.entry.at && <Clock at={block.entry.at} />}
                <CopyMessage entries={block.message} conversation={conversation} what="this message" className="bg-background pointer-coarse:after:-bottom-1 pointer-coarse:after:-top-4" />
              </div>
            )}
          </>
        )
      case 'ask':
        if (block.open && live) {
          return (
            <ChatQuestions
              sessionId={sessionId}
              conversation={conversation}
              entry={block.id}
              questions={block.call.tool.questions ?? []}
              calm={block.call.tool.async}
              canWrite={writes}
              onTerminal={onTerminal}
            />
          )
        }
        return <ChatAnswers call={block.call} />
      case 'calls':
        return (
          <ChatCalls
            calls={block.calls}
            open={block.calls.some((c) => openCalls.has(c.id))}
            onToggle={() => toggle(block)}
            live={working && block === blocks.at(-1)}
            conversation={conversation}
            loadEntry={loadEntry}
            views={changeViews}
          />
        )
    }
  }

  return (
    <ChatSession.Provider value={sessionId}>
    <ChatAgent.Provider value={reading?.agent.id ?? ''}>
    <OpenSubagent.Provider value={openCall}>
      {/* The box and the lines around it go by the height that is left, also beside a keyboard. */}
      <div className="relative flex min-h-0 flex-1">
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
      {reading && <SubagentBar agent={reading.agent} asks={reading.asks} onBack={() => reading.onOpen(null)} />}
      <div data-chat inert={opened !== null} style={{ '--chat-pin': pin.text ? '44px' : '0px' } as CSSProperties} className="relative flex min-h-0 flex-1 flex-col [container-type:size]">
        {pin.text && (
          <div className="absolute inset-x-0 top-0 z-10 border-b border-border bg-background [@container_(max-height:320px)]:hidden">
            <div className={COLUMN}>
              <button type="button" onClick={pin.goBack} aria-label={`Back to ${reading ? 'the task' : 'your message'}: ${pin.text}`} className="flex w-full items-center gap-3 py-2 text-left text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring min-tap-44">
                <span className="min-w-0 flex-1 truncate">{pin.text}</span>
                <ChevronUp className="h-4 w-4 shrink-0 text-muted-foreground" />
              </button>
            </div>
          </div>
        )}
        <BeforeChange look={position.beforeChange} />
        <div
          ref={list}
          onScroll={onScroll}
          onClickCapture={(e) => {
            if (e.target instanceof Element && e.target.closest('[aria-expanded], [data-asks] input')) position.hold()
          }}
          tabIndex={0}
          role="log"
          aria-label="Conversation"
          aria-live="off"
          aria-busy={held === null && !chat.none}
          className="min-h-0 flex-1 select-text overflow-y-auto overscroll-contain [overflow-anchor:none] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
        >
          <div ref={content} className={cn(COLUMN, SIZED, 'space-y-3.5 pb-7 pt-3.5 md:pt-5')}>
            {chat.loadingOlder && (
              <div role="status" className="flex items-center justify-center gap-2.5 pb-2.5 pt-1.5 text-[13px] text-muted-foreground">
                <Spinner />
                Loading older messages
              </div>
            )}
            {held?.older && !chat.loadingOlder && (
              <Button variant="ghost" size="sm" className="mx-auto flex text-[13px] text-muted-foreground" onClick={readOlder}>
                Load older messages
              </Button>
            )}
            {chat.none && !starting && !dialog && (
              <div role="status" className="space-y-3 text-sm">
                <p className="text-muted-foreground">{ended ? `${ended}. What it said last is in Terminal.` : chat.none}</p>
                <Button variant="outline" size="sm" className="min-tap-44" onClick={onTerminal}>
                  Open Terminal
                </Button>
              </div>
            )}
            {starting && !dialog && chat.none && (
              <Button variant="outline" size="sm" className="min-tap-44" onClick={onTerminal}>
                Open Terminal
              </Button>
            )}
            {held === null && !chat.none && !chat.problem && <p role="status" className="text-sm text-muted-foreground">Loading the conversation…</p>}
            {held && blocks.length === 0 && !chat.loadingOlder && (
              <p className="text-sm text-muted-foreground">{reading ? 'There is nothing to read yet.' : 'There is nothing here that Chat can show yet. Terminal has everything.'}</p>
            )}
            {reading && held && !held.older && blocks.length > 0 && !blocks.some(startsPart) && (
              <p className="text-[13px] text-muted-foreground">What it was asked to do is not in its conversation.</p>
            )}
            <ChatEdit.Provider value={writes && !reading && !awaited && !box.outgoing ? edit : null}>
              {blocks.filter((b) => b.id !== planInCard).map((block) => {
                // A draft stays the same row, in the same place, when the conversation has it.
                const id = held?.drafted.get(block.id) ?? block.id
                return (
                  <div key={id} data-row={id} data-entry={block.id} className={cn('group/row', startsPart(block) && 'pt-[22px] first:pt-0')}>
                    <ChatRowBoundary of={block} draw={() => row(block)} />
                  </div>
                )
              })}
            </ChatEdit.Provider>
            {said && !dialog && <ChatSaid said={said} outgoing={box.outgoing?.state} onRun={(command) => void outbox.run(command, false)} onClose={closeSaid} onTerminal={onTerminal} />}
            {dialog && (
              <div data-anchor="dialog">
                {asksPlan ? (
                  <ChatPlanCard sessionId={sessionId} plan={plan} isAbove={planAbove !== undefined} canWrite={writes && !announced?.in_terminal} onTerminal={onTerminal} />
                ) : (
                  <ChatDialog wait={isPlanAnnounced ? undefined : announced} menu={box.menu} screen={screen} canWrite={writes && !announced?.in_terminal} folder={cwd} onTerminal={onTerminal} />
                )}
              </div>
            )}
          </div>
        </div>
        <div className="relative flex max-h-[100cqh] shrink-0 flex-col pb-[max(0.5rem,env(safe-area-inset-bottom))] md:pointer-fine:pb-3 [@media_(max-height:240px)_and_(pointer:fine)]:pb-[max(0.25rem,env(safe-area-inset-bottom))]">
          <div className={cn(COLUMN, SIZED, 'relative flex min-h-0 flex-col')}>
            {(position.far || held?.atEnd === false) && (
              <Tip label="Go to the latest message">
                <button
                  type="button"
                  aria-label="Go to the latest message"
                  onClick={() => {
                    position.toEnd()
                    if (held?.atEnd === false) chat.toLatest()
                  }}
                  className="absolute -top-14 right-3.5 z-10 grid h-11 w-11 place-items-center rounded-full border border-input bg-card shadow-lg hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:right-6 md:pointer-fine:h-10 md:pointer-fine:w-10"
                >
                  <ChevronDown className="h-4 w-4" />
                </button>
              </Tip>
            )}
            {openList === 'agents' && subagents.length > 0 && <SubagentList agents={subagents} shown={reading?.agent.id ?? ''} onPick={openAgent} onClose={() => setOpenList(null)} />}
            {openList === 'running' && <RunningList running={running} onClose={closeRunning} />}
            <div className={cn('flex shrink-0 flex-wrap items-center gap-x-2.5 text-sm [@container_(max-height:110px)]:hidden', // Hidden, it has no height either: that would lengthen the page below its end.
              dialog && !chat.problem && !beside && !hasList ? 'sr-only' : (!showsBox || busy || beside || hasList) && 'min-h-11')}>
              <div role="status" className="flex min-w-[min(100%,10rem)] flex-1 items-center gap-2.5">
                {/* Without a conversation, how the agent ended stands in its place. */}
                {reading && !chat.problem ? <SubagentState agent={reading.agent} /> : !(ended && chat.none) && <ChatState
                  problem={chat.problem}
                  state={state}
                  ended={ended}
                  starting={starting}
                  known={Boolean(wait) || live || runs}
                  loaded={held !== null}
                  waiting={Boolean(wait || question) || (dialog && screen.hold !== 'low')}
                  forMessage={wait?.asks === 'message' && !question && !dialog}
                  working={working || runs}
                  since={box.shell?.at ?? (working ? lastRequestAt(blocks) : NaN)}
                  agents={agents}
                  hasList={subagents.length > 0}
                  writes={showsBox}
                />}
              </div>
              {subagents.length > 0 && (
                <Button variant="ghost" size="sm" className="min-tap-44 shrink-0 gap-2" aria-expanded={openList === 'agents'} onClick={() => setOpenList(openList === 'agents' ? null : 'agents')}>
                  <Bot className="h-4 w-4 shrink-0" />
                  {countOf(countRunning(subagents) || subagents.length)}
                </Button>
              )}
              <RunningButton count={running.commands.length} isOpen={openList === 'running'} onOpen={(open) => setOpenList(open ? 'running' : null)} />
              {beside && (
                <Button variant="ghost" size="sm" className="min-tap-44 min-w-0 max-w-[50%] gap-2" aria-expanded={besideOpen} onClick={besideOpen ? closeBeside : () => onBeside(true)}>
                  <FileText className="h-4 w-4 shrink-0" />
                  <span className="truncate">{beside.plan ? 'Plan' : beside.title}</span>
                </Button>
              )}
              {(working || runs) && writes && (
                <Button variant="ghost" size="sm" className="min-tap-44 shrink-0 gap-2 text-destructive-text" disabled={Boolean(box.pending)} onClick={() => void outbox.ask('stop')}>
                  <span aria-hidden="true" className="h-[9px] w-[9px] rounded-[2px] bg-current" />
                  {stopping ? 'Stopping…' : 'Stop'}
                </Button>
              )}
              {ended && !chat.none && (
                <Button variant="outline" size="sm" className="min-tap-44 shrink-0" onClick={onTerminal}>
                  Open Terminal
                </Button>
              )}
              {/* A card with a question has its own button. */}
              {state === 'running' && !canWrite && !headless && !chat.none && !question && !dialog && (
                <Button variant="outline" size="sm" className="min-tap-44 shrink-0" onClick={onTerminal}>
                  Write in Terminal
                </Button>
              )}
            </div>
            {reading && <p className="pb-1 text-[13px] text-muted-foreground">You can read along here. Messages go to the main agent.</p>}
            {ended && !reading && box.text.trim() !== '' && (
              <p className="max-h-32 select-text overflow-y-auto whitespace-pre-wrap break-words pb-2 text-sm">
                <span className="text-muted-foreground">Not sent: </span>
                {box.text}
              </p>
            )}
            {showsBox && (
              <ChatComposer
                sessionId={sessionId}
                paused={paused && !ended ? pausedText(paused) : undefined}
                outbox={outbox}
                box={{ ...box, notice: composerNotice }}
                blocked={blocked}
                line={line}
                onSend={(now) => {
                  // Typed there, a name after it would be the default of all sessions.
                  const command = MODEL_COMMAND.exec(box.text)?.[0].trim()
                  if (command && box.photos.length === 0) {
                    if (box.text.trim() !== command) outbox.say({ text: `A message can’t begin with ${command}. Choose from the list, or begin with another word. Your text is still here.` })
                    else if (box.editing) outbox.cancelEdit()
                    else outbox.write('')
                    setModelsOpen(true)
                  } else if (box.editing) setAsksFor(box.editing)
                  else send(now)
                }}
                onTerminal={onTerminal}
                queued={queued ?? NONE}
                queueUnknown={live && queued === null && (box.queued?.length ?? 0) > 0}
                placeholder={question && !holds ? 'Or write something else' : undefined}
                catalogue={catalogue}
                menu={({ write, focus, addPhoto }) => (
                  <ChatMenu
                    catalogue={catalogue}
                    onUnblock={screen.isMenu && !screen.stays && isOnlyPage(screen.dialog?.servers) ? () => screen.press('Escape') : undefined}
                    blocked={blocked ?? (box.outgoing ? 'A message is on its way.' : working || runs ? 'The agent works. Commands can be sent when it is done.' : null)}
                    onRun={(command, sure) => {
                      void outbox.run(command, sure)
                      position.toEnd()
                    }}
                    onWrite={write}
                    onWritten={focus}
                    onPhoto={addPhoto}
                  />
                )}
                meter={(room) => context && <ChatContext context={context} room={room} />}
                tools={
                  <ChatModels
                    sessionId={sessionId}
                    setup={setup}
                    open={modelsOpen}
                    onOpen={setModelsOpen}
                    blocked={starting ? 'You can change the model when the agent is ready.' : !writes ? 'You can change the model when the session runs.' : awaited ? `You can change the model when ${screen.hold === 'low' ? 'the terminal is larger or closed' : screen.hold === 'page' ? 'the page is closed' : 'the agent has your answer'}.` : box.outgoing ? 'A message is on its way.' : null}
                    question={modelQuestion}
                    onQuestion={setModelQuestion}
                    restartBlocked={working || runs}
                    onNotice={outbox.say}
                    onMode={onMode}
                    onModel={onModel}
                  />
                }
              />
            )}
          </div>
        </div>
      </div>
      {/* It lies over the main conversation, which stays where the user reads. */}
      {opened && (
        <div className="absolute inset-0 z-20 flex bg-background">
          <ChatPartBoundary of={opened} title="This subagent cannot be shown" leave={{ words: 'Back to the main agent', onClick: () => setOpened(null) }} className="flex-1">
            <ReadingAlong sessionId={sessionId} state={state} opened={opened} agents={listed} asks={Boolean(wait || question) || dialog} onOpen={setOpened} />
          </ChatPartBoundary>
        </div>
      )}
      </div>
      {beside && besideOpen && (
        // Where it stands over the conversation as a sheet, what takes its place covers that too.
        <ChatPartBoundary of={beside} title="This file cannot be shown" leave={{ words: 'Close', onClick: closeBeside }} className="absolute inset-0 z-30 bg-background md:static md:w-72 md:shrink-0 md:border-l md:border-border">
        <ChatBesidePanel
          outbox={outbox}
          box={box}
          file={beside}
          canWrite={writes && live && !awaited}
          isBusy={working || Boolean(box.outgoing)}
          onClose={closeBeside}
        />
        </ChatPartBoundary>
      )}
      </div>
      <ChatGoBack open={asksFor !== undefined && asksFor === box.editing} blocked={blocked} later={messagesAfter(box.editing?.entry, held)} subagents={agents} onClose={() => setAsksFor(undefined)} onSend={() => send(false)} />
    </OpenSubagent.Provider>
    </ChatAgent.Provider>
    </ChatSession.Provider>
  )
}

/** ReadingAlong is the conversation of a subagent, with nothing to write or to press. */
function ReadingAlong({ sessionId, state, opened, agents, asks, onOpen }: { sessionId: string; state: SessionState; opened: Subagent; agents: ChatSubagent[] | null; asks: boolean; onOpen: (agent: Subagent | null) => void }) {
  const last = useRef<Subagent | null>(null)
  const agent = openedNow(opened, agents, last.current?.id === opened.id ? last.current : null)
  useEffect(() => {
    if (agents?.some((a) => a.id === agent.id)) last.current = agent
  })
  return <ChatView key={agent.id} sessionId={sessionId} state={agent.state === 'running' ? state : 'dead'} canWrite={false} headless onTerminal={() => {}} reading={{ agent, agents: agents ?? NO_AGENTS, asks, onOpen }} />
}

const countOf = (agents: number) => `${agents} agent${agents === 1 ? '' : 's'}`

/** Nothing of the message is outside the part that the page holds. */
const isWhole = (message: ChatEntry[], { entries, older, atEnd }: ChatWindow) =>
  !(older && message[0] === entries[0]) && (atEnd || message.at(-1) !== entries.at(-1))

/** How many messages came after that one, 0 when the page does not have it. */
function messagesAfter(entry: string | undefined, held: ChatWindow | null): number {
  const at = held?.entries.findIndex((e) => e.id === entry) ?? -1
  return at < 0 ? 0 : held!.entries.slice(at + 1).filter((e) => e.kind === 'user').length
}

/** useSaid keeps what the last command wrote on the agent's screen until the user closes it. */
function useSaid(onScreen: (screen: AgentScreen) => void) {
  const [said, setSaid] = useState<(ScreenAnswer & Pick<AgentScreen, 'servers'>) | null>(null)
  const [closed, setClosed] = useState('')
  const onLook = useCallback((screen: AgentScreen) => {
    onScreen(screen)
    if (screen.hold !== '') return
    const next = screen.said ? { ...screen.said, servers: screen.servers } : null
    setSaid((last) => (last?.run === next?.run && last?.text === next?.text ? last : next))
  }, [onScreen])
  return { said: said?.run === closed ? null : said, closeSaid: () => setClosed(said?.run ?? ''), onLook }
}

/** A message to the agent starts a new part of the conversation. */
const startsPart = (block: ChatBlock) => block.type === 'entry' && block.entry.kind === 'user'

function lastRequestAt(blocks: ChatBlock[]): number {
  const last = blocks.findLast((b) => b.type === 'entry' && b.entry.kind === 'user')
  return last?.type === 'entry' ? Date.parse(last.entry.at ?? '') : NaN
}

const Spinner = () => (
  <span aria-hidden="true" className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-muted-foreground/30 border-t-current motion-reduce:animate-none" />
)

interface ChatStateProps {
  problem: string | null
  state: SessionState
  ended?: string
  starting: boolean
  /** What the agent does is known. Without the end of the conversation it is not. */
  known: boolean
  loaded: boolean
  waiting: boolean
  forMessage: boolean
  working: boolean
  since: number
  agents: number
  /** A button tells how many they are. */
  hasList: boolean
  /** The box below says that the agent waits for a message. */
  writes: boolean
}

/** ChatState says in one line what the agent does now. */
function ChatState({ problem, state, ended, starting, known, loaded, waiting, forMessage, working, since, agents, hasList, writes }: ChatStateProps) {
  const now = useNow(working)
  const quiet = 'truncate text-muted-foreground'
  const helpers = agents > 0 && countOf(agents)
  if (problem) return <span className="truncate text-destructive-text" title={problem}>Not up to date. Trying again…</span>
  if (state === 'dead') return <span className={quiet}>{ended ?? 'This session has ended'}</span>
  if (starting) {
    return (
      <>
        <Spinner />
        <span className="truncate">Starting the agent…</span>
      </>
    )
  }
  if (state !== 'running') return <span className={quiet}>{state === 'pending' ? 'The session is starting' : 'The session is stopping'}</span>
  if (!known) return loaded ? <span className={quiet}>The latest messages are not loaded</span> : null
  if (working) {
    return (
      <>
        <StateDot tone="live" label="" />
        <span>Working</span>
        {Number.isFinite(since) && <span className="tabular-nums text-muted-foreground" aria-hidden="true">{formatDuration(Math.max(1000, now - since))}</span>}
        {helpers && !hasList && <span className={quiet}>{helpers}</span>}
      </>
    )
  }
  if (waiting && !forMessage) {
    return (
      <>
        <StateDot tone="waiting" label="" />
        <span className="truncate">Waiting for your answer</span>
      </>
    )
  }
  if (helpers) {
    return (
      <>
        <StateDot tone="live" label="" />
        <span className="truncate">{hasList ? 'Agents' : helpers} still working</span>
      </>
    )
  }
  return writes ? null : <span className={quiet}>Waiting for your next message</span>
}

/** The request being answered stays in sight, once no message of the user is. */
function usePinnedMessage(list: React.RefObject<HTMLElement | null>) {
  const [text, setText] = useState('')
  const target = useRef<HTMLElement | null>(null)
  return useMemo(() => {
    const messages = () => Array.from(list.current?.querySelectorAll<HTMLElement>('[data-user-message]') ?? [])
    return {
      text,
      look: () => {
        const el = list.current
        if (!el) return
        const { top, bottom } = el.getBoundingClientRect()
        const boxes = messages().map((message) => ({ message, box: message.getBoundingClientRect() }))
        const above = boxes.findLast(({ box }) => box.bottom < top + 8)
        const inSight = boxes.some(({ box }) => box.bottom >= top + 8 && box.top < bottom - 40)
        target.current = above && !inSight ? above.message : null
        setText(target.current?.querySelector('[data-user-text]')?.textContent?.slice(0, 200) ?? '')
      },
      goBack: () => {
        const el = list.current
        if (!el || !target.current) return
        const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
        el.scrollBy({ top: target.current.getBoundingClientRect().top - el.getBoundingClientRect().top - 12, behavior: reduced ? 'auto' : 'smooth' })
      },
    }
  }, [list, text])
}
