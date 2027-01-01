// A button of the phone's input. A tap acts on its click: what it changes then cannot put another
// button under the finger before the click has come. A second finger, while one holds Ctrl, gets no
// click, so it acts on the pointer. The focus, and with it the keyboard, stays where it is.

import { useEffect, useRef, type ButtonHTMLAttributes, type PointerEvent } from 'react'

const REPEAT_AFTER_MS = 400
const REPEAT_EVERY_MS = 80
const VIBRATION_MS = 10

const vibrate = () => navigator.vibrate?.(VIBRATION_MS)

interface PhoneKeyProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick'> {
  onPress?: () => void
  /** When the finger goes down, and again while it stays. */
  repeats?: boolean
  /** For a modifier: the click of a tap, after the finger is up. */
  onTapped?: () => void
  /** For a modifier: the finger goes down, up again, or is taken away. */
  onDown?: () => void
  onUp?: () => void
  onCancel?: () => void
}

export function PhoneKey({ onPress, repeats, onTapped, onDown, onUp, onCancel, children, ...rest }: PhoneKeyProps) {
  const timer = useRef<number | undefined>(undefined)
  const act = useRef(onPress)
  act.current = onPress

  const stop = () => {
    window.clearTimeout(timer.current)
    window.clearInterval(timer.current)
    timer.current = undefined
  }
  useEffect(() => {
    document.addEventListener('visibilitychange', stop)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', stop)
    }
  }, [])

  const fire = () => {
    vibrate()
    act.current?.()
  }

  const down = (event: PointerEvent) => {
    if (event.button !== 0) return
    onDown?.()
    if (onDown) vibrate()
    if (!repeats) return
    stop()
    fire()
    timer.current = window.setTimeout(() => {
      timer.current = window.setInterval(() => act.current?.(), REPEAT_EVERY_MS)
    }, REPEAT_AFTER_MS)
  }

  return (
    <button
      type="button"
      {...rest}
      onPointerDown={down}
      onPointerUp={(event) => {
        if (event.button !== 0) return
        stop()
        if (onUp) onUp()
        else if (!repeats && event.isPrimary === false) fire()
      }}
      onPointerCancel={() => {
        stop()
        onCancel?.()
      }}
      onPointerLeave={stop}
      onMouseDown={(event) => event.preventDefault()}
      onContextMenu={(event) => event.preventDefault()}
      onClick={(event) => {
        // From a keyboard or an assistive technology there is a click alone.
        const isAlone = event.detail === 0
        if (onDown) {
          if (isAlone) {
            onDown()
            onUp?.()
          }
          onTapped?.()
        } else if (isAlone || !repeats) fire()
      }}
    >
      {children}
    </button>
  )
}
