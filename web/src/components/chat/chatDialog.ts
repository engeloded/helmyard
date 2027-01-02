import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { chooseChatLine, enterSignInAddress, getAgentScreen, getTerminalScreen, pressChatKey } from '@/api/client'
import type { AgentHold, AgentScreen, ChatKey, ChatRefusal, ChatSeen, ServersPage } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { isKeyInSight } from './keyInSight'

const SCREEN_MS = 2000
/** While Chat shows what holds the agent. */
const HELD_MS = 700
/** So long an agent takes to draw what a key did. */
const DRAWN_MS = 250
/** So long nothing can be pressed when the screen asks something new, for a tap that was meant
 *  for what was there before. */
export const SETTLE_MS = 1000
/** So long the first change of a menu's lines comes from the key that was pressed here. */
const OWN_STEP_MS = 1500

export interface DialogOption {
  /** The number that chooses it, absent where the cursor has to go there. */
  key?: ChatKey
  /** Its first row on the screen. */
  line: string
  text: string
  /** The cursor is on it. */
  current: boolean
}

export interface DialogControl {
  key: ChatKey
  /** What the agent says it does. */
  does: string
}

export interface Dialog {
  before: string
  options: DialogOption[]
  after: string
  /** Keys that its own last lines name, where tapping a line is not enough. */
  controls: DialogControl[]
  /** All of the dialog, as it is on the screen. A key goes only to a screen that still has it. */
  seen: string
  /** Its beginning and its end are on the screen. Else nobody can tell what a yes is for. */
  whole: boolean
  /** The agent itself leaves something out, however much room it has. */
  shortened: boolean
  /** A startup choice only offers Cancel when its own footer names Escape. */
  cancel?: boolean
  /** It is a question that nobody here recognises. */
  unread?: boolean
  /** It is the agent's menu of MCP servers, which the daemon has read. */
  servers?: ServersPage
  /** The agent asks something, out of sight behind that menu. */
  waits?: boolean
}

/** A notice of Claude can leave only the end of it. */
const RULE = /^[─━═▔]{20,}|▔$/
const ACROSS = /^[\s─━═╌▔]{20,}$/
const CURSOR = /^\s*[❯›]/
const OPTION = /^\s*[❯›]?\s*([1-9])\.\s+(.*)$/
/** A line that opens more of a menu, below its numbered ones. */
const UNFOLDS = /^\s*[▸▾]/
/** What agents write where they leave something out. */
const LEFT_OUT = /…|\[\.\.\.|^\s*[↑↓]\s*(?:\d+ more|$)|\b\d+ (?:more|hidden|omitted|truncated) (?:lines?|rows?|chars?|characters?)\b|\+\s?\d+ lines?\b/i
/** Above a message of another session, whose words are between the first and the last of these
 *  rules. Claude shortens the sender's name above them. */
const HELD = /^\s*Held message from another session\s*$/
const WORDS = /^╌{20,}/
const AGENT_TITLE = /^\s*>_ OpenAI Codex \(v[\d.]+\)$/
/** Codex marks the way to more lines with the arrow alone, at the edge. */
const BARE_ARROW = /^\s*[↑↓]\s*$/
const MORE_ROWS = /^\s*[↑↓]\s*(?:\d+ more|$)/
/** What a dialog says that is taller than the screen. */
const CLIPPED = /^\s*[↑↓] \d+ more lines?\s*$/

/**
 * parseDialog finds what the agent asks at the bottom of its screen. It begins below the last
 * rule across the screen, or below the last line that begins at the edge, as what the agent
 * did does. A dialog itself is indented. When in doubt there is more to see, never less. What
 * another session wrote can look like anything, so with `held` only what is below it counts. In a
 * `menu` the user opened, there are arrows whatever it says about its keys. A question `atStart`
 * can fill the screen with nothing above it: the daemon knows it by its words.
 */
export function parseDialog(screen: string, held = false, menu = false, atStart = false, startup?: AgentScreen['startup_options']): Dialog | null {
  const lines = screen.replace(/\s+$/, '').split('\n')
  const startBelow = (is: (line: string) => boolean) => {
    const from = lines.findLastIndex((line, i) => is(line) && lines.slice(i + 1).some((l) => l.trim() && !RULE.test(l)))
    return from + 1
  }
  // A menu can have a rule above its hints alone.
  const isFooter = (from: number) => menu && lines.slice(from).join('\n').trim().split(/\n\s*\n/).length === 1 && !lines.slice(from).some((l) => CURSOR.test(l))
  const below = startBelow((l) => RULE.test(l))
  const start = startup ? 0 : below > 0 && isFooter(below) ? 0 : below || startBelow((l) => /^[^\s╌]/.test(l) && !CURSOR.test(l) && !MORE_ROWS.test(l)) || belowTitle(lines)
  const dialog = lines.slice(start)
  if (dialog.every((l) => !l.trim())) return null

  const rule = /^[─━═▔]+/.exec(lines[(startup ? below : start) - 1] ?? '')
  const width = rule?.[0].length ?? 0
  const isHeld = held || dialog.some((l) => HELD.test(l))
  const listRows = startup ? dialog.slice(startup.first, startup.end) : dialog
  const list = isHeld ? belowWords(dialog, width) : numbered(listRows) ?? unnumbered(listRows, width, startup != null)
  const { first, end, options } = startup && list
    ? { first: startup.first, end: startup.end, options: list.options }
    : list ?? { first: -1, end: dialog.length, options: [] }
  const text = (part: string[], caption?: string) =>
    part
      .map((line, i) => i === 0 && caption ? caption : line)
      .filter((line) => !RULE.test(line))
      .map((line) => ACROSS.test(line) ? '' : line)
      .join('\n')
      .replace(/\n{3,}/g, '\n\n')
      .replace(/^\n+|\s+$/g, '')
  const tail = dialog.slice(first < 0 ? 0 : end).join('\n')
  const controls = isHeld ? [] : controlsOf(tail, options.length > 0 && !(menu && dialog.some((l) => MORE_ROWS.test(l))), menu)
  const from = isHeld ? wordsOf(dialog) : 0
  const whole = (startup !== undefined || start > 0 || atStart) && from >= 0 && !(isHeld && options.length === 0) && !dialog.slice(isHeld ? end : 0).some((l) => CLIPPED.test(l)) && !dialog.slice(end).some((l) => MORE_ROWS.test(l))
  return { before: text(dialog.slice(0, first < 0 ? undefined : first), startup?.caption), options, after: text(dialog.slice(end)), controls: startup ? controls.filter(({ key }) => key === 'Enter' || key === 'Up' || key === 'Down') : controls, cancel: startup?.cancel, seen: dialog.join('\n'), whole, shortened: dialog.slice(Math.max(0, from), end).some((l) => LEFT_OUT.test(l)) }
}

/** A page that says nothing about its keys: there is nothing to choose, only to walk through and to close. */
const pageOf = (screen: string): Dialog => ({ before: screen.replace(/\n{3,}/g, '\n\n').replace(/^\s*\n|\s+$/g, ''), options: [], after: '', controls: controlsOf('', false, true), seen: screen, whole: false, shortened: false })

/** The daemon tells only what it has read of that menu, and its text is the same. */
const serversOf = (text: string, servers: ServersPage, waits = false): Dialog => ({ ...pageOf(text), controls: [], whole: true, servers, waits })
const sameServers = (a: Dialog | null, b: Dialog | null) => a?.waits === b?.waits && JSON.stringify(a?.servers) === JSON.stringify(b?.servers)

/** Before the first message nothing is at the edge, but the agent's own title is at the top. What
 *  is higher than the screen has something else there. */
function belowTitle(lines: string[]): number {
  const title = lines.findIndex((l) => l.trim())
  if (!AGENT_TITLE.test(lines[title] ?? '')) return 0
  return lines.findIndex((l, i) => i > title && !l.trim()) + 1
}

/** The row above the words of another session, -1 unless their beginning and end are in sight. */
function wordsOf(dialog: string[]): number {
  const title = dialog.find((l) => l.trim()) ?? ''
  const first = dialog.findIndex((l) => WORDS.test(l))
  return HELD.test(title) && dialog.findLastIndex((l) => WORDS.test(l)) > first ? first : -1
}

function belowWords(dialog: string[], width: number): List | null {
  const below = dialog.findLastIndex((l) => WORDS.test(l)) + 1
  const list = below > 0 ? unnumbered(dialog.slice(below), width) : null
  return list && { ...list, first: list.first + below, end: list.end + below }
}

interface List {
  first: number
  end: number
  options: DialogOption[]
}

/** Only the last list is one to choose from: a command can have numbered lines too. */
function numbered(dialog: string[]): List | null {
  const first = dialog.findLastIndex((l) => OPTION.exec(l)?.[1] === '1')
  if (first < 0) return null
  const options: DialogOption[] = []
  let end = first
  let blank = false
  for (; end < dialog.length; end++) {
    const line = dialog[end]
    const option = OPTION.exec(line)
    if (option && Number(option[1]) === options.length + 1) {
      options.push({ key: option[1] as ChatKey, line: option[0].trim(), text: option[2].trimEnd(), current: CURSOR.test(line) })
      blank = false
    } else if (!line.trim()) {
      blank = true
    } else if (blank || BARE_ARROW.test(line) || RULE.test(line) || CURSOR.test(line) || UNFOLDS.test(line)) {
      break
    } else {
      options[options.length - 1].text += `\n${line.trim()}`
    }
  }
  return { first, end, options }
}

/** The lines around the cursor that begin where the text of its line does. A long one goes on in
 *  the same column, so a row belongs to the one above when its first word had no room there. When
 *  in doubt it is a line of its own: the cursor never stops at one that is none. */
function unnumbered(dialog: string[], width: number, atStart = false): List | null {
  const at = dialog.findLastIndex((l) => CURSOR.test(l))
  const column = at < 0 ? 0 : dialog[at].search(/[^\s❯›]/)
  if ((!atStart && width === 0) || column < 1) return null
  const listed = (l: string | undefined) => l !== undefined && l.replace(/[❯›]/, ' ').search(/\S/) === column
  let first = atStart ? 0 : at
  while (listed(dialog[first - 1])) first--
  let end = atStart ? dialog.length : at + 1
  while (listed(dialog[end])) end++
  const options: DialogOption[] = []
  dialog.slice(first, end).forEach((row, i, rows) => {
    const text = row.slice(column).trimEnd()
    const goesOn = atStart
      ? i > 0 && !listed(row)
      : width > 0 && i > 0 && !CURSOR.test(row) && !/^\p{Lu}/u.test(text) && rows[i - 1].trimEnd().length + 1 + text.split(' ')[0].length > width - 2
    if (goesOn) options[options.length - 1].text += `\n${text.trimStart()}`
    else options.push({ line: text, text, current: CURSOR.test(row) })
  })
  const whole = wholeName(dialog[end - 1], dialog[end], column)
  if (whole) options[options.length - 1].text = whole
  return options.length > 1 ? { first, end: whole ? end + 1 : end, options } : null
}

/** A row "name   value" with the rest of its name, which goes on indented in the next row. It is that
 *  only when its first word had no room before the value, and it has no value or mark of its own. */
function wholeName(row: string, next: string | undefined, column: number): string | null {
  const [before, name] = /^(.*?\S) {3,}(?=\S)/.exec(row) ?? []
  const [, indent, rest, word] = /^( +)((\p{Ll}\S*)(?: \S+)*)\s*$/u.exec(next ?? '') ?? []
  if (!before || !rest || indent.length <= column) return null
  if (name.length + 1 + word.length <= before.length || indent.length + rest.length >= before.length) return null
  return `${name.slice(column)} ${rest}${row.slice(name.length).trimEnd()}`
}

/** What the agent says its keys do: "↑/↓ to navigate · ←/→ to adjust · enter to save", or without
 *  the "to". A menu has all arrows, since its hints can be out of sight or name none. */
function controlsOf(hints: string, listed: boolean, menu: boolean): DialogControl[] {
  const does = (keys: RegExp) => keys.exec(hints)?.[1]
  const short = (key: string) => (menu ? does(new RegExp(`(?:^|·|\\s{2})\\s*${key} (?!to\\b)(\\w+)`, 'im')) : undefined)
  const across = does(/←\s*\/?\s*→ to\s+(\w+)/)
  // Such as "s to use this session only", which goes on in the next row of a narrow screen.
  const letters = [...hints.matchAll(/(?:^|·)\s*([a-z]) to\s([^·]+?)\s*(?=·|$(?![\s\S]))/gm)].map(([, key, what]) => ({ key: key as ChatKey, does: what.replace(/\s+/g, ' ') }))
  // A tap on a line chooses it already. It takes the cursor where something else is done with it.
  const byCursor = !listed || letters.length > 0
  const along = byCursor ? does(/↑\s*\/?\s*↓ to\s+(\w+)/) : undefined
  const enter = byCursor || across ? (does(/\benter to\s+(\w+)/i) ?? short('enter')) : undefined
  const toggles = (['Space', 'Tab'] as const).filter((key) => new RegExp(`\\b${key} (?:to\\s+)?toggle\\b`, 'i').test(hints))
  return [
    ...(along || (menu && byCursor) ? (['Up', 'Down'] as const).map((key) => ({ key, does: along ?? 'move' })) : []),
    ...(across || menu ? (['Left', 'Right'] as const).map((key) => ({ key, does: across ?? 'switch' })) : []),
    ...toggles.map((key) => ({ key, does: 'toggle' })),
    ...letters,
    ...(enter ? [{ key: 'Enter' as const, does: enter }] : []),
  ]
}

/** The keys of a real keyboard, as the agent knows them. */
const PHYSICAL: Readonly<Record<string, ChatKey>> = { ArrowUp: 'Up', ArrowDown: 'Down', ArrowLeft: 'Left', ArrowRight: 'Right', Enter: 'Enter', Escape: 'Escape' }
/** Where a key is text, or has a meaning of its own. */
export const TAKES_KEYS = 'input, textarea, select, [contenteditable="true"], [role="dialog"], [role="menu"], [role="listbox"], .xterm'
const TAKES_ENTER = 'button, a, summary'

/** What a dialog asks, wherever its cursor is. */
const contentOf = (dialog: Dialog | null) => dialog?.seen.replace(/[❯›]/g, ' ').replace(/\s+/g, ' ').trim() ?? ''
const titleOf = (dialog: Dialog | null) => dialog?.seen.trimStart().split('\n')[0].trim() ?? ''
/** The lines to choose from, wherever the cursor is. */
const linesOf = (dialog: Dialog | null) => {
  const { servers = [], tools = [], actions = [] } = dialog?.servers ?? {}
  return JSON.stringify([...(dialog?.options ?? []).map((o) => o.text.trim()), ...[...servers, ...tools].map((s) => s.name), ...actions.map((a) => a.line)])
}
/** These do no more than walk through what the user opened, and leave it. */
const WALKS: ReadonlySet<ChatKey> = new Set(['Up', 'Down', 'Left', 'Right', 'Escape'])

export interface AgentDialog {
  /** What holds the agent, once that is sure. */
  hold: AgentHold
  dialog: Dialog | null
  /** The user opened it. It asks for nothing, so it can be used also where not all of it is in sight. */
  isMenu: boolean
  /** It has just come into sight, and takes no key until its command has arrived. */
  opening: boolean
  /** A key can be pressed now. */
  ready: boolean
  /** The dialog can be closed now, also one that is not all on the screen. */
  closable: boolean
  /** The screen asks something new, which can be answered in a moment. */
  settling: boolean
  /** The dialog has just got its answer, and the agent may not have drawn yet what that did. */
  spent: boolean
  /** The agent asks it at its start. */
  start: boolean
  timeLeft: string
  problem: string | null
  /** Esc was tried, and the page is still there. */
  stays: boolean
  /** For what has the buttons. What goes down is meant for the dialog that is there then: a
   *  finger, or a key, which is one press however long it is held. */
  aim: { onPointerDown: (e: PointerEvent) => void; onKeyDown: (e: KeyboardEvent) => void }
  press: (key: ChatKey) => void
  /** Chooses a line, by its number or by going there. */
  choose: (option: Pick<DialogOption, 'key' | 'line'>) => void
  /** Gives the agent the address where a sign-in ended. */
  enter: (address: string) => void
}

/** What a finger or a key went down on. */
interface Aim {
  dialog: Dialog
  reading: string
}

interface Shown {
  hold: AgentHold
  dialog: Dialog | null
  settling: boolean
  spent: boolean
  start: boolean
  timeLeft: string
}

interface DialogUse {
  /** Chat can show a dialog now. */
  active: boolean
  canWrite: boolean
  /** The session is known to wait for an answer on its screen. */
  announced: boolean
  /** The command from Chat that opened a menu, until that is gone. No more than its title. */
  menu: string | null
  /** A message or command from Chat is on its way. The daemon keeps the keys until it knows what became
   *  of it, which can be a second after a menu is in sight. So that waits. What the agent asks does not:
   *  without a connection this can last much longer than the daemon needs. */
  sending: boolean
  onMenuGone: () => void
  /** Gets every look at the screen of a session that SessionBay can write to. */
  onScreen?: (screen: AgentScreen) => void
}

/** The user opened it. Only the daemon knows that: a command that Chat remembers can be long over. */
const isOwn = (hold: AgentHold) => hold === 'menu' || hold === 'page'

const NOTHING: Shown = { hold: '', dialog: null, settling: false, spent: false, start: false, timeLeft: '' }
const CHANGED = 'The screen has changed, so nothing was chosen. Look again.'
const REFUSALS: Partial<Record<ChatRefusal, string>> = {
  busy: 'Something else is on its way to this session, so nothing was chosen. Try again in a moment.',
  answered: 'This had its answer already, maybe from another device, so nothing was chosen. Look again.',
  subagent: 'Terminal shows a subagent, so nothing was sent. Go back to the main agent there.',
  'side-pane': 'Terminal is in the pane beside the conversation, so nothing was sent. Leave it there.',
  address: 'This is not where this sign-in ends, so nothing was entered. Copy the whole address of the last page.',
  unanswered: 'The question is still there after your answer. The agent may only be slow, so look in Terminal before you answer again.',
  unseen: 'The agent has not shown what the last key did, so nothing was chosen. Wait a moment, or answer in Terminal.',
  stays: 'Esc does not close this, as in an editor. Close it in Terminal.',
}
/** So many readings in a row have to agree: a question of the conversation is on the screen a
 *  moment before Chat has it, and a menu is drawn a moment after its command. */
const SURE = 2

/** useAgentDialog reads what holds the agent on its screen, without connecting to the terminal,
 *  and presses keys there. Each dialog takes one answer, from someone who could read it. A real
 *  keyboard works too, while no field takes its keys. */
export function useAgentDialog(sessionId: string, { active, canWrite, announced, menu, sending, onMenuGone, onScreen }: DialogUse): AgentDialog {
  const [shown, setShown] = useState<Shown>(NOTHING)
  const [pressing, setPressing] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const [stays, setStays] = useState(false)
  const spent = useRef(false)
  const content = useRef('')
  const title = useRef('')
  const lines = useRef('')
  /** When a key from here was last pressed, until a menu has other lines. */
  const steppedAt = useRef(-Infinity)
  /** The daemon's name for the last look at the screen. */
  const reading = useRef('')
  /** The user has just gone on in the menu of the servers. */
  const wentOn = useRef(false)
  const settle = useRef<ReturnType<typeof setTimeout>>(undefined)
  const aimed = useRef<Aim | null | undefined>(undefined)
  /** Enter or a space that is down, wherever it went down. */
  const heldKey = useRef<string | null>(null)
  const reads = useRef(0)
  /** So many readings in a row had a dialog, or none. */
  const run = useRef({ held: false, count: 0 })
  /** So many readings in a row had no menu. */
  const noMenu = useRef(0)
  const isShown = useRef(false)

  const waitForReader = useCallback(() => {
    clearTimeout(settle.current)
    settle.current = setTimeout(() => setShown((s) => ({ ...s, settling: false })), SETTLE_MS)
  }, [])

  const read = useCallback(async () => {
    const turn = ++reads.current
    let screen: AgentScreen | null = null
    try {
      // Into a session of somebody else sessionbay only looks, when that is known to wait.
      screen = canWrite ? await getAgentScreen(sessionId) : { hold: 'unknown', text: (await getTerminalScreen(sessionId)).text }
    } catch {
      // The card itself says where to look. What was read before may no longer be true.
    }
    if (turn !== reads.current) return
    if (screen) onScreen?.(screen)
    let next: Dialog | null = null
    if (screen) {
      const held = screen.hold !== ''
      run.current = { held, count: run.current.held === held ? run.current.count + 1 : 1 }
      if (held) {
        next = screen.servers ? serversOf(screen.text, screen.servers, screen.waits) : screen.hold === 'page' ? pageOf(screen.text) : parseDialog(screen.text, screen.hold === 'message', isOwn(screen.hold), screen.start, screen.startup_options)
        if (next && screen.cut) next = { ...next, whole: false, unread: screen.unread }
      } else {
        setProblem(null)
        setStays(false)
      }
      noMenu.current = isOwn(screen.hold) ? 0 : noMenu.current + 1
      if (menu && noMenu.current >= SURE) onMenuGone()
      reading.current = screen.reading ?? ''
    }
    // What is still there a while after its answer can be the same question again.
    const isBack = spent.current && screen !== null && !screen.answered
    if (screen) spent.current = screen.answered ?? false
    const isNew = contentOf(next) !== content.current || isBack
    content.current = contentOf(next)
    // A menu that is still the same is not new to the user, whatever moved in it or loaded beside its
    // lines. Other lines are, unless a key from here brought them: a tap was meant for the ones before.
    const hasOtherLines = lines.current !== linesOf(next)
    const isOwnStep = performance.now() - steppedAt.current < OWN_STEP_MS
    const isSame = screen !== null && isOwn(screen.hold) && title.current !== '' && title.current === titleOf(next) && (!hasOtherLines || isOwnStep)
    if (hasOtherLines) steppedAt.current = -Infinity
    title.current = titleOf(next)
    lines.current = linesOf(next)
    // Nor is the page of the servers that their own tap led to.
    const ownStep = wentOn.current && next?.servers !== undefined
    wentOn.current = false
    const hasToRead = isNew && !isSame && !ownStep
    if (hasToRead) waitForReader()
    const { count } = run.current
    setShown((s) => {
      const told = screen?.hold ?? s.hold
      const sure = announced || menu !== null || told === 'message' || told === 'plan' || told === 'menu' || s.hold !== '' || count >= SURE
      const now: Shown = { hold: sure ? told : '', dialog: next, settling: next !== null && (hasToRead || s.settling), spent: spent.current, start: screen?.start ?? false, timeLeft: screen?.time_left ?? '' }
      // Most of the time nothing has changed, and nothing is drawn again.
      return s.hold === now.hold && s.dialog?.seen === next?.seen && s.dialog?.whole === next?.whole && s.dialog?.unread === next?.unread && sameServers(s.dialog, next) && s.settling === now.settling && s.spent === now.spent && s.start === now.start && s.timeLeft === now.timeLeft ? s : now
    })
  }, [sessionId, canWrite, announced, menu, onMenuGone, onScreen, waitForReader])

  const latest = useRef(read)
  useEffect(() => {
    latest.current = read
  }, [read])

  useEffect(() => {
    if (!active) return
    let closed = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      if (document.visibilityState === 'visible') await latest.current()
      if (!closed) timer = setTimeout(() => void poll(), isShown.current ? HELD_MS : SCREEN_MS)
    }
    void poll()
    return () => {
      closed = true
      clearTimeout(timer)
      clearTimeout(settle.current)
      reads.current++
      run.current = { held: false, count: 0 }
      spent.current = false
      content.current = ''
      title.current = ''
      lines.current = ''
      steppedAt.current = -Infinity
      aimed.current = undefined
      setShown(NOTHING)
      setProblem(null)
    }
  }, [active, sessionId])

  // What has just become known is looked at right away.
  useEffect(() => {
    if (!active || (!announced && menu === null)) return
    run.current = { held: false, count: 0 }
    noMenu.current = 0
    void latest.current()
  }, [active, announced, menu])

  useEffect(() => {
    const release = () => {
      heldKey.current = null
    }
    window.addEventListener('keyup', release, true)
    window.addEventListener('blur', release)
    return () => {
      window.removeEventListener('keyup', release, true)
      window.removeEventListener('blur', release)
    }
  }, [])

  const { dialog } = shown
  const isMenu = isOwn(shown.hold)
  isShown.current = shown.hold !== ''
  const closable = dialog !== null && !shown.settling && !shown.spent && !pressing && !(sending && isMenu)
  const ready = closable && (dialog.whole || isMenu)
  // The moment to read what is new can last longer than the command, and is the same wait to the user.
  const wasOpening = useRef(false)
  const opening = isMenu && (sending || (shown.settling && wasOpening.current))
  wasOpening.current = opening

  const send = async (inServers: boolean, act: () => ReturnType<typeof pressChatKey>) => {
    setPressing(true)
    setProblem(null)
    try {
      const { pressed, reason } = await act()
      if (!pressed) setProblem((reason && REFUSALS[reason]) ?? CHANGED)
      if (reason === 'stays') setStays(true)
      wentOn.current = pressed && inServers
      if (pressed) steppedAt.current = performance.now()
      await new Promise((done) => setTimeout(done, DRAWN_MS))
    } catch (error) {
      setProblem(`It is not known whether the key was pressed. ${error instanceof TypeError ? 'The connection was lost.' : errorMessage(error)}`)
    }
    await latest.current()
    setPressing(false)
  }

  const take = () => {
    aimed.current = closable ? { dialog, reading: reading.current } : null
  }
  const aim = {
    onPointerDown: take,
    onKeyDown: (e: KeyboardEvent) => {
      if (e.key !== 'Enter' && e.key !== ' ') return
      // Each repetition of Enter would click again, on whatever is there by then.
      if (e.repeat || heldKey.current) return e.preventDefault()
      heldKey.current = e.key
      take()
    },
  }
  const act = (allowed: boolean, how: (seen: ChatSeen) => ReturnType<typeof pressChatKey>, key?: ChatKey) => {
    // Screen readers press without a finger or a key.
    const target = aimed.current === undefined ? dialog && { dialog, reading: reading.current } : aimed.current
    aimed.current = undefined
    if (!allowed || !target || !dialog) return
    const isThere = target.dialog.seen === dialog.seen || (isMenu && key !== undefined && WALKS.has(key) && titleOf(target.dialog) === titleOf(dialog))
    if (!isThere) setProblem(CHANGED)
    else void send(target.dialog.servers !== undefined, () => how({ seen: target.dialog.seen, reading: target.reading }))
  }
  const press = (key: ChatKey) => act(key === 'Escape' ? closable && dialog?.cancel !== false : ready, (seen) => pressChatKey(sessionId, key, seen), key)
  const choose = ({ key, line }: Pick<DialogOption, 'key' | 'line'>) => (key ? press(key) : act(ready, (seen) => chooseChatLine(sessionId, line, seen)))
  const enter = (address: string) => act(ready, (seen) => enterSignInAddress(sessionId, address, seen))

  useEffect(() => {
    // Without a dialog here, such as for a plan, the keys are somebody else's.
    if (!active || !canWrite || !dialog || (!announced && shown.hold === '')) return
    const onKeyDown = (e: globalThis.KeyboardEvent) => {
      const at = e.target instanceof Element ? e.target : null
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || at?.closest(TAKES_KEYS)) return
      // Who still types what they were writing has not read it.
      if (shown.settling) waitForReader()
      const named = dialog.options.some((o) => o.key === e.key) || dialog.controls.some((c) => c.key === e.key)
      const key = named ? (e.key as ChatKey) : PHYSICAL[e.key]
      if (!key || (key === 'Enter' && at?.closest(TAKES_ENTER))) return
      // There each button says what it does, and which other sessions that counts for.
      if (dialog.servers && key !== 'Escape') return
      // The words of a stranger get no answer by a key that was meant for something else. And of
      // a dialog that is not all here, only a menu of the user's own can be closed.
      if (shown.hold === 'message' && key !== 'Escape') return
      if (!dialog.whole && !isMenu) return
      if (shown.hold === 'page' && !WALKS.has(key)) return
      // Of what the agent left out nobody has read enough for the line that it has chosen itself.
      if (dialog.shortened && !isMenu && key === 'Enter') return
      if (!isKeyInSight(key)) return
      e.preventDefault()
      if (e.repeat || heldKey.current) return
      heldKey.current = e.key
      aimed.current = undefined
      press(key)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  })

  return { ...shown, isMenu, opening, ready, closable, problem, stays, aim, press, choose, enter }
}
