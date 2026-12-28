import { useEffect, useRef, useState } from 'react'
import { listedOf, useSessionSource } from '@/hooks/useSessionSource'
import { sessionLabel } from '@/lib/sessionName'
import { useShell } from '@/routes/shellContext'

/** WaitNews tells a screen reader, when it has nothing else to say, of a session that begins to wait. */
export function WaitNews() {
  const { snapshot } = useShell()
  const { servers, sessions } = useSessionSource()
  const known = useRef<ReadonlySet<string>>(new Set())
  const heard = useRef<ReadonlySet<string>>(new Set())
  const [news, setNews] = useState({ text: '', count: 0 })
  useEffect(() => {
    if (!snapshot) return
    const waits = [
      // Also of a server that is away: it is no news when that comes back.
      ...sessions.filter(({ wait }) => wait).map((item) => ({ name: sessionLabel(item.session), wait: item.wait!, server: item.server })),
      ...listedOf(snapshot).outside.map(({ wait, server }) => ({ name: wait.name, wait, server })),
    ].map(({ name, wait, server }) => ({ server, key: `${server} ${wait.key}`, text: `${name} ${wait.asks === 'message' ? 'has finished' : 'needs you'}.` }))
    // Those that wait already when the page opens, or when a server comes into the list, are no news.
    const fresh = waits.filter(({ key, server }) => heard.current.has(server) && !known.current.has(key))
    heard.current = new Set(servers.filter(({ listed }) => listed).map(({ key }) => key))
    known.current = new Set(waits.map(({ key }) => key))
    if (fresh.length > 0) setNews(({ count }) => ({ text: fresh.map(({ text }) => text).join(' '), count: count + 1 }))
  }, [snapshot, servers, sessions])
  return (
    <p aria-live="polite" data-wait-news className="sr-only">
      {/* The same words again are only read as a new element. */}
      {news.text && <span key={news.count}>{news.text}</span>}
    </p>
  )
}
