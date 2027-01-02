import { useCallback, useEffect, useRef, useState } from 'react'
import { getBrowserRuntime, installBrowserRuntime, removeBrowserRuntime, type BrowserRuntime } from '@/api/browser'
import { errorMessage } from '@/lib/errorMessage'
import { IN_PANE } from '@/lib/workspace/pane'

const RUNTIME_CHANGE = 'sessionbay:browser-runtime-change'
type RuntimeChange = Promise<{ runtime?: BrowserRuntime; failure: string }>

// The pane's parent is same-origin. Use its event target so a change is seen by
// the window and every subscribed pane before the next poll, even while the POST is in flight.
const runtimeWindow = () => IN_PANE ? window.parent : window

export function useBrowserRuntime(touch: boolean, enabled = true) {
  const [runtime, setRuntime] = useState<BrowserRuntime | null>()
  const [failure, setFailure] = useState('')
  const [pending, setPending] = useState(false)
  const request = useRef<AbortController | null>(null)
  const changing = useRef(false)

  const refresh = useCallback(async () => {
    if (request.current || changing.current) return
    const controller = new AbortController()
    request.current = controller
    try {
      const status = await getBrowserRuntime(controller.signal)
      if (!controller.signal.aborted) setRuntime(status)
    } catch {
      if (!controller.signal.aborted) setRuntime(null)
    } finally {
      if (request.current === controller) request.current = null
    }
  }, [])

  useEffect(() => {
    if (!enabled) {
      setRuntime(undefined)
      return
    }
    let timer: ReturnType<typeof setTimeout>
    let closed = false
    const poll = async () => {
      await refresh()
      if (!closed) timer = setTimeout(poll, runtime?.job?.running ? 1000 : 5000)
    }
    void poll()
    return () => {
      closed = true
      clearTimeout(timer)
      request.current?.abort()
      request.current = null
    }
  }, [enabled, refresh, runtime?.job?.running])

  useEffect(() => {
    let closed = false
    const follow = async (event: Event) => {
      const change = (event as CustomEvent<RuntimeChange>).detail
      changing.current = true
      request.current?.abort()
      request.current = null
      setPending(true)
      setFailure('')
      const result = await change
      if (closed) return
      if (result.runtime) setRuntime(result.runtime)
      setFailure(result.failure)
      changing.current = false
      setPending(false)
    }
    const owner = runtimeWindow()
    owner.addEventListener(RUNTIME_CHANGE, follow)
    return () => {
      closed = true
      changing.current = false
      owner.removeEventListener(RUNTIME_CHANGE, follow)
    }
  }, [])

  const run = async (action: () => Promise<BrowserRuntime>) => {
    if (!enabled || changing.current || runtime?.job?.running) return
    const change: RuntimeChange = action().then(
      (runtime) => ({ runtime, failure: '' }),
      (error: unknown) => ({ failure: errorMessage(error) }),
    )
    runtimeWindow().dispatchEvent(new CustomEvent(RUNTIME_CHANGE, { detail: change }))
    await change
  }

  return {
    runtime: enabled ? runtime : undefined,
    canBrowse: enabled && !touch && runtime?.supported === true && runtime.installed && runtime.usable &&
      !(runtime.job?.running && runtime.job.action === 'remove'),
    failure,
    pending,
    install: (version: string) => run(() => installBrowserRuntime(version)),
    remove: () => run(removeBrowserRuntime),
  }
}
