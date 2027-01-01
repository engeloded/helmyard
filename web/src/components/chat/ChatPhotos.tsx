import { createContext, useContext, useEffect, useState } from 'react'
import { getChatPhoto } from '@/api/client'
import { ChatAgent } from './subagentList'
import { PhotoLink } from './PhotoLink'

export const ChatSession = createContext('')

/** ChatPhotos are photos kept in the conversation. Each has its height before it is there, so
 *  that nothing moves when it comes. */
export function ChatPhotos({ conversation, entry, count }: { conversation: string; entry: string; count: number }) {
  return (
    <div className="mt-3 flex flex-wrap gap-2">
      {Array.from({ length: count }, (_, n) => (
        <Photo key={n} conversation={conversation} entry={entry} n={n} />
      ))}
    </div>
  )
}

function Photo({ conversation, entry, n }: { conversation: string; entry: string; n: number }) {
  const sessionId = useContext(ChatSession)
  const agent = useContext(ChatAgent)
  const [url, setUrl] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let closed = false
    let made = ''
    getChatPhoto(sessionId, conversation, entry, n, agent).then(
      (photo) => {
        if (closed) return
        made = URL.createObjectURL(photo)
        setUrl(made)
      },
      () => {
        if (!closed) setFailed(true)
      },
    )
    return () => {
      closed = true
      if (made) URL.revokeObjectURL(made)
    }
  }, [sessionId, conversation, entry, n, agent])
  if (failed) return <span className="text-sm font-normal text-muted-foreground">A photo that cannot be shown here</span>
  if (!url) return <span role="status" aria-label="Loading a photo" className="h-[168px] w-40 rounded-md border border-border bg-muted" />
  return (
    <PhotoLink url={url}>
      <img src={url} alt="" onError={() => setFailed(true)} className="h-[168px] w-auto max-w-full rounded-md border border-border object-contain" />
    </PhotoLink>
  )
}
