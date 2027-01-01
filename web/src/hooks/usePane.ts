import { useEffect, useSyncExternalStore } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { focusSession } from '@/lib/focusSession'
import { sessionIsTaken, sessionOf } from '@/lib/workspace/address'
import { askWindow, hearKeys, openPageAt } from '@/lib/workspace/ask'
import { hearClicks } from '@/lib/workspace/clicks'
import { hearDrags } from '@/lib/workspace/drag'
import { TYPED_INTO } from '@/lib/useHeightAboveKeyboard'
import { hearWindow, onPanePlace, panePlace, tell } from '@/lib/workspace/pane'
import { watchPaneHistory } from '@/lib/workspace/paneHistory'

/** What the window says of the place of this pane. In the window itself it is that of a page alone. */
export const usePanePlace = () => useSyncExternalStore(onPanePlace, panePlace)

/** Whether another pane shows that session, in that view if one is named. */
export const isElsewhere = (ref: string, view?: string) =>
  panePlace().others.some((href) => {
    const other = sessionOf(href)
    return other?.ref === ref && (!view || (other.view ?? 'terminal') === view)
  })

/** usePane has a page live in a pane: it goes where the window says, says where it is, and hands over
 *  what is the window's to do. */
export function usePane() {
  const router = useRouter()
  useEffect(() => {
    const { history } = router
    const stops = [
      hearWindow((message) => {
        if (message.kind === 'focus') return focusSession()
        if (message.kind === 'go' && history.location.href !== message.href) history[message.replace ? 'replace' : 'push'](message.href, undefined, { ignoreBlocker: true })
      }),
      watchPaneHistory(history),
      hearKeys(window),
      hearClicks(false),
      hearDrags((what) => tell({ kind: 'drag', what: what?.kind === 'page' ? { href: what.href } : what && 'pane' })),
      history.block({
        enableBeforeUnload: false,
        blockerFn: ({ currentLocation, nextLocation, action }) => {
          if (action !== 'PUSH' && action !== 'REPLACE') return false
          if (nextLocation.pathname === '/login') {
            askWindow('login')
            return true
          }
          const next = sessionOf(nextLocation.href)
          if (next && nextLocation.state.paneBack === nextLocation.href) return sessionIsTaken(next, panePlace().others)
          if (!next || next.ref === sessionOf(currentLocation.href)?.ref || !isElsewhere(next.ref)) return false
          openPageAt({ href: nextLocation.href, place: 'here' })
          return true
        },
      }),
      history.subscribe(({ action: { type } }) => {
        if (type !== 'PUSH' && type !== 'REPLACE') steps.stepped = true
      }),
    ]
    // Whatever is pressed or gets the focus in here, the user is in this pane now.
    const here = () => tell({ kind: 'focus' })
    window.addEventListener('focus', here)
    window.addEventListener('pointerdown', here, true)
    // An element keeps its focus while another frame has the keyboard, so that alone says nothing.
    // Between a focusout and the focusin after it nothing has the focus, so look once both are done.
    let settled: number | undefined
    const onFocus = () => {
      window.clearTimeout(settled)
      settled = window.setTimeout(() => tell({ kind: 'typing', typing: document.hasFocus() && Boolean(document.activeElement?.closest(TYPED_INTO)) }))
    }
    document.addEventListener('focusin', onFocus)
    document.addEventListener('focusout', onFocus)
    tell({ kind: 'ready', href: history.location.href })
    return () => {
      stops.forEach((stop) => stop())
      window.clearTimeout(settled)
      document.removeEventListener('focusin', onFocus)
      document.removeEventListener('focusout', onFocus)
      window.removeEventListener('focus', here)
      window.removeEventListener('pointerdown', here, true)
    }
  }, [router])

  const href = useRouterState({ select: (s) => s.location.href })
  useEffect(() => {
    tell({ kind: 'at', href, stepped: steps.stepped })
    steps.stepped = false
  }, [href])
}

/** Whether Back or Forward led to the page. */
const steps = { stepped: false }

