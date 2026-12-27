import { useCallback, useContext } from 'react'
import { getChatEntry } from '@/api/client'
import type { ChatEntry } from '@/api/types'
import { CallBody } from './ChatCalls'
import { ChatSession } from './ChatPhotos'
import { ChatAgent } from './chatSubagents'

/** ChatShellOutput is what a command of the user printed, below its line. It says "failed" only
 *  when the agent does. */
export function ChatShellOutput({ entry, conversation }: { entry: ChatEntry; conversation: string }) {
  const sessionId = useContext(ChatSession)
  const agent = useContext(ChatAgent)
  const loadEntry = useCallback((id: string) => getChatEntry(sessionId, conversation, id, agent), [sessionId, conversation, agent])
  const { result } = entry
  if (!result) return null
  const failed = result.status === 'failed' && `Failed${result.exit ? ` with exit code ${result.exit}` : ''}`
  return (
    <section aria-label="Output of your command" className="overflow-hidden rounded-2xl glass">
      {(failed || !result.output) && (
        <p className="px-3 py-2 text-[13px] text-muted-foreground">
          {failed && <span className="text-destructive-text">{failed}</span>}
          {failed && !result.output && ' · '}
          {!result.output && 'No output'}
        </p>
      )}
      {result.output && (
        <div className={failed ? 'border-t border-border' : undefined}>
          <CallBody call={{ id: entry.id, tool: { verb: 'run', target: '' }, result, resultId: entry.id, cut: Boolean(entry.cut), photos: 0 }} conversation={conversation} loadEntry={loadEntry} />
        </div>
      )}
    </section>
  )
}
