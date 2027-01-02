import { useId, useRef, useState, type KeyboardEvent } from 'react'

/** The keys that change a closed list. */
const STEPS = ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown']

/** A list that writes what is chosen in it. With the pointer that is done at once. On a closed list an arrow key or a
 *  letter chooses at once too, which is no decision yet: Enter or leaving the list writes it, Escape leaves it. */
export function useChoice<T>(busy: boolean, write: (choice: T) => Promise<unknown>) {
  /** What was chosen and is not written yet, or is on its way. */
  const [picked, setPicked] = useState<T | null>(null)
  const byKeys = useRef(false)
  const hintId = useId()
  const send = (choice: T) => {
    setPicked(choice)
    void write(choice).then(() => setPicked(null))
  }
  const isWaiting = picked !== null && !busy
  return {
    picked,
    /** `null` takes back what was chosen. */
    choose: (choice: T | null) => {
      if (busy) return
      if (choice === null || byKeys.current) setPicked(choice)
      else send(choice)
    },
    select: {
      'aria-disabled': busy,
      'aria-describedby': isWaiting ? hintId : undefined,
      onPointerDown: () => void (byKeys.current = false),
      onBlur: () => isWaiting && send(picked),
      onKeyDown: (event: KeyboardEvent) => {
        if (isWaiting && (event.key === 'Enter' || event.key === 'Escape')) {
          event.preventDefault()
          if (event.key === 'Enter') send(picked)
          else setPicked(null)
          return
        }
        byKeys.current = !event.altKey && !event.ctrlKey && !event.metaKey && (STEPS.includes(event.key) || (event.key.length === 1 && event.key !== ' '))
      },
    },
    // It is there before it says something, or a screen reader would not say it.
    hint: (
      <p id={hintId} aria-live="polite" className={isWaiting ? 'text-xs text-muted-foreground' : 'sr-only'}>
        {isWaiting ? 'Press Enter to save, or Escape to leave it.' : ''}
      </p>
    ),
  }
}
