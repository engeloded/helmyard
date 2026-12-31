import { useRef, useState } from 'react'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { ArrowLeft } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { closeTopLayer, leaveLayers, onLayerEntry, useHasLayers } from '@/lib/backLayers'
import { useCloseRequest } from '@/lib/closeRequest'
import { usePanePlace } from '@/hooks/usePane'
import { sessionIsTaken, sessionOf } from '@/lib/workspace/address'
import { IN_PANE } from '@/lib/workspace/pane'
import { usePaneHistory } from '@/lib/workspace/paneHistory'
import { NAV_ITEMS, isActive } from './Nav'
import { Tip } from '@/components/ui/tip'

/** The page above a path: the destination that owns it, else the home page, which has none. */
export function parentOf(pathname: string) {
  const path = pathname.replace(/\/+$/, '') || '/'
  if (path === '/') return undefined
  const owner = NAV_ITEMS.find((item) => isActive(path, item))
  return owner && owner.to !== path ? owner.to : '/'
}

/** The browser goes back in a few milliseconds. Silence for this long means that it cannot. */
const BACK_TIMEOUT_MS = 1000

/** useBack goes to the previous screen of the app. The router numbers its own history entries,
 *  so entry 0 is where the app was entered: from there Back opens the parent page instead of
 *  leaving. `back` is undefined where there is nowhere to go. */
function useBack(): (() => void) | undefined {
  const router = useRouter()
  const index = useRouterState({ select: (s) => s.location.state.__TSR_index })
  const parent = useRouterState({ select: (s) => parentOf(s.location.pathname) })
  // The first entry that can still be reached: browsers drop the oldest ones of a long visit.
  const [oldest, setOldest] = useState(0)
  const paneBack = useBackInPane(parent)
  const pending = useRef(false)

  // The frames of a window share one history, whose last step may be that of another pane.
  if (IN_PANE) return paneBack
  const canGoBack = index > oldest
  if (!canGoBack && !parent) return undefined

  // Replaces the entry: pushing would make the next Back return to the page just left.
  const toParent = () => {
    if (parent) void router.navigate({ to: parent, replace: true })
  }

  return () => {
    const { history } = router
    // The browser goes back later. A second press before that could step out of the app.
    if (pending.current) return
    if (!canGoBack) return toParent()
    const from = history.location.href
    const settle = () => {
      clearTimeout(timer)
      stop()
      pending.current = false
    }
    const goBack = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        settle()
        setOldest(history.location.state.__TSR_index)
        toParent()
      }, BACK_TIMEOUT_MS)
      // From inside a sheet, its entry is in the way.
      leaveLayers(() => history.back())
    }
    let timer: ReturnType<typeof setTimeout> | undefined
    pending.current = true
    const stop = history.subscribe(({ location }) => {
      // Deleting a session leaves the same address twice in a row.
      const unmoved = location.href === from
      if (unmoved && location.state.__TSR_index > oldest) return goBack()
      settle()
      if (unmoved) toParent()
    })
    goBack()
  }
}

/** Local navigation keeps the normal route blockers and leaves the other frames where they are. */
function useBackInPane(parent: string | undefined) {
  const { history } = useRouter()
  const { others } = usePanePlace()
  const pages = usePaneHistory()
  if (!IN_PANE) return undefined
  const previous = pages.slice(0, -1).findLast((href) => {
    const target = sessionOf(href)
    return !target || !sessionIsTaken(target, others)
  })
  const to = previous ?? parent
  return to ? () => history.replace(to, { paneBack: to }) : undefined
}

/** useSystemBack makes the Back of an Android phone go where the app's own goes. Its history alone
 *  cannot: a page that a link or an alert opened has nothing behind it, and Chrome passes over
 *  entries that were added without a tap. On the first page, with nothing open, Back leaves. */
export function useSystemBack() {
  const back = useBack()
  const hasLayers = useHasLayers()
  // An entry of a layer is in the way: the step back closes the top one.
  useCloseRequest((!IN_PANE && Boolean(back)) || hasLayers, () => closeTopLayer() || (onLayerEntry() ? window.history.back() : back?.()))
}

/** The one Back button of the app, in the header of every page. */
export function BackButton({ iconOnly = false }: { iconOnly?: boolean } = {}) {
  const back = useBack()
  if (!back) return null
  return (
    <Tip label="Back">
      <Button type="button" variant="ghost" size="sm" className="min-tap-44 h-8 shrink-0 gap-1 px-2" aria-label="Back" onClick={back}>
        <ArrowLeft className="h-4 w-4" />
        {!IN_PANE && !iconOnly && <span className="hidden lg:inline">Back</span>}
      </Button>
    </Tip>
  )
}
