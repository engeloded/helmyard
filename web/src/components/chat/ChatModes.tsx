import { useEffect, useRef, useState, type ComponentType, type ReactNode } from 'react'
import { chooseChatMode, getChatModes } from '@/api/client'
import type { ChatModesOffered, ModeChosen, PermissionMode } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { asksLess, modeShown, modeWords, shownAs } from '@/lib/permissionModes'
import { cn } from '@/lib/utils'
import type { Notice } from './chatOutbox'
import { menuProblem } from './menuProblem'

const LOOK_MS = 2000

interface ChatModesProps {
  sessionId: string
  /** What the agent may do now, in the words of the daemon. */
  shown: string | undefined
  Item: ComponentType<{ checked: boolean; disabled: boolean; chip?: boolean; onChoose: () => void; children: ReactNode }>
  /** Nothing can be changed now. */
  blocked: boolean
  /** Why the agent took nothing, by the reason. */
  refusal: (reason: ModeChosen['reason']) => string
  onNotice: (notice: Notice | null) => void
  /** Gets the mode that the agent showed after a change, in the words of the daemon. */
  onChanged: (mode: string) => void
  /** A change is on its way, or no longer. It is told also when the list was closed meanwhile. */
  onChoosing?: (choosing: boolean) => void
}

/** ChatModes changes what the agent may do without asking, until it is started again. */
export function ChatModes({ sessionId, shown, Item, blocked, refusal, onNotice, onChanged, onChoosing }: ChatModesProps) {
  const [offered, setOffered] = useState<ChatModesOffered | null>(null)
  /** What the agent showed after the last try, until the page has read it too. */
  const [seen, setSeen] = useState<{ mode: PermissionMode; shown: string | undefined } | null>(null)
  const [asked, setAsked] = useState<PermissionMode | null>(null)
  const [choosing, setChoosing] = useState<PermissionMode | null>(null)
  const [problem, setProblem] = useState<{ text: string; strong?: boolean } | null>(null)
  const isHere = useRef(true)
  const hasRead = useRef(false)

  useEffect(() => {
    isHere.current = true
    return () => {
      isHere.current = false
    }
  }, [])

  // The mode can change in Terminal too. During a change the agent passes others.
  const isChoosing = choosing !== null
  useEffect(() => {
    if (isChoosing) return
    let left = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const look = async () => {
      try {
        const found = await getChatModes(sessionId)
        if (left) return
        if (!hasRead.current) setProblem(null)
        hasRead.current = true
        setOffered(found)
        if (found.now) setSeen(null)
      } catch (error) {
        if (left) return
        if (!hasRead.current) setProblem({ text: `The permission modes were not read. ${errorMessage(error)}` })
      }
      timer = setTimeout(() => void look(), LOOK_MS)
    }
    void look()
    return () => {
      left = true
      clearTimeout(timer)
    }
  }, [sessionId, isChoosing])

  const known = modeShown(shown)
  // Codex tells its mode only after a change, or with its first answer.
  const began = offered?.harness === 'codex' && shown === undefined ? offered.began || undefined : undefined
  const current = seen && seen.shown === shown ? seen.mode : offered?.now || (known ?? began)
  const words = (mode: PermissionMode) => modeWords(offered?.harness, mode)

  const problemOf = ({ outcome, reason, mode }: ModeChosen, wanted: PermissionMode): string => {
    const has = mode ? ` The agent now has ${words(mode).name}.` : ' Look in Terminal which one it has.'
    if (outcome === 'refused') return refusal(reason)
    if (outcome === 'after-turn') return 'Wait until the turn ends to make this change. Claude may cycle through a more permissive mode on the way.'
    if (outcome === 'looser' && mode) return `Careful: the agent was left in ${words(mode).name}, which asks you less than ${words(wanted).name}. ${words(mode).about} Change it now, here or in Terminal.`
    if (outcome === 'missing') return `The agent does not offer ${words(wanted).name} in this session.${has}`
    if (outcome === 'kept') return 'The agent did not show which mode it has, so nothing was changed. Change it in Terminal.'
    if (outcome === 'unopened' || outcome === 'typed') return menuProblem(outcome)
    if (outcome === 'open') return 'A menu of the agent may still be open in Terminal. Close it there, and see which mode the agent has.'
    return `The agent did not confirm ${words(wanted).name}.${has}`
  }

  const choose = async (mode: PermissionMode, sure: boolean) => {
    if (choosing || blocked) return
    if (!sure && mode !== current && asksLess(current, mode)) return setAsked(mode)
    setAsked(null)
    setChoosing(mode)
    onChoosing?.(true)
    setProblem(null)
    onNotice(null)
    let failed: string | null
    let strong = false
    try {
      const result = await chooseChatMode(sessionId, mode, sure)
      if (isHere.current && result.mode) setSeen({ mode: result.mode, shown })
      if (result.mode && offered) onChanged(shownAs(offered.harness, result.mode))
      strong = result.outcome === 'looser'
      if (result.outcome === 'unsure') {
        setChoosing(null)
        onChoosing?.(false)
        return setAsked(mode)
      }
      failed = result.outcome === 'changed' ? null : problemOf(result, mode)
    } catch (error) {
      failed = error instanceof TypeError ? 'The connection was lost, so it is not known whether the mode was changed.' : errorMessage(error)
    }
    setChoosing(null)
    onChoosing?.(false)
    if (failed === null) {
      onNotice({ text: `${words(mode).name}, until the agent is started again.`, calm: true })
    } else {
      if (isHere.current) setProblem({ text: failed, strong })
      if (strong || !isHere.current) onNotice({ text: failed }) // it stays when the list is closed
    }
  }

  if (offered?.modes.length === 0) return null
  const off = blocked || choosing !== null
  return (
    <div role="group" aria-label="Permission mode" className="shrink-0 border-t border-border px-2 pb-1 pt-2">
      <p className="pb-1.5 text-[13px] text-muted-foreground" aria-hidden="true">Permission mode</p>
      {problem && <p role={problem.strong ? 'alert' : 'status'} className={cn('pb-1.5 text-sm', problem.strong ? 'font-medium text-destructive-text' : 'text-warning-foreground')}>{problem.text}</p>}
      {offered && asked ? (
        <>
          <p role="alert" className="pb-2 text-sm text-warning-foreground">
            {words(asked).name} asks you less. {words(asked).about}
          </p>
          <div className="flex flex-wrap gap-1.5">
            <Item chip checked={false} disabled={off} onChoose={() => setAsked(null)}>Cancel</Item>
            <Item chip checked={false} disabled={off} onChoose={() => void choose(asked, true)}>Switch to {words(asked).name}</Item>
          </div>
        </>
      ) : offered && (
        <>
          <div className="flex flex-wrap gap-1.5">
            {offered.modes.map((mode) => (
              <Item key={mode} chip checked={mode === current} disabled={off} onChoose={() => void choose(mode, false)}>
                {choosing === mode ? 'Changing…' : words(mode).name}
              </Item>
            ))}
          </div>
          <p className="pt-1.5 text-[13px] text-muted-foreground">
            {current ? words(current).about : 'It is not known which one the agent has now.'}
            {offered.harness === 'claude' && !offered.modes.includes('yolo') && ' Bypass permissions is only there when a session is started with it.'}
          </p>
        </>
      )}
    </div>
  )
}
