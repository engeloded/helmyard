import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { getContextLimit } from '@/api/client'
import type { AgentScreen, AgentSetup, ChatContextSize, ChatPage, ChatSetup, ContextLimit, SessionHarness, SessionState } from '@/api/types'
import { nameShown } from '@/lib/permissionModes'

const AGENTS: Record<SessionHarness, string> = { claude: 'Claude', codex: 'Codex', shell: '' }
const EFFORTS: Record<string, string> = { xhigh: 'extra high' }

export const effortName = (effort: string) => EFFORTS[effort] ?? effort

/** setupLine says what a session runs with: the agent, its model, the effort and what it may do. */
export const setupLine = (setup: AgentSetup | null, harness?: SessionHarness, agent?: string) =>
  [harness && (ownName(harness, agent) ?? AGENTS[harness]), setup?.model, setup?.effort && effortName(setup.effort), setup?.mode && nameShown(setup.mode)].filter(Boolean).join(' · ')

/** setupParts are for a narrow line, the most important first. The agent stands in while nothing
 *  else is known. */
export const setupParts = (setup: AgentSetup | null, harness: SessionHarness, agent?: string) => {
  const known = [setup?.model, setup?.effort && effortName(setup.effort), setup?.mode && nameShown(setup.mode)].filter((part): part is string => Boolean(part))
  return setup?.model ? known : [ownName(harness, agent) ?? AGENTS[harness], ...known]
}

/** The name of an agent that the user configured. The built-in ones are named as their programs. */
const ownName = (harness: SessionHarness, agent?: string) => (agent && agent !== harness ? agent : undefined)

/** addSetup is what the conversation tells after a page that follows it. An agent that was started
 *  again can run with something else, in a conversation that is as long as it was. */
export function addSetup(before: { setup?: ChatSetup; started?: string }, page: ChatPage): ChatSetup | undefined {
  const known = page.started === before.started ? before.setup : before.setup?.context && { context: before.setup.context }
  const { setup } = page
  if (!setup) return known
  // What a new model has for an effort is not that of the last one.
  const model = setup.model ? setup : { ...known, effort: setup.effort ?? known?.effort }
  const window = model.window ?? (known?.model === model.model ? known?.window : undefined)
  // Codex names its model only at the start of a turn, and tells the size later.
  const context = setup.context && { ...setup.context, model: setup.context.model ?? before.setup?.model }
  return { model: model.model, model_id: model.model_id, window, effort: model.effort, mode: setup.mode ?? known?.mode, context: context ?? known?.context }
}

/** withReported puts what the agent itself said before what its conversation tells, which has a model
 *  only with an answer of it, and a mode only with a message. */
export function withReported(told: ChatSetup | undefined, reported: AgentSetup | undefined): ChatSetup | undefined {
  if (!reported?.model) return told
  const same = told?.model === reported.model ? told : undefined
  return {
    context: told?.context,
    model: reported.model,
    model_id: reported.model_id,
    window: reported.window ?? same?.window,
    // Each answer has its effort, and the agent says it only at the end of a turn.
    effort: same?.effort ?? reported.effort,
    mode: reported.mode ?? told?.mode,
  }
}

/** What the screen of an agent told last. */
type OnScreen = Pick<AgentScreen, 'now' | 'began' | 'fresh'>

/** A mode that the agent confirmed. `told` is what the conversation had for it then, and `turn` its
 *  last message from the user. */
export interface ChosenMode {
  mode: string
  told: string | undefined
  turn: string | undefined
}

/** currentSetup puts together what the conversation and the screen tell. The screen is of now, but
 *  for what the agent said when it started. */
export function currentSetup(told: AgentSetup | undefined, { now, began }: OnScreen, chosen: ChosenMode | null = null, turn?: string): AgentSetup {
  // The conversation tells the mode of its last turn, so a change since then counts more.
  const isNewer = chosen !== null && chosen.turn === turn && chosen.told === told?.mode
  const mode = now?.mode ?? (isNewer ? chosen.mode : told?.mode) ?? began?.mode
  const last = told?.model ? told : { ...began, effort: told?.effort ?? began?.effort }
  // Codex writes no level for the one that nobody chose, and a narrow screen cuts it off.
  if (now?.model) return { model: now.model, model_id: now.model === told?.model ? told.model_id : undefined, effort: now.effort ?? (now.model === told?.model ? told.effort : undefined), mode }
  const window = last.window ?? (began?.model === last.model ? began?.window : undefined)
  // Claude's answer to /model can leave out the effort that it keeps, which its title has.
  const effort = now?.effort ?? last.effort ?? (began?.model === last.model ? began?.effort : undefined)
  return { model: last.model, model_id: last.model_id, window, effort, mode }
}

const words = (value: unknown) => (typeof value === 'string' ? value : undefined)

/** wordsOnly drops what is not text. The page draws the setup outside what guards Chat, and an
 *  answer of a newer server can have anything in it. */
const wordsOnly = ({ model, model_id, window, effort, mode }: AgentSetup): AgentSetup => ({
  model: words(model),
  model_id: words(model_id),
  window: words(window) as AgentSetup['window'],
  effort: words(effort),
  mode: words(mode),
})

const limits = new Map<string, Promise<ContextLimit>>()

/** Each model is asked for only once, unless its limit is not known: the daemon can know it later. */
function limitOf(sessionId: string, model: string, window: AgentSetup['window']): Promise<ContextLimit> {
  const key = `${sessionId} ${model} ${window}`
  const known = limits.get(key)
  if (known) return known
  const asked = getContextLimit(sessionId, model, window)
  limits.set(key, asked)
  asked.then(({ limit }) => limit === 0 && limits.delete(key), () => limits.delete(key))
  return asked
}

const NOTHING: OnScreen = {}

interface AgentSetupUse {
  state: SessionState
  canWrite: boolean
  told: ChatSetup | undefined
  reported?: AgentSetup
  /** The page is at the end of the conversation. Further up it hears nothing new of the agent. */
  follows: boolean
  /** The last message from the user that the page has. */
  turn: string | undefined
}

interface ChosenModel {
  model: string
  effort?: string
  turn?: string
  previous: AgentSetup
  transcript: AgentSetup
  /** What the agent had said of its model by then. */
  reported?: string
  /** It has said another one since, so that counts from now on. */
  heard?: boolean
}

/** A live selection can be newer than the model on the in-flight request and its transcript. */
function withChosenModel(setup: AgentSetup, chosen: ChosenModel | null, turn: string | undefined, reported?: string): AgentSetup {
  if (!chosen || chosen.turn !== turn) return setup
  // Its effort comes with the next answer.
  if (chosen.heard || reported !== chosen.reported) return setup.model === chosen.model && !setup.effort ? { ...setup, effort: chosen.effort } : setup
  const alreadyShown = setup.model === chosen.model && setup.effort === chosen.effort
  const stillPrevious = [chosen.previous, chosen.transcript].some((before) => setup.model === before.model && setup.effort === before.effort)
  const missingEffort = setup.model === chosen.model && !setup.effort
  if (alreadyShown || (setup.model && !stillPrevious && !missingEffort)) return setup
  return {
    model: chosen.model,
    model_id: setup.model === chosen.model ? setup.model_id : undefined,
    window: setup.model === chosen.model ? setup.window : undefined,
    effort: chosen.effort,
    mode: setup.mode,
  }
}

/** useAgentSetup is what the agent of a session runs with now, and how full its conversation is. */
export function useAgentSetup(sessionId: string, { state, canWrite, told: written, reported, follows, turn }: AgentSetupUse) {
  const told = useMemo(() => withReported(written, reported), [written, reported])
  const [shown, setScreen] = useState<OnScreen>(NOTHING)
  const onScreen = useCallback(({ now, began, fresh }: AgentScreen) => {
    // Behind a dialog the message box is out of sight, and tells nothing.
    if (Object.keys({ ...now, ...began }).length === 0) return
    setScreen((last) => (JSON.stringify(last) === JSON.stringify({ now, began, fresh }) ? last : { now, began, fresh }))
  }, [])
  // Started again, the agent has another screen.
  const [chosen, setChosen] = useState<ChosenMode | null>(null)
  const [chosenModel, setChosenModel] = useState<ChosenModel | null>(null)
  useEffect(() => () => {
    setScreen(NOTHING)
    setChosen(null)
    setChosenModel(null)
  }, [sessionId, state])
  // The screen is looked at from time to time, and an agent that reports does so at once.
  const screen = useMemo(() => (reported?.model && follows ? { ...shown, now: { effort: shown.now?.effort } } : shown), [shown, reported, follows])
  const observed = useMemo(() => wordsOnly(currentSetup(told, screen, chosen, turn)), [told, screen, chosen, turn])
  const setup = useMemo(() => withChosenModel(observed, chosenModel, turn, reported?.model), [observed, chosenModel, turn, reported?.model])
  // The chooser retains this callback from the moment the request begins.
  // A transient confirmation can arrive before the API responds.
  const onModel = useCallback((model: string, effort?: string) => {
    setChosenModel({
      model, effort, turn, previous: observed,
      transcript: wordsOnly(currentSetup(told, { began: screen.began })), reported: reported?.model,
    })
  }, [observed, screen.began, told, turn, reported?.model])
  useEffect(() => {
    setChosenModel((last) => (last && !last.heard && last.reported !== reported?.model ? { ...last, heard: true } : last))
  }, [reported?.model])
  useEffect(() => {
    if (reported?.mode) setChosen((last) => (last && last.told !== reported.mode ? null : last))
  }, [reported?.mode])
  const latest = useRef({ told: told?.mode, turn })
  latest.current = { told: told?.mode, turn }
  const onMode = useCallback((mode: string) => setChosen({ mode, ...latest.current }), [])

  // What was said before /clear is no longer in it.
  const size = screen.fresh ? undefined : told?.context
  const { model, model_id: modelId, window } = setup
  const ask = canWrite && state === 'running' && size && size.tokens > 0 && size.limit === 0 ? modelId : undefined
  const [asked, setAsked] = useState<{ modelId: string; window: AgentSetup['window']; limit: ContextLimit } | null>(null)
  useEffect(() => {
    if (!ask) return
    let left = false
    limitOf(sessionId, ask, window).then(
      (limit) => {
        if (!left) setAsked({ modelId: ask, window, limit })
      },
      () => {}, // the size alone is still true
    )
    return () => {
      left = true
    }
    // Each answer of the agent has another size, and is a reason to look again.
  }, [sessionId, ask, window, size?.tokens])
  const found = asked && asked.modelId === modelId && asked.window === window ? asked.limit : null
  const wrong = provenWrong(size, model, found)
  useEffect(() => {
    if (wrong > 0) addWrongLimit(sessionId, wrong)
  }, [sessionId, wrong])
  const context = useMemo(() => contextOf(size, model, found, wrongLimitsOf(sessionId)), [sessionId, size, model, found])
  return { setup, context, onScreen, onMode, onModel }
}

const WRONG_LIMITS = 'sessionbay-chat-wrong-limits'
const MAX_WRONG_LIMITS = 50

/** The agent can go a little beyond the limit before it sums up. This far, it has another one. */
const WELL_BEYOND = 1.1

/** The limits that a conversation of the session went well beyond. They stay wrong when it is
 *  summed up, also after the page was loaded again. */
export const wrongLimitsOf = (sessionId: string): number[] => keptWrongLimits().filter((k) => k.session === sessionId).map((k) => k.limit)

interface WrongLimit {
  session: string
  limit: number
}

function keptWrongLimits(): WrongLimit[] {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(WRONG_LIMITS) ?? '[]')
    return Array.isArray(kept) ? kept.filter((k) => typeof k?.session === 'string' && typeof k.limit === 'number') : []
  } catch {
    return []
  }
}

export function addWrongLimit(session: string, limit: number) {
  if (wrongLimitsOf(session).includes(limit)) return
  try {
    localStorage.setItem(WRONG_LIMITS, JSON.stringify([...keptWrongLimits(), { session, limit }].slice(-MAX_WRONG_LIMITS)))
  } catch {
    // Without storage the size stands alone only while it is beyond the limit.
  }
}

const NO_LIMIT: ContextLimit = { limit: 0, compacts: false }

/** The limit of the model that is there now, 0 when it is not known. */
function limitFor(size: ChatContextSize, model: string | undefined, asked: ContextLimit | null): ContextLimit {
  const own = model === undefined || size.model === undefined || model === size.model ? size : NO_LIMIT
  return own.limit > 0 ? own : (asked ?? own)
}

/** provenWrong is the limit that the conversation is well beyond, 0 when there is none. */
export function provenWrong(size: ChatContextSize | undefined, model: string | undefined, asked: ContextLimit | null): number {
  const { limit } = size ? limitFor(size, model, asked) : NO_LIMIT
  return size && limit > 0 && size.tokens > limit * WELL_BEYOND ? limit : 0
}

/** contextOf is the size with the limit of the model that is there now, null when it is not known.
 *  A limit that the conversation is already beyond is none, and neither is one that proved wrong. */
export function contextOf(size: ChatContextSize | undefined, model: string | undefined, asked: ContextLimit | null, wrong: number[] = []): ChatContextSize | null {
  if (!size || size.tokens <= 0) return null
  const { limit, compacts } = limitFor(size, model, asked)
  return limit >= size.tokens && !wrong.includes(limit) ? { ...size, limit, compacts } : { ...size, ...NO_LIMIT }
}
