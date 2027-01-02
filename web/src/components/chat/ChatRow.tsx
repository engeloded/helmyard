import { createContext, memo, useContext, useState } from 'react'
import { FileText, Pencil } from 'lucide-react'
import { getChatEntry } from '@/api/client'
import type { ChatEntry } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { cn } from '@/lib/utils'
import { formatDuration, type ChatCall } from './chatBlocks'
import { CannotShow } from './ChatBoundary'
import { CopyMessage } from './ChatCopy'
import { ChatPhotos, ChatSession } from './ChatPhotos'
import { ChatAgent } from './subagentList'
import { ChatShellOutput } from './ChatShellOutput'
import { ChatText } from './ChatText'
import { Tip } from '@/components/ui/tip'

/** ChatRow is everything in a conversation but calls of tools and open questions. */
export const ChatRow = memo(function ChatRow({ entry, conversation }: { entry: ChatEntry; conversation: string }) {
  switch (entry.kind) {
    case 'user':
      return entry.from ? <OthersMessage entry={entry} conversation={conversation} /> : <UserMessage entry={entry} conversation={conversation} />
    case 'text':
      return <LongText entry={entry} conversation={conversation}>{(text) => <ChatText text={text} />}</LongText>
    case 'photos':
      return entry.photos ? <ChatPhotos conversation={conversation} entry={entry.id} count={entry.photos} /> : null
    case 'plan':
      return (
        <section aria-label="Plan" className="rounded-2xl glass px-4 pb-4 pt-3 md:px-5">
          <h2 className="mb-2 flex items-center gap-2 text-[13px] font-medium text-muted-foreground">
            <FileText className="h-4 w-4 shrink-0" />
            Plan
          </h2>
          <LongText entry={entry} conversation={conversation}>{(text) => <ChatText text={text} />}</LongText>
        </section>
      )
    case 'finished':
      return <p className="text-[13px] tabular-nums text-muted-foreground">{entry.ms ? `Finished in ${formatDuration(entry.ms)}` : 'Finished'}</p>
    case 'interrupted':
      return <p className="text-[13px] text-muted-foreground">You stopped the agent</p>
    case 'compacted':
      return (
        <p className="my-7 flex items-center gap-3.5 text-center text-[13px] text-muted-foreground before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border">
          The agent summarised everything before this point
        </p>
      )
    case 'skipped':
      return <CannotShow>Something here is too long to show. Terminal may have it.</CannotShow>
    case 'unknown':
      return <CannotShow>Something here cannot be shown. See Terminal.</CannotShow>
    case 'shell':
      return <ChatShellOutput entry={entry} conversation={conversation} />
    case 'tool':
      return null
  }
})

/** ChatEdit takes an earlier message of the user to write it anew, null while none can be. */
export const ChatEdit = createContext<((entry: ChatEntry) => void) | null>(null)

/** Editing replaces text only. A command is no message. */
const isEditable = ({ text, photos, beside }: ChatEntry) => Boolean(text) && !photos && !beside && !/^[/!]/.test(text!)

/** The time stands beside a text that leaves room for it, and else below: it never makes the text
 *  narrower, which would break its words. */
const BESIDE_TIME = 'flex flex-wrap items-end gap-x-4'

function UserMessage({ entry, conversation }: { entry: ChatEntry; conversation: string }) {
  // Nobody but the agent that started it writes to a subagent.
  const isTask = useContext(ChatAgent) !== ''
  const onEdit = useContext(ChatEdit)
  return (
    <div data-user-message className="glass relative ml-auto w-fit max-w-[88%] rounded-[1.375rem] rounded-br-md px-4 py-3 text-base leading-normal md:max-w-[78%] md:px-[1.125rem]">
      <span className="sr-only">{isTask ? 'Task' : 'You'}: </span>
      <div className={BESIDE_TIME}>
        <div className="min-w-0 max-w-full">
          <LongText entry={entry} conversation={conversation}>
            {(text) => <div data-user-text className={cn('whitespace-pre-wrap break-words', entry.shell && 'font-mono text-[15px]')}>{text}</div>}
          </LongText>
        </div>
        <div className="ml-auto flex shrink-0 items-center">
          {entry.at && <Clock at={entry.at} />}
          {onEdit && isEditable(entry) && (
            <Tip label="Edit">
              <button
                type="button"
                aria-label="Edit your message"
                onClick={() => onEdit(entry)}
                className="relative ml-1 grid h-6 w-7 select-none place-items-center rounded-sm bg-card text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:mr-3 pointer-coarse:after:absolute pointer-coarse:after:-inset-x-2 pointer-coarse:after:-inset-y-2.5 pointer-coarse:after:content-[''] pointer-fine:opacity-0 pointer-fine:focus-visible:opacity-100 pointer-fine:group-hover/row:opacity-100"
              >
                <Pencil aria-hidden="true" className="h-[15px] w-[15px]" />
              </button>
            </Tip>
          )}
          {entry.text && <CopyMessage entries={[entry]} conversation={conversation} what={isTask ? 'the task' : 'your message'} className="-mr-1.5 ml-1 bg-card pointer-coarse:after:-inset-y-2.5" />}
        </div>
      </div>
      {entry.photos ? <ChatPhotos conversation={conversation} entry={entry.id} count={entry.photos} /> : null}
    </div>
  )
}

/** OthersMessage is what another session or SessionBay wrote to the agent. It must not look like the
 *  user's own words, so it says who wrote it and stands on the other side. */
function OthersMessage({ entry, conversation }: { entry: ChatEntry; conversation: string }) {
  return (
    <div data-others-message className="relative w-fit max-w-[88%] rounded-[1.375rem] rounded-bl-md border border-dashed border-border px-4 py-3 text-base leading-normal md:max-w-[78%] md:px-[1.125rem]">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <p className="min-w-0 max-w-full break-words text-[13px] font-medium leading-6 text-muted-foreground">Message from {entry.from}</p>
        {entry.at && <Clock at={entry.at} />}
      </div>
      <LongText entry={entry} conversation={conversation}>
        {(text) => <div className="whitespace-pre-wrap break-words">{text}</div>}
      </LongText>
    </div>
  )
}

export function Clock({ at }: { at: string }) {
  const time = new Date(at)
  const today = new Date().toDateString() === time.toDateString()
  const text = time.toLocaleString(undefined, today ? { hour: '2-digit', minute: '2-digit' } : { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
  return (
    <time dateTime={at} title={time.toLocaleString()} className="shrink-0 text-[13px] font-normal leading-6 tabular-nums text-muted-foreground">
      {text}
    </time>
  )
}

/** LongText offers the rest of a text that the page has only in part. */
function LongText({ entry, conversation, children }: { entry: ChatEntry; conversation: string; children: (text: string) => React.ReactNode }) {
  const sessionId = useContext(ChatSession)
  const agent = useContext(ChatAgent)
  const [whole, setWhole] = useState<ChatEntry | null>(null)
  const [loading, setLoading] = useState(false)
  const [problem, setProblem] = useState('')
  const load = async () => {
    setLoading(true)
    try {
      setWhole(await getChatEntry(sessionId, conversation, entry.id, agent))
    } catch (error) {
      setProblem(errorMessage(error))
    }
    setLoading(false)
  }
  return (
    <>
      {children(whole?.text ?? entry.text ?? '')}
      {entry.cut && !whole && (
        <button type="button" aria-expanded={false} aria-busy={loading} onClick={() => void load()} className="min-h-9 min-tap-44 text-[13px] font-medium text-primary">
          {loading ? 'Loading…' : problem || 'Show the whole message'}
        </button>
      )}
      {whole?.cut && <p className="text-[13px] font-normal text-muted-foreground">This is the first part. The rest is too long to show here.</p>}
    </>
  )
}

/** ChatAnswers is what the user chose, or that they did not. */
export function ChatAnswers({ call }: { call: ChatCall }) {
  const answers = call.result?.answers ?? []
  const questions = call.tool.questions ?? []
  const rows = questions.map((q) => ({ question: q.text, answer: answers.find((a) => a.question === q.text)?.answer || (call.result ? 'No answer' : '') }))
  return (
    <div className="glass relative ml-auto w-fit max-w-[88%] rounded-[1.375rem] rounded-br-md px-4 py-3 md:max-w-[78%] md:px-[1.125rem]">
      <div className={BESIDE_TIME}>
        <dl className="min-w-0 max-w-full space-y-2">
          {rows.map((row, i) => (
            <div key={i}>
              <dt className="whitespace-pre-wrap break-words text-sm text-muted-foreground">{row.question}</dt>
              {row.answer && <dd className="whitespace-pre-wrap break-words text-base font-medium">{row.answer}</dd>}
            </div>
          ))}
        </dl>
        {call.endedAt && <div className="ml-auto"><Clock at={call.endedAt} /></div>}
      </div>
    </div>
  )
}
