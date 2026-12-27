import { useEffect, useRef, useState } from 'react'
import { useSessionSource } from '@/hooks/useSessionSource'
import { isWaiting } from '@/lib/sessionOrder'
import { sessionLabel } from '@/lib/sessionName'
import { useShell } from '@/routes/shellContext'

/** WaitNews tells a screen reader, when it has nothing else to say, of a session that begins to wait. */
export function WaitNews() {
  const { snapshot } = useShell()
  const { sessions, outside } = useSessionSource()
  const known = useRef<ReadonlySet<string>>(undefined)
  const [news, setNews] = useState({ text: '', count: 0 })
  useEffect(() => {
    if (!snapshot) return
    const waits = [
      ...sessions.filter(isWaiting).map((item) => ({ name: sessionLabel(item.session), wait: item.wait!, server: item.server })),
      ...outside.map(({ wait, server }) => ({ name: wait.name, wait, server })),
    ].map(({ name, wait, server }) => ({ key: `${server} ${wait.key}`, text: `${name} ${wait.asks === 'message' ? 'has finished' : 'needs you'}.` }))
    // Those that wait already when the page opens are no news.
    const before = known.current ?? new Set(waits.map(({ key }) => key))
    const fresh = waits.filter(({ key }) => !before.has(key))
    known.current = new Set(waits.map(({ key }) => key))
    if (fresh.length > 0) setNews(({ count }) => ({ text: fresh.map(({ text }) => text).join(' '), count: count + 1 }))
  }, [snapshot, sessions, outside])
  return (
    <p aria-live="polite" data-wait-news className="sr-only">
      {/* The same words again are only read as a new element. */}
      {news.text && <span key={news.count}>{news.text}</span>}
    </p>
  )
}
