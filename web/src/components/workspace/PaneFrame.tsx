import { useCallback, useEffect, useRef, useState } from 'react'
import { browserAddress, isBrowserPage, setBrowserAddress } from '@/lib/workspace/browser'
import type { WorkspaceDesk } from '@/lib/workspace/desk'
import { setEdits } from '@/lib/workspace/edits'
import { setTitle, setTyping, takeFrame } from '@/lib/workspace/frames'
import { hear, post, readFromPane, type PanePlace, type ToPane } from '@/lib/workspace/messages'
import { frameName } from '@/lib/workspace/pane'

interface Props {
  id: number
  href: string
  title: string
  place: PanePlace
  desk: WorkspaceDesk
  onFlash: () => void
}

const MAIN = 'main-content'

/** PaneFrame is a page of the app in a frame of its own. The frame is made once: another page goes
 *  there by a message, since a new address for the frame would load the whole app again. */
export function PaneFrame({ id, href, title, place, desk, onFlash }: Props) {
  const frame = useRef<HTMLIFrameElement>(null)
  const [src] = useState(href)
  const [isReady, setReady] = useState(false)
  /** Until the page listens, the keyboard stays with the window: the frame would lose its keys. */
  const isListening = useRef(false)
  const latest = useRef({ href, place, onFlash })
  latest.current = { href, place, onFlash }

  const send = useCallback((message: ToPane) => {
    const page = frame.current?.contentWindow
    if (page) post(page, message)
  }, [])

  const focus = useCallback(() => {
    if (!isListening.current) return document.getElementById(MAIN)?.focus()
    frame.current?.focus()
    send({ kind: 'focus' })
  }, [send])

  useEffect(
    () =>
      hear(() => frame.current?.contentWindow, readFromPane, (message) => {
        if (message.kind === 'title') return setTitle(id, message.title)
        if (message.kind === 'browser-address') {
          if (isBrowserPage(latest.current.href)) setBrowserAddress(id, message.url)
          return
        }
        if (message.kind !== 'ready') return desk.hear(id, message)
        // A page that has just loaded has nothing of the one before.
        setEdits(id, null)
        const { href: wanted, place: now } = latest.current
        setReady(true)
        isListening.current = true
        send({ kind: 'place', ...now })
        const url = isBrowserPage(wanted) && isBrowserPage(message.href) ? browserAddress(id) : undefined
        if (url) send({ kind: 'browser-address', url })
        // A browser may bring a frame back where it was before a reload.
        if (message.href !== wanted) send({ kind: 'go', href: wanted, replace: true })
        const at = document.activeElement
        if (now.focused && (!at || at === document.body || at.id === MAIN || at === frame.current)) focus()
      }),
    [id, desk, send, focus],
  )

  const words = JSON.stringify(place)
  useEffect(() => {
    if (isReady) send({ kind: 'place', ...(JSON.parse(words) as PanePlace) })
  }, [isReady, words, send])

  useEffect(
    () => () => {
      setEdits(id, null)
      setTyping(id, false)
    },
    [id],
  )

  useEffect(
    () =>
      takeFrame(id, {
        send,
        focus,
        flash: () => latest.current.onFlash(),
      }),
    [id, send, focus],
  )

  return <iframe ref={frame} name={frameName(id)} src={src} title={title} allow="clipboard-read; clipboard-write; fullscreen" className="block h-full w-full border-0" />
}
