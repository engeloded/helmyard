import { useCallback, useEffect, useRef, useState } from 'react'
import { openBrowserStream, readBrowserMessage, type BrowserApproval, type BrowserCommand, type BrowserState } from '@/api/browser'
import { browserPaneID } from '@/lib/workspace/browserPane'

export function useBrowserStream() {
  const [state, setState] = useState<BrowserState>()
  const [selection, setSelection] = useState<string>()
  const [approval, setApproval] = useState<BrowserApproval>()
  const [disconnected, setDisconnected] = useState(false)
  const [connectionError, setConnectionError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const image = useRef<HTMLImageElement>(null)
  const socket = useRef<WebSocket | null>(null)
  const requested = useRef('')

  const send = useCallback((command: BrowserCommand) => {
    const stream = socket.current
    if (!stream || stream.readyState !== WebSocket.OPEN) return false
    if (command.kind === 'mouse' && command.type === 'mouseMoved' && stream.bufferedAmount > 32 * 1024) return false
    stream.send(JSON.stringify(command))
    return true
  }, [])

  const navigate = (url: string) => {
    if (!send({ kind: 'navigate', url })) return false
    requested.current = url
    setApproval(undefined)
    return true
  }

  const dismiss = () => {
    requested.current = ''
    setApproval(undefined)
  }

  const approve = (add = false) => {
    if (state?.control && approval && approval.url === requested.current) send({ kind: 'navigate', url: approval.url, approve: true, add: add || undefined })
    dismiss()
  }

  useEffect(() => {
    const picture = image.current
    const stream = openBrowserStream(browserPaneID())
    stream.binaryType = 'arraybuffer'
    socket.current = stream
    let frame = ''
    let previousFrame = ''
    let target = 0
    let previousState = ''
    let initialError = ''
    const releasePrevious = () => {
      if (previousFrame) URL.revokeObjectURL(previousFrame)
      previousFrame = ''
    }
    picture?.addEventListener('load', releasePrevious)
    const clearImage = () => {
      releasePrevious()
      picture?.removeAttribute('src')
      if (frame) URL.revokeObjectURL(frame)
      frame = ''
    }

    stream.onmessage = ({ data }: MessageEvent<unknown>) => {
      if (typeof data === 'string') {
        if (data === previousState) return
        const message = readBrowserMessage(data)
        if (message?.kind === 'state') {
          previousState = data
          initialError = !message.view ? message.error ?? '' : ''
          if (message.target !== undefined && message.target !== target) {
            target = message.target
            clearImage()
          }
          setState(message)
          if (!message.control) {
            setSelection(undefined)
            requested.current = ''
            setApproval(undefined)
          }
        } else if (message?.kind === 'clipboard') {
          setSelection(message.text)
        } else if (message?.url && message.url === requested.current) {
          setApproval(message)
        }
      } else if ((data instanceof ArrayBuffer || data instanceof Blob) && picture) {
        const next = URL.createObjectURL(new Blob([data], { type: 'image/jpeg' }))
        releasePrevious()
        previousFrame = frame
        frame = next
        picture.src = next
      }
    }
    stream.onclose = () => {
      setDisconnected(true)
      setConnectionError(initialError)
      setState(undefined)
      setApproval(undefined)
      setSelection(undefined)
      requested.current = ''
      clearImage()
    }
    return () => {
      socket.current = null
      stream.onmessage = null
      stream.onclose = null
      stream.close()
      picture?.removeEventListener('load', releasePrevious)
      clearImage()
    }
  }, [attempt])

  return {
    state, approval, selection, disconnected, connectionError, image, send, navigate, approve, dismiss,
    reconnect: () => {
      setDisconnected(false)
      setConnectionError('')
      setAttempt((current) => current + 1)
    },
  }
}
