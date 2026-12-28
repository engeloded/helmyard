import { askChatAgent, cancelChatLine, editChatMessage, forgetChatResult, getChatMessage, getChatResult, sendChatMessage, uploadChatPhoto, type ChatAsk } from '@/api/client'
import { APIError, type ChatEntry, type ChatMessage, type ChatQueueResult, type ChatRefusal, type ChatSent, type ChatStopped, type WaitingLine } from '@/api/types'
import { readablePhoto } from '@/components/advanced/terminalPhotos'
import { plainText, textToSend } from '@/lib/cleanText'
import { errorMessage } from '@/lib/errorMessage'
import { randomId } from '@/lib/pageUse'
import { bare } from './chatWindow'
import { asMessage, isShellLine } from './shellLine'

/** The daemon refuses more (maxChatPhotos). */
export const MAX_PHOTOS = 6
/** By then the daemon has given up on a message, so what is still not confirmed stays so. */
const SETTLED_MS = 45_000
const CHECK_MS = 2000
/** So long the daemon may fail to read a result before nobody waits for it any more. */
const UNREADABLE_MS = 30_000

const KEY = 'helmyard-chat-draft:'
const MAX_DRAFTS = 50
/** How many messages to remember that the agent queued. */
const MAX_QUEUED = 20
/** The conversation is read once a second, so by then it shows a message that was queued. */
const QUEUE_SHOWN_MS = 2500

/** What the user has written about the file beside the conversation. */
export interface BesideDraft {
  words: string
  /** The place it is about, empty for all of the file. */
  quote: string
}

/** What goes out from beside the conversation: a comment, or the version of the plan to begin with. */
export type Apart = { text: string; comment: BesideDraft } | { start: string }

/** An earlier message that the user writes anew. */
export interface Editing {
  conversation: string
  entry: string
  at?: string
  /** What was in the box before. It comes back afterwards. */
  draft: ChatMessage
}

/** What was in the message box. A shell line is another one than the message with the same text. */
interface Written extends ChatMessage {
  /** It runs in a shell. */
  shell?: boolean
}

/** A message on its way, one of which nobody knows whether it arrived, or one that the agent has
 *  just queued. */
export interface Outgoing extends Written {
  id: string
  at: number
  /** The time of the last entry of the conversation then, by the clock that all entries go by. */
  after?: number
  state: 'sending' | 'unsure' | 'queued'
  /** The agent is to read it at once. */
  now?: boolean
  /** It is none from the message box, and never gets there. */
  apart?: Apart
  /** It takes the place of this one. */
  edit?: Editing
  /** A command from the menu: its text was never in the box. */
  chosen?: boolean
  /** The text as written, where the daemon has to see it so (textToSend). `text` is what it types. */
  raw?: string
}

export interface Notice {
  text: string
  /** Nothing went wrong. */
  calm?: boolean
  /** Only Terminal can help. */
  inTerminal?: boolean
  /** It says that the agent goes on, and is true only as long as it does. */
  goesOn?: boolean
  /** The command that waits until the user is sure. */
  confirm?: string
}

interface Kept extends ChatMessage {
  editing?: Editing
  outgoing?: Outgoing
  /** What the agent queued, and may not have read yet. It can show only the start of a long one,
   *  and none of the photos. */
  queued?: ChatMessage[]
  /** One that never arrived. Sent again as it is, it keeps its id, so that it cannot come twice. */
  lost?: Written & { id: string }
  /** What was asked of the agent, until its result is here. */
  pending?: Pending
  beside?: BesideDraft
  /** The command from here that the daemon keeps until the agent is free. */
  waiting?: LineOfMine
}

interface Pending {
  id: string
  ask: ChatAsk
  /** The command that waited here then. Its text comes back by itself. */
  line?: string
  /** A command ran then. The conversation can tell of its end before the answer comes. */
  shell?: boolean
}

interface LineOfMine {
  id: string
  text: string
  after?: number
}

/** A shell line that the agent took. Its conversation can have it only once it ended. */
export interface ShellRun {
  text: string
  at: number
  after?: number
}

export interface OutboxState extends Kept {
  shell: ShellRun | null
  /** The last command that does not wait any more. The agent's screen can still say so for a moment. */
  lineOver: string | null
  /** A command from another page that waits no more and has not run, and what to say of it. */
  gone: { id: string; notice: string } | null
  uploading: number
  notice: Notice | null
  /** What came of the last thing that went out from beside the conversation. */
  besideNotice: Notice | null
  /** A command that waits in the terminal for a choice. */
  menu: string | null
}

const REFUSALS: Record<ChatRefusal, string> = {
  'not-found': 'Helmyard cannot type into this session. Write in Terminal.',
  dead: 'The session has ended.',
  busy: 'The message box of the agent is not on its screen, or another message is on its way. Your message is still here.',
  question: 'The agent asks you something. Answer that first. Your message is still here.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first. Your message is still here.',
  subagent: 'Terminal shows a subagent. Go back to the main agent there, then send.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then send.',
  command: 'The agent does not know this command. To send it as a message, begin with something other than "/".',
  terminal: 'This command ends the session or is about the terminal itself, so Chat does not send it. Use it in Terminal.',
  unsure: 'This leaves the conversation, or starts something beside it.',
  default: 'This also counts for new sessions, not only for this one.',
  model: 'Typed as a command, this would count for new sessions too. Use the model button beside the message box.',
  address: 'This is not where the sign-in ends.',
  stays: 'The page in Terminal did not close.',
  unanswered: 'The agent’s question is still there after its answer.',
  unseen: 'The agent has not shown what the last key did.',
  queue: 'Helmyard cannot read the queued messages in full. Change them in Terminal.',
  answered: 'The agent’s dialog has its answer already.',
  changed: 'This is not the plan that waits now: it was changed, or the agent has begun with it. Read it again.',
  unkept: 'Helmyard cannot store what the agent would give back, so nothing was done. Take the queued messages back in Terminal.',
  unchecked: 'Helmyard could not check whether the agent is ready. Your message is still here.',
  'shell-busy': 'The agent works, or another command runs. Nothing ran. Your text is still here, and you can run it when that is done.',
  'shell-waiting': 'Another command waits already. Your text is still here, and you can run it when that is done.',
  'shell-menu': 'The message box is not on the agent’s screen. Close the menu that is open there, or make a very low terminal larger. Your text is still here.',
  'shell-dropped': 'Your command did not run: the session or Helmyard ended before its turn came. Your text is still here.',
  'shell-cancelled': 'Your command did not run. Your text is still here.',
  'shell-unread': 'Nothing ran: Helmyard could not read the whole line back from the agent’s message box. Make it shorter, or run it in Terminal. Your text is still here.',
  'shell-left': 'Nothing ran, but the message box in Terminal may still hold the line. Delete it there before you go on. Your text is still here.',
  'shell-mode': 'The message box in Terminal is in shell mode, where a message would run as a command. Leave that there with Backspace, then send. Your message is still here.',
  unfound: 'Helmyard did not find this message on the agent’s screen, or could not tell it from another one there. Nothing was changed, and your text is still here. You can go back in Terminal.',
}

/** The user can still send these, but not in the place of an earlier message. */
const TO_CONFIRM: (ChatRefusal | undefined)[] = ['unsure', 'default']

const refusalOf = (reason: ChatRefusal | undefined): Notice => ({ text: REFUSALS[reason ?? 'unchecked'], inTerminal: reason === 'subagent' || reason === 'side-pane' || reason === 'terminal' || reason?.startsWith('shell-') && reason !== 'shell-busy' })

function refusalOfEdit(reason: ChatRefusal | undefined): Notice {
  const refusal = refusalOf(reason)
  if (!TO_CONFIRM.includes(reason)) return refusal
  return { ...refusal, text: `${refusal.text} It cannot take the place of an earlier message, so nothing was changed. Cancel the edit and send it as a new one.` }
}

function refusalApart(apart: Apart, reason: ChatRefusal | undefined): Notice {
  const refusal = refusalOf(reason)
  return { ...refusal, text: refusal.text.replace(' Your message is still here.', wordsFor(apart).refused) }
}

const QUEUE_REFUSALS: Partial<Record<ChatRefusal, string>> = {
  busy: 'The message box of the agent is not on its screen, or another message is on its way. Try again.',
  draft: 'The message box in Terminal holds text that was not sent. Send or delete it there first.',
  unchecked: 'Helmyard could not check whether the agent is ready. Nothing was changed.',
  'side-pane': 'Terminal is in the pane beside the conversation. Leave it there, then try again.',
}
const STOP_REFUSALS: Partial<Record<ChatRefusal, string>> = {
  unkept: 'The agent was not stopped: Helmyard cannot store the queued messages that it would give back. Take them back in Terminal, then stop it.',
  busy: 'The agent was not stopped: a message is on its way, or something else is on its screen. Try again, or look in Terminal.',
  draft: 'The agent was not stopped: the message box in Terminal holds text, or the agent asks something there. Look in Terminal.',
  subagent: 'Terminal shows a subagent, so the agent was not stopped. Go back to the main agent there, then stop it.',
  'side-pane': 'Terminal is in the pane beside the conversation, so the agent was not stopped. Leave the pane there, then stop it.',
  question: 'The agent asks you something. Answer it, or stop the agent in Terminal.',
}

type Result = ChatStopped | ChatQueueResult

/** What the user has to know of a result, null when all is as they asked. */
function noticeOf(ask: ChatAsk, { outcome, reason, returned, left, lost }: Result): Notice | null {
  const back = returned.length > 0 && `${returned.length > 1 ? 'Your messages are' : 'Your message is'} back here`
  if (lost) return { text: back ? `Helmyard does not know whether the agent has read this. ${back}. Look in Terminal before you send again.` : 'Helmyard does not know what came of this. Look in Terminal.' }
  if (outcome === 'refused') {
    const refusal = refusalOf(reason)
    const text = (ask === 'stop' ? STOP_REFUSALS : QUEUE_REFUSALS)[reason ?? 'unchecked'] ?? refusal.text
    return { ...refusal, text: back ? `${text} ${back}.` : text }
  }
  if (left) return { text: `${back ? `${back}, but some` : 'Some'} text is still in the message box in Terminal. Send or delete it there.` }
  if (outcome === 'unconfirmed') {
    const goesOn = ask === 'stop'
    const text = goesOn ? 'The agent was asked to stop, but goes on. Look in Terminal.' : 'It is not known whether the agent has read this. Look in Terminal.'
    return { text: back ? `${text} ${back}.` : text, goesOn }
  }
  if (back) return { text: `The agent had not read this. ${back}.`, calm: true }
  return ask === 'back' ? { text: 'The agent has read this already.', calm: true } : null
}

export const NO_PHOTOS = 'A command takes no photos. Remove them, or begin with a space to send this as a message.'
const JOINED = 'The command is now a text above what you wrote since. To run it, send it on its own.'

/** The words of Claude Code's own pane. The daemon types them. */
const START_PLAN = 'Start the plan'
const APART = {
  comment: { lost: 'Your comment did not arrive. You can send it again.', unknown: 'It is not known whether the agent has your comment. Look in Terminal before you send it again.', refused: ' Your comment was not sent.' },
  start: { lost: 'Start did not reach the agent. You can start the plan again.', unknown: 'It is not known whether the agent has begun with the plan. Look in Terminal before you start it again.', refused: ' The plan was not started.' },
}
const wordsFor = (apart: Apart) => ('start' in apart ? APART.start : APART.comment)

/** A comment that came back, before what was written since, which can be about another place. */
function mergeComments(back: BesideDraft, since: BesideDraft = { words: '', quote: '' }): BesideDraft {
  if (!since.words.trim() && !since.quote) return back
  const words = back.quote && back.quote !== since.quote ? `“${back.quote}”: ${back.words}` : back.words
  return { words: join(words, since.words), quote: since.quote }
}

/** The daemon answered. Anything else can come from a proxy, or from nobody. */
const isAnswer = (error: unknown): error is APIError => error instanceof APIError && error.status <= 500

const join = (first: string, second: string) => [first, second].filter((text) => text.trim()).join('\n\n')
const same = (a: Written, b: Written) => a.text === b.text && !a.shell === !b.shell && a.photos.join() === b.photos.join()

// Pasted output of a terminal holds sequences and control characters, which the daemon takes out.
const visible = (text: string) => plainText(text).trim()

function readKept(sessionId: string): Kept {
  try {
    const kept = JSON.parse(localStorage.getItem(KEY + sessionId) ?? '{}') as Partial<Kept>
    return { ...kept, text: kept.text ?? '', photos: kept.photos ?? [] }
  } catch {
    return { text: '', photos: [] }
  }
}

function writeKept(sessionId: string, { text, photos, editing, outgoing, queued, lost, pending, beside, waiting }: Kept) {
  const key = KEY + sessionId
  try {
    localStorage.removeItem(key)
    if (!text && photos.length === 0 && !editing && !outgoing && !queued?.length && !pending && !beside && !waiting) return
    const drafts = Object.keys(localStorage).filter((k) => k.startsWith(KEY))
    drafts.slice(0, Math.max(0, drafts.length - MAX_DRAFTS + 1)).forEach((k) => localStorage.removeItem(k))
    localStorage.setItem(key, JSON.stringify({ text, photos, editing, outgoing, queued, lost, pending, beside, waiting, at: Date.now() }))
  } catch {
    // Without storage the draft lives as long as the page.
  }
}

/**
 * Outbox is what the user writes to one session and sends there. It outlives the page's
 * components, so that a message is followed to its end also when the user goes elsewhere, and
 * keeps itself in the browser. It never sends a message again by itself.
 */
export class Outbox {
  private state: OutboxState
  private listeners = new Set<() => void>()
  /** A request of this tab is on its way. */
  private sending = false
  /** What this tab asked of the agent, or fetches the result of. Another tab knows the rest. */
  private asked: string | null = null
  private closed = false
  /** The command that waits and that another page has sent. */
  private elsewhere: WaitingLine | null = null
  /** The commands whose end this page has dealt with. The answer to Run, the one to Stop or Cancel,
   *  and the agent's screen each tell of it, in any order: the text comes into the box only once. */
  private done = new Set<string>()

  constructor(private readonly sessionId: string) {
    this.state = { ...readKept(sessionId), uploading: 0, notice: null, besideNotice: null, menu: null, shell: null, lineOver: null, gone: null }
    // What was queued shows in the conversation by now.
    if (this.state.outgoing?.state === 'queued') this.state.outgoing = undefined
    if (this.state.outgoing) void this.check(this.state.outgoing.id)
    if (this.state.pending) void this.fetchResult(this.state.pending.id)
    if (this.state.waiting) void this.followLine(this.state.waiting.id)
    window.addEventListener('storage', (e) => {
      if (e.key === KEY + sessionId) this.follow(readKept(sessionId))
    })
  }

  /** Takes over what another tab wrote or sent, so that no tab goes on with an old state. */
  private follow(kept: Kept) {
    if (this.closed) return
    const { outgoing, pending, waiting } = this.state
    const own = this.ownPending()
    // The other tab has put its text into the box that both have.
    if (waiting && waiting.id !== kept.waiting?.id) {
      this.done.add(waiting.id)
      this.state = { ...this.state, lineOver: waiting.id }
    }
    if (outgoing?.shell && outgoing.id !== kept.outgoing?.id) this.done.add(outgoing.id)
    if (this.sending) {
      // This tab learns first what became of its message.
      this.state = { ...this.state, text: kept.text, photos: kept.photos, beside: kept.beside, editing: kept.editing, waiting: kept.waiting, pending: own ?? kept.pending }
    } else {
      this.state = { ...this.state, editing: undefined, outgoing: undefined, lost: undefined, queued: undefined, beside: undefined, waiting: undefined, ...kept, pending: own ?? kept.pending }
      const id = kept.outgoing?.id
      // The other tab follows it, unless it was closed.
      if (id && id !== outgoing?.id) setTimeout(() => void this.check(id), SETTLED_MS)
      const asked = kept.pending?.id
      if (asked && asked !== pending?.id) setTimeout(() => void this.fetchResult(asked), SETTLED_MS)
      const line = kept.waiting?.id
      if (line && line !== waiting?.id) setTimeout(() => void this.followLine(line), SETTLED_MS)
    }
    this.listeners.forEach((listener) => listener())
  }

  readonly get = () => this.state

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener)
    return () => void this.listeners.delete(listener)
  }

  private ownPending() {
    const { pending } = this.state
    return pending?.id === this.asked ? pending : undefined
  }

  /** Empties it for good: an answer that comes later is not kept. */
  readonly close = () => {
    this.closed = true
    this.asked = null
    this.state = { text: '', photos: [], uploading: 0, notice: null, besideNotice: null, menu: null, shell: null, lineOver: null, gone: null }
    this.listeners.forEach((listener) => listener())
  }

  private set(change: Partial<OutboxState>) {
    if (this.closed) return
    // What another tab asked for stays with that tab, also when its news is not here yet.
    const pending = this.ownPending() ?? readKept(this.sessionId).pending
    this.state = { ...this.state, pending, ...change }
    writeKept(this.sessionId, this.state)
    this.listeners.forEach((listener) => listener())
  }

  readonly write = (text: string) => this.set({ text, gone: null, notice: null, besideNotice: null })
  readonly comment = (change: Partial<BesideDraft>) => {
    const { words, quote } = { words: '', quote: '', ...this.state.beside, ...change }
    this.set({ beside: words || quote ? { words, quote } : undefined, besideNotice: null })
  }
  readonly besideRead = () => this.set({ besideNotice: null })
  readonly say = (notice: Notice | null) => this.set({ notice })
  readonly agentDone = () => this.state.notice?.goesOn && this.set({ notice: null })
  readonly menuGone = () => this.set({ menu: null })
  readonly removePhoto = (name: string) => this.set({ photos: this.state.photos.filter((p) => p !== name), notice: null })

  readonly addPhotos = async (files: File[]) => {
    const room = Math.max(0, MAX_PHOTOS - this.state.photos.length - this.state.uploading)
    const taken = files.slice(0, room)
    const problems = taken.length < files.length ? [`A message can have ${MAX_PHOTOS} photos.`] : []
    this.set({ uploading: this.state.uploading + taken.length, notice: null })
    for (const file of taken) {
      try {
        const name = await uploadChatPhoto(this.sessionId, await readablePhoto(file))
        this.set({ photos: [...this.state.photos, name], uploading: this.state.uploading - 1 })
      } catch (error) {
        problems.push(`A photo was not added. ${error instanceof TypeError ? 'The connection was lost.' : errorMessage(error)}`)
        this.set({ uploading: this.state.uploading - 1 })
      }
    }
    if (problems.length > 0) this.set({ notice: { text: [...new Set(problems)].join(' ') } })
  }

  /** Puts an earlier message into the box, to be written anew. What was there is set aside. */
  readonly startEdit = (conversation: string, { id, text = '', at }: ChatEntry) => {
    const { editing, outgoing, photos, text: draft } = this.state
    if (outgoing) return
    this.set({ editing: { conversation, entry: id, at, draft: editing?.draft ?? { text: draft, photos } }, text, photos: [], notice: null })
  }

  readonly cancelEdit = () => {
    const { editing } = this.state
    if (editing) this.set({ ...editing.draft, editing: undefined, notice: null })
  }

  /** What was set aside for an edit, with what was written since. */
  private withDraft(edit: Editing | undefined, { text, photos }: ChatMessage = this.state): ChatMessage {
    return edit ? { text: join(asMessage(text), edit.draft.text), photos: [...new Set([...photos, ...edit.draft.photos])] } : { text, photos }
  }

  /** Puts text that came back into the box, before what was written since. */
  readonly putBack = (written: Written, notice: Notice | null = null) => {
    const { outgoing } = this.state
    if (outgoing?.shell) this.done.add(outgoing.id)
    const joined = written.shell && this.state.text.trim() !== ''
    this.set({
      ...this.before(written),
      editing: outgoing?.edit ?? this.state.editing,
      outgoing: undefined,
      notice: notice && joined ? { ...notice, text: `${notice.text} ${JOINED}` } : notice,
    })
  }

  /** What came back, before what was written since. A shell line is one again only when it is alone:
   *  what the user wrote since is never part of a command. */
  private readonly before = ({ text, photos, shell }: Written, since: ChatMessage = this.state): ChatMessage => {
    return { text: join(shell && !since.text.trim() ? text : asMessage(text), since.text), photos: [...new Set([...photos, ...since.photos])] }
  }

  /** What the agent can give back, as it was written. */
  readonly known = () => this.state.queued ?? []

  /** Stops the agent, has it read at once what it has queued, or takes that back. */
  readonly ask = async (ask: ChatAsk) => {
    if (this.state.pending) return
    const id = randomId()
    const { waiting, outgoing, shell } = this.state
    // One that is still on its way to the agent has its own answer too.
    const line = waiting?.id ?? (outgoing?.shell ? outgoing.id : undefined)
    this.asked = id
    // Kept before it goes: what the agent gives back is nowhere else.
    this.set({ pending: { id, ask, ...(line && { line }), ...(shell && { shell: true }) }, notice: null })
    try {
      this.apply(id, await askChatAgent(this.sessionId, id, ask, this.known()))
      if (ask === 'stop' && waiting) await this.lookAtLine(waiting.id) // it does not run then
    } catch (error) {
      if (isAnswer(error)) this.fail(id, errorMessage(error))
      else await this.fetchResult(id)
    }
  }

  /** Finds out what came of a request whose answer was lost. */
  private async fetchResult(id: string) {
    let missing = 0
    let failing: number | null = null
    if (this.state.pending?.id === id) this.asked = id
    while (this.state.pending?.id === id) {
      try {
        return this.apply(id, await getChatResult(this.sessionId, id))
      } catch (error) {
        // Asked twice, since the request itself can still be on its way.
        if (error instanceof APIError && error.status === 404 && ++missing >= 2) return this.fail(id, 'The connection was lost, so nothing was done. Try again.')
        // The file can be damaged. The agent could never be stopped from here while this waits.
        failing = error instanceof APIError && error.status === 500 ? (failing ?? Date.now()) : null
        if (failing !== null && Date.now() - failing >= UNREADABLE_MS) return this.apply(id, { outcome: 'unconfirmed', returned: [], lost: true })
        // Anything else is no answer to what came of it, so the messages can still be there.
        const why = isAnswer(error) && error.status !== 404 ? `What came back from the agent could not be read: ${errorMessage(error)}` : 'The connection was lost.'
        if (this.state.pending?.id === id && !this.state.notice) this.set({ notice: { text: `${why} Trying again…` } })
      }
      await new Promise((done) => setTimeout(done, CHECK_MS))
    }
  }

  private fail(id: string, text: string) {
    if (this.state.pending?.id === id) this.set({ pending: undefined, notice: { text } })
  }

  /** Puts what came back into the box, before what was written since. */
  private apply(id: string, result: Result) {
    const { pending, outgoing, queued, text, photos, shell } = this.state
    if (pending?.id !== id) return // another tab has it
    // When nobody knows, a message twice is better than none.
    const returned = result.lost ? this.known() : result.returned
    const gone = returned.length > 0 || result.left
    const stopped = pending.ask === 'stop' && result.outcome === 'stopped'
    const { line } = result as ChatStopped
    this.set({
      text: join(asMessage(returned.map((m) => m.text).filter(Boolean).join('\n\n')), text),
      photos: [...new Set([...returned.flatMap((m) => m.photos), ...photos])],
      queued: gone ? undefined : queued,
      outgoing: gone && outgoing?.state === 'queued' ? undefined : outgoing,
      pending: undefined,
      notice: noticeOf(pending.ask, { ...result, returned }) ?? (stopped && (shell || pending.shell) ? { text: 'Your command was stopped.', calm: true } : null),
      shell: stopped ? null : shell,
    })
    // From another page. The text is here too, since here is where the user pressed Stop.
    if (line && line.id !== pending.line && !this.knows(line.id)) this.lineBack(line)
    // It is stored here now. The daemon lets go of a result that is never confirmed after a while.
    forgetChatResult(this.sessionId, id).catch((error) => console.debug('The result was not confirmed:', error))
  }

  /** The conversation was read, with what the agent has queued: null when that is not known. */
  readonly queueRead = (texts: string[] | null) => {
    const { outgoing, queued, pending } = this.state
    if (!texts || pending) return
    if (outgoing?.state === 'queued' && texts.length > 0) this.set({ outgoing: undefined })
    else if (!outgoing && queued && texts.length === 0) this.set({ queued: undefined })
  }

  /** Sends what is written. An agent that works queues it, or reads it `now`. */
  readonly send = async (after?: number, now = false) => {
    const written = { text: visible(this.state.text), photos: this.state.photos }
    if (this.state.outgoing || this.state.uploading > 0 || (!written.text && written.photos.length === 0)) return
    const { lost, editing } = this.state
    // What takes the place of an earlier message is a message.
    const shell = !editing && isShellLine(this.state.text)
    if (shell && written.photos.length > 0) return this.set({ notice: { text: NO_PHOTOS } })
    if (shell && written.text === '!') return
    const id = lost && !editing && same(lost, { ...written, shell }) ? lost.id : randomId()
    const raw = textToSend(this.state.text, written.text)
    this.set({ text: '', photos: [], editing: undefined })
    await this.deliver({ id, at: Date.now(), after, state: 'sending', now: now && !shell, edit: editing, ...(shell && { shell }), ...(raw !== written.text && { raw }), ...written })
  }

  /** Sends a command from the menu. What is written stays in the box. */
  readonly run = async (command: string, sure = false) => {
    if (this.state.outgoing) return
    if (this.state.text.trim() === command) this.set({ text: '' }) // the user has just confirmed it
    await this.deliver({ id: randomId(), at: Date.now(), state: 'sending', text: command, photos: [], chosen: true }, sure)
  }

  private async deliver(outgoing: Outgoing, sure = false) {
    const { id, text, photos, shell } = outgoing
    const written = { text, photos, ...(shell && { shell }) }
    const request = { ...written, text: outgoing.raw ?? text }
    // Kept before it goes, so that a page that is closed now still knows of it.
    this.set({ lost: undefined, gone: null, notice: null, besideNotice: null, outgoing })
    this.sending = true
    try {
      const { conversation, entry } = outgoing.edit ?? {}
      this.settle(id, await (conversation && entry ? editChatMessage(this.sessionId, { id, ...request, conversation, entry }) : sendChatMessage(this.sessionId, { id, ...request, ...(sure && { sure }) })))
    } catch (error) {
      if (error instanceof APIError && error.status < 500) {
        // It was not even tried.
        this.putBack({ ...written, photos: written.photos.filter((p) => p !== error.body.photo) }, { text: errorMessage(error) })
      } else {
        void this.check(id)
      }
    } finally {
      this.sending = false
    }
  }

  /** Sends something else than what is in the message box, which stays. Says whether the agent has it. */
  readonly sendApart = async (apart: Apart): Promise<boolean> => {
    if (this.state.outgoing) {
      this.set({ besideNotice: { text: 'Another message is on its way. Nothing was sent.' } })
      return false
    }
    const isStart = 'start' in apart
    const written = { text: isStart ? START_PLAN : visible(apart.text), photos: [] }
    const { lost, beside } = this.state
    const isAgain = !isStart && lost !== undefined && same(lost, written)
    const outgoing: Outgoing = { id: isAgain ? lost.id : randomId(), at: Date.now(), state: 'sending', apart, ...written }
    const given = isStart ? START_PLAN : textToSend(apart.text, written.text)
    // The comment is out of its box like any message, so what is written meanwhile is another one.
    this.set({ outgoing, beside: isStart ? beside : undefined, lost: isAgain ? undefined : lost, notice: null, besideNotice: null })
    this.sending = true
    try {
      return this.settle(outgoing.id, await sendChatMessage(this.sessionId, { id: outgoing.id, ...(isStart ? { text: '', photos: [], start: apart.start } : { ...written, text: given }) }))
    } catch (error) {
      if (error instanceof APIError && error.status < 500) {
        this.giveBack(outgoing, { text: errorMessage(error) })
        return false
      }
    } finally {
      this.sending = false
    }
    return this.check(outgoing.id)
  }

  /** Gives a message back to where it was written. A Start is no text, so only the notice says
   *  what came of it: the user starts the plan again as it is then. */
  private giveBack(outgoing: Outgoing, notice: Notice | null = null) {
    const { apart } = outgoing
    if (!apart) return this.putBack(outgoing, notice)
    const { beside } = this.state
    this.set({ outgoing: undefined, beside: 'start' in apart ? beside : mergeComments(apart.comment, beside), besideNotice: notice })
  }

  /** The user looked and decides. */
  readonly forget = () => this.set({ ...this.withDraft(this.state.outgoing?.edit), outgoing: undefined, notice: null })
  readonly edit = () => {
    const { outgoing } = this.state
    if (outgoing?.apart) this.giveBack(outgoing)
    else if (outgoing) this.set({ ...this.withDraft(outgoing.edit, this.before(outgoing)), outgoing: undefined, notice: null })
  }

  /** Takes back a command that waits. Its text is back in the box where it was written, and in the
   *  one here, when that is another. */
  readonly cancelLine = async (line: WaitingLine) => {
    const { id } = line
    try {
      const { cancelled } = await cancelChatLine(this.sessionId, id)
      if (this.state.waiting?.id === id) await this.lookAtLine(id)
      else if (cancelled && !this.knows(id)) {
        this.set({ notice: null })
        this.lineBack(line)
      }
    } catch (error) {
      if (this.done.has(id) || this.state.gone?.id === id) return // it is known by now
      this.set({ notice: { text: `The command may still wait. ${error instanceof TypeError ? 'The connection was lost.' : errorMessage(error)}` } })
    }
  }

  /** It was sent from here, or this page is done with it. */
  private knows(id: string) {
    const { waiting, outgoing } = this.state
    return waiting?.id === id || outgoing?.id === id || this.done.has(id)
  }

  /** Puts the text of a command that did not run into the box, and says why when that is no wish of
   *  the user. What is said already stays. */
  private lineBack({ id, text }: { id: string; text: string }, why = '') {
    const { waiting, editing, notice, gone } = this.state
    this.done.add(id)
    const line = { text, photos: [], shell: true }
    const joined = (editing?.draft ?? this.state).text.trim() !== ''
    const more = [why, joined && JOINED].filter(Boolean).join(' ')
    this.set({
      waiting: waiting?.id === id ? undefined : waiting,
      lineOver: id,
      gone: gone?.id === id ? null : gone, // it says no more than the box now
      ...(editing ? { editing: { ...editing, draft: this.before(line, editing.draft) } } : this.before(line)),
      ...(more && { notice: { calm: !why, ...notice, text: [notice?.text, more].filter(Boolean).join(' ') } }),
    })
  }

  /** The agent's screen was read, with the command that waits there, if any. */
  readonly lineSeen = (line: WaitingLine | null) => {
    const was = this.elsewhere
    this.elsewhere = line && !this.knows(line.id) ? line : null
    if (was && was.id !== line?.id) void this.lineGone(was)
  }

  /** Says so when a command from another page waits no more and has not run: that page may be closed. */
  private async lineGone({ id, text }: WaitingLine) {
    for (const end = Date.now() + SETTLED_MS; Date.now() < end && !this.knows(id) && this.elsewhere?.id !== id; ) {
      let found: ChatSent | null = null
      try {
        found = await getChatMessage(this.sessionId, id)
      } catch (error) {
        if (error instanceof APIError && error.status === 404) found = { id, outcome: 'refused' }
      }
      if (this.knows(id)) return
      if (found && found.outcome !== 'waiting') {
        const what = { delivered: '', refused: 'A command from another page did not run', unconfirmed: 'It is not known whether a command from another page has run' }[found.outcome]
        if (what) this.set({ gone: { id, notice: `${what}: ${text}` } })
        return
      }
      await new Promise((done) => setTimeout(done, CHECK_MS))
    }
  }

  private async followLine(id: string) {
    while (this.state.waiting?.id === id) {
      await new Promise((done) => setTimeout(done, CHECK_MS))
      await this.lookAtLine(id)
    }
  }

  /** Finds out whether the command still waits, and what came of it. */
  private async lookAtLine(id: string) {
    let found: ChatSent
    try {
      found = await getChatMessage(this.sessionId, id)
    } catch (error) {
      if (!(error instanceof APIError && error.status === 404)) return // the next look can succeed
      found = { id, outcome: 'refused', reason: 'shell-dropped' }
    }
    const { waiting, outgoing } = this.state
    if (waiting?.id !== id || found.outcome === 'waiting') return
    const { text, after } = waiting
    const over = { waiting: undefined, lineOver: id }
    switch (found.outcome) {
      case 'delivered':
        this.done.add(id)
        return this.set({ ...over, shell: { text, at: Date.now(), after } })
      case 'unconfirmed':
        // Shown in the place of a message that is on its way, once that has arrived.
        if (outgoing) return
        this.done.add(id)
        this.set({ ...over, outgoing: { id, text, photos: [], shell: true, at: Date.now(), after, state: 'unsure' } })
        return
      case 'refused':
        this.lineBack(waiting, found.reason === 'shell-cancelled' ? '' : refusalOf(found.reason).text)
    }
  }

  /** The agent is done with a shell line, whatever came of it. */
  readonly shellEnded = () => this.set({ shell: null })

  /** The conversation holds a message of the user of that time. */
  readonly seen = (text: string, at: number) => {
    const { outgoing, shell } = this.state
    if (shell && at > (shell.after ?? 0) && bare(shell.text) === bare(text)) this.shellEnded()
    if (outgoing?.state === 'unsure' && outgoing.after !== undefined && at > outgoing.after && bare(outgoing.text) === bare(text)) this.forget()
  }

  /** Says whether the agent has the message. */
  private settle(id: string, sent: ChatSent): boolean {
    if (this.state.outgoing?.id !== id) return false
    if (this.state.outgoing.edit) {
      forgetChatResult(this.sessionId, id).catch((error) => console.debug('The result was not confirmed:', error))
      if (!this.settleEdit(this.state.outgoing, sent)) return false
    }
    const { outgoing } = this.state
    const { apart } = outgoing
    switch (sent.outcome) {
      case 'waiting': {
        const { text, after } = outgoing
        this.set({ outgoing: undefined, waiting: { id, text, after } })
        void this.followLine(id)
        return true
      }
      case 'delivered': {
        if (apart && 'comment' in apart) this.set({ besideNotice: { text: 'Your comment went to the agent.', calm: true } })
        if (outgoing.shell) {
          const { text, at, after } = outgoing
          this.set({ outgoing: undefined, menu: null, shell: { text, at, after } })
          return true
        }
        if (sent.queued) {
          const { text, photos, now } = outgoing
          this.set({ outgoing: { ...outgoing, state: 'queued' }, queued: [...this.known(), { text, photos }].slice(-MAX_QUEUED) })
          setTimeout(() => {
            if (this.state.outgoing?.id === id) this.set({ outgoing: undefined })
          }, QUEUE_SHOWN_MS)
          if (now) void this.ask('send')
          return true
        }
        const command = /^\/\S+/.exec(outgoing.text)?.[0]
        this.set({
          outgoing: undefined,
          menu: sent.opened_menu ? (command ?? outgoing.text) : null,
          // What is there came since it was sent, such as that Stop did not work.
          notice: this.state.notice ?? (command && !sent.opened_menu ? { text: `${command} was sent.`, calm: true } : null),
        })
        return true
      }
      case 'refused':
        {
          const notice = apart ? refusalApart(apart, sent.reason) : { ...refusalOf(sent.reason), ...(TO_CONFIRM.includes(sent.reason) && { confirm: outgoing.text }) }
          if (outgoing.chosen) this.set({ outgoing: undefined, notice })
          else this.giveBack(outgoing, notice)
        }
        return false
      case 'unconfirmed':
        this.unsure(outgoing)
        return false
    }
  }

  private unsure(outgoing: Outgoing) {
    if (outgoing.apart) this.giveBack(outgoing, { text: wordsFor(outgoing.apart).unknown })
    else this.set({ outgoing: { ...outgoing, state: 'unsure' } })
  }

  /** The agent went back, or nothing has changed, or nobody knows. In the first case what is left
   *  is a message like any other: then it returns true. */
  private settleEdit({ edit, ...message }: Outgoing, sent: ChatSent): boolean {
    if (!sent.went_back) {
      if (sent.outcome === 'refused') this.putBack(message, refusalOfEdit(sent.reason))
      else this.set({ ...this.withDraft(edit, message), outgoing: undefined, notice: { text: 'It is not known whether the agent went back to your earlier message. Look in Terminal before you send this.' } })
      return false
    }
    if (sent.outcome === 'refused') {
      const why = sent.reason === 'draft' ? 'The message box in Terminal still holds the old text. Delete it there, then send this.' : refusalOf(sent.reason).text
      this.set({ ...this.withDraft(edit, message), outgoing: undefined, notice: { text: `The agent went back to before your earlier message, but this was not sent. ${why}` } })
      return false
    }
    this.set({ ...this.withDraft(edit), outgoing: message })
    return true
  }

  /** Finds out what became of a message whose answer was lost, and says whether the agent has it. */
  private async check(id: string): Promise<boolean> {
    let missing = 0
    for (let sent = this.state.outgoing; sent?.id === id; sent = this.state.outgoing) {
      const late = Date.now() - sent.at >= SETTLED_MS
      try {
        const found = await (sent.edit ? getChatResult<ChatSent>(this.sessionId, id) : getChatMessage(this.sessionId, id))
        // The daemon can still be at it: it writes a message down before it types.
        if (found.outcome !== 'unconfirmed' || late || sent.edit) return this.settle(id, found)
      } catch (error) {
        if (this.state.outgoing?.id !== id) return false
        // Asked twice, since the request itself can still be on its way.
        if (error instanceof APIError && error.status === 404 && ++missing >= 2) {
          if (!sent.edit && (!sent.apart || 'comment' in sent.apart)) this.set({ lost: { id, text: sent.text, photos: sent.photos, ...(sent.shell && { shell: true }) } })
          this.giveBack(sent, { text: sent.apart ? wordsFor(sent.apart).lost : 'Your message did not arrive. It is still here.' })
          return false
        }
        if (late && sent.state === 'sending') this.unsure(sent)
      }
      await new Promise((done) => setTimeout(done, CHECK_MS))
    }
    return false
  }
}

const outboxes = new Map<string, Outbox>()

/** Forgets all that was written: whoever uses this browser after a logout must not find it. What is
 *  still on its way is not brought back. */
export function forgetOutboxes(): void {
  outboxes.forEach((outbox) => outbox.close())
  outboxes.clear()
  try {
    for (const key of Object.keys(localStorage)) if (key.startsWith(KEY)) localStorage.removeItem(key)
  } catch (error) {
    console.debug('The browser keeps no drafts:', error)
  }
}

export function outboxOf(sessionId: string): Outbox {
  const outbox = outboxes.get(sessionId) ?? new Outbox(sessionId)
  outboxes.set(sessionId, outbox)
  return outbox
}
