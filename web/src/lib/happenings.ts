import { CircleAlert, CircleCheck, CircleStop, CircleX, MailX, MessageCircleQuestion, MonitorSmartphone, Pause, Play, Power, RotateCcw, Unplug, type LucideIcon } from 'lucide-react'
import type { Happening, Outcome, RunEnd } from '@/api/types'

interface Look {
  icon: LucideIcon
  /** The colour of the icon. Amber is not among them: it is for what needs the user now. */
  tone: string
}

const LOOKS: Record<Happening['what'], Look & { words: string }> = {
  started: { icon: Play, tone: 'text-muted-foreground', words: 'started' },
  resumed: { icon: RotateCcw, tone: 'text-muted-foreground', words: 'was resumed' },
  new_device: { icon: MonitorSmartphone, tone: 'text-foreground', words: 'logged in' },
  asked: { icon: MessageCircleQuestion, tone: 'text-foreground', words: 'asked you' },
  turn_ended: { icon: CircleCheck, tone: 'text-success', words: 'finished its turn' },
  undelivered: { icon: MailX, tone: 'text-destructive-text', words: 'did not get a message' },
  paused: { icon: Pause, tone: 'text-muted-foreground', words: 'was paused by a usage limit' },
  finished: { icon: CircleCheck, tone: 'text-success', words: 'ended' },
  crashed: { icon: CircleX, tone: 'text-destructive-text', words: 'crashed' },
  stopped: { icon: CircleStop, tone: 'text-muted-foreground', words: 'was stopped' },
  lost: { icon: Unplug, tone: 'text-destructive-text', words: 'lost its terminal' },
  rebooted: { icon: Power, tone: 'text-muted-foreground', words: 'was closed by a reboot' },
  not_started: { icon: CircleAlert, tone: 'text-destructive-text', words: 'did not start' },
}

export const lookOf = (what: Happening['what']): Look => LOOKS[what]

/** What happened, after the name of the session. */
export const wordsOf = ({ what, exit_code }: Pick<Happening, 'what' | 'exit_code'>) =>
  what === 'crashed' && exit_code !== undefined ? `crashed with status ${exit_code}` : LOOKS[what].words

const ENDS: Record<Outcome, string> = {
  finished: 'Ended',
  crashed: 'Crashed',
  stopped: 'Stopped',
  lost: 'Lost its terminal',
  rebooted: 'Closed by a reboot',
  not_started: 'Did not start',
}

/** How a session ended, in a word or a few. */
export const endWords = (end: RunEnd) => ENDS[end.outcome]
export const endedBadly = (end: RunEnd | undefined) => end?.outcome === 'crashed' || end?.outcome === 'lost' || end?.outcome === 'not_started'
