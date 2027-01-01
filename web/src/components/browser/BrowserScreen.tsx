import { useCallback, useEffect, useRef, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import type { BrowserCommand, MouseButton } from '@/api/browser'
import { browserFrameClass } from '@/lib/browserFrames'

type Send = (command: BrowserCommand) => boolean

const buttons: MouseButton[] = ['left', 'middle', 'right', 'back', 'forward']

function modifiers(event: { altKey: boolean; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) {
  return Number(event.altKey) | (Number(event.ctrlKey) << 1) | (Number(event.metaKey) << 2) | (Number(event.shiftKey) << 3)
}

function framePoint(image: HTMLCanvasElement | HTMLImageElement | null, event: { clientX: number; clientY: number }, clamp = false) {
  if (!image) return
  const native = image instanceof HTMLImageElement
  const width = native ? image.naturalWidth : image.width
  const height = native ? image.naturalHeight : image.height
  if (!width || !height) return
  const rect = image.getBoundingClientRect()
  if (!rect.width || !rect.height) return
  const x = (event.clientX - rect.left) * width / rect.width
  const y = (event.clientY - rect.top) * height / rect.height
  if (!clamp && (x < 0 || y < 0 || x >= width || y >= height)) return
  return {
    x: Math.max(0, Math.min(width - 1, x)),
    y: Math.max(0, Math.min(height - 1, y)),
  }
}

function useScreenSize(stage: RefObject<HTMLDivElement | null>, control: boolean, send: Send, target = 0) {
  useEffect(() => {
    const surface = stage.current
    if (!control || !surface) return
    let previous = ''
    const resize = () => {
      const { clientWidth: width, clientHeight: height } = surface
      const size = `${width}x${height}`
      if (width && height && size !== previous && send({ kind: 'resize', width, height })) previous = size
    }
    resize()
    const observer = new ResizeObserver(resize)
    observer.observe(surface)
    return () => observer.disconnect()
  }, [control, send, stage, target])
}

export function BrowserScreen({ control, target, image, imageHost, send, focusAddress, copySelection, description }: {
  control: boolean
  target?: number
  image: RefObject<HTMLCanvasElement | null>
  imageHost?: RefObject<HTMLDivElement | null>
  send: Send
  focusAddress: () => void
  copySelection: () => void
  description: string
}) {
  const stage = useRef<HTMLDivElement>(null)
  const keys = useRef<HTMLTextAreaElement>(null)
  const lastClick = useRef({ x: 0, y: 0, time: -Infinity, button: '', count: 0 })
  const currentFrame = useCallback(() => image.current ?? imageHost?.current?.querySelector('img') ?? null, [image, imageHost])
  useScreenSize(stage, control, send, target)

  useEffect(() => {
    const surface = stage.current
    if (!control || !surface) return
    const wheel = (event: WheelEvent) => {
      const point = framePoint(currentFrame(), event)
      if (!point) return
      event.preventDefault()
      const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16 : event.deltaMode === WheelEvent.DOM_DELTA_PAGE ? surface.clientHeight : 1
      send({
        kind: 'mouse', type: 'mouseWheel', ...point, button: 'none', buttons: event.buttons, modifiers: modifiers(event),
        deltaX: event.deltaX * unit, deltaY: event.deltaY * unit,
      })
    }
    surface.addEventListener('wheel', wheel, { passive: false })
    return () => surface.removeEventListener('wheel', wheel)
  }, [control, currentFrame, send])

  const pointer = (type: 'mousePressed' | 'mouseReleased' | 'mouseMoved', event: PointerEvent<HTMLDivElement>) => {
    if (!control || event.pointerType === 'touch') return
    const surface = event.currentTarget
    const captured = surface.hasPointerCapture(event.pointerId)
    const point = framePoint(currentFrame(), event, captured)
    if (!point) return
    const button = buttons[event.button] ?? 'none'
    if (type === 'mousePressed') {
      event.preventDefault()
      keys.current?.focus()
      surface.setPointerCapture(event.pointerId)
      const last = lastClick.current
      const repeat = last.button === button && event.timeStamp - last.time < 500 && Math.hypot(point.x - last.x, point.y - last.y) < 5
      lastClick.current = { ...point, time: event.timeStamp, button, count: repeat ? last.count + 1 : 1 }
    }
    send({
      kind: 'mouse', type, ...point, button, buttons: event.buttons, modifiers: modifiers(event),
      clickCount: type === 'mouseMoved' ? 0 : Math.min(lastClick.current.count, 3),
    })
  }

  const key = (down: boolean, event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (!control || event.nativeEvent.isComposing || event.key === 'Process') return
    if (event.key === 'F6') {
      event.preventDefault()
      if (down) focusAddress()
      return
    }
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'c') {
      event.preventDefault()
      if (down) copySelection()
      return
    }
    // Leave the host paste gesture available. Its text arrives through onPaste.
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'v') return
    event.preventDefault()
    const altGraph = event.getModifierState('AltGraph')
    const printable = Array.from(event.key).length === 1 && ((!event.ctrlKey && !event.metaKey && !event.altKey) || altGraph)
    const text = down && printable ? event.key : undefined
    send({
      kind: 'key', type: down ? (text ? 'keyDown' : 'rawKeyDown') : 'keyUp',
      key: event.key, code: event.code, text, modifiers: altGraph ? (modifiers(event) & ~3) : modifiers(event),
    })
  }

  // Bound each websocket message and keep Unicode code points together.
  const sendText = (text: string) => {
    for (const part of text.match(/.{1,4000}/gsu) ?? []) send({ kind: 'text', text: part })
  }

  return (
    <div
      ref={stage}
      className="relative flex min-h-0 min-w-0 flex-1 items-center justify-center overflow-hidden bg-muted/40 focus-within:ring-2 focus-within:ring-inset focus-within:ring-ring"
      onPointerDown={(event) => pointer('mousePressed', event)}
      onPointerUp={(event) => pointer('mouseReleased', event)}
      onPointerMove={(event) => pointer('mouseMoved', event)}
      onContextMenu={(event) => { if (control) event.preventDefault() }}
    >
      {imageHost ? <div ref={imageHost} aria-hidden="true" className="contents" />
        : <canvas data-browser-frame ref={image} width={0} height={0} aria-hidden="true" className={browserFrameClass} />}
      {control && (
        <textarea
          ref={keys}
          data-browser-input
          aria-label="Chromium page input"
          aria-describedby={description}
          autoComplete="off"
          spellCheck={false}
          className="pointer-events-none absolute left-1/2 top-1/2 h-px w-px resize-none overflow-hidden p-0 opacity-0"
          onKeyDown={(event) => key(true, event)}
          onKeyUp={(event) => key(false, event)}
          onCompositionEnd={(event) => {
            sendText(event.data)
            event.currentTarget.value = ''
          }}
          onPaste={(event) => {
            event.preventDefault()
            sendText(event.clipboardData.getData('text/plain'))
          }}
        />
      )}
    </div>
  )
}
