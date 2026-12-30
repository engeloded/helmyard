import { useCallback, useEffect, useRef, useState } from 'react'
import { getBrowserRuntime, installBrowserRuntime, removeBrowserRuntime, type BrowserRuntime } from '@/api/browser'
import { errorMessage } from '@/lib/errorMessage'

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

  const run = async (action: () => Promise<BrowserRuntime>) => {
    if (changing.current || runtime?.job?.running) return
    changing.current = true
    request.current?.abort()
    request.current = null
    setPending(true)
    setFailure('')
    try {
      setRuntime(await action())
    } catch (error) {
      setFailure(errorMessage(error))
    } finally {
      changing.current = false
      setPending(false)
    }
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
