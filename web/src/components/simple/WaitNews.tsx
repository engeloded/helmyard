import { useEffect, useRef, useState } from 'react'
import { useSessionSource } from '@/hooks/useSessionSource'
import { isBlocked, isWaiting } from '@/lib/sessionOrder'
import { sessionLabel } from '@/lib/sessionName'

/** WaitNews tells a screen reader, when it has nothing else to say, of a session that begins to wait. */
export function WaitNews() {
  const { sessions } = useSessionSource()
  const known = useRef<ReadonlySet<string>>(undefined)
  const [news, setNews] = useState('')
  useEffect(() => {
    const waits = sessions.filter(isWaiting)
    const fresh = known.current ? waits.filter(({ wait }) => !known.current!.has(wait!.key)) : []
    // Those that wait already when the page opens are no news.
    if (known.current || sessions.length > 0) known.current = new Set(waits.map(({ wait }) => wait!.key))
    if (fresh.length > 0) setNews(fresh.map((item) => `${sessionLabel(item.session)} ${isBlocked(item) ? 'needs you' : 'has finished'}.`).join(' '))
  }, [sessions])
  return (
    <p aria-live="polite" data-wait-news className="sr-only">
      {news}
    </p>
  )
}
