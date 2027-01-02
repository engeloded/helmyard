import { useEffect, useRef, useState } from 'react'
import { chordOf, heldOf } from '@/lib/keys/chord'
import { pauseShortcuts } from '@/lib/keys/hear'
import { isMac } from '@/lib/platform'

interface Recorder {
  onChord: (chord: string) => void
  onCancel: () => void
}

/** Takes the keys that the user presses while `isOn`, also those that are shortcuts of the app, and says
 *  which modifiers are held. Escape alone ends it. */
export function useRecorder(isOn: boolean, recorder: Recorder): string[] {
  const [held, setHeld] = useState<string[]>([])
  const latest = useRef(recorder)
  latest.current = recorder
  useEffect(() => {
    if (!isOn) return
    const mac = isMac()
    const resume = pauseShortcuts()
    const onKey = (event: KeyboardEvent) => {
      const isPlain = !event.metaKey && !event.ctrlKey && !event.altKey
      // Tab goes on to the buttons, and these two press one, as everywhere.
      if (isPlain && event.key === 'Tab') return
      if (isPlain && (event.key === 'Enter' || event.key === ' ') && event.target instanceof Element && event.target.closest('button')) return
      event.preventDefault()
      event.stopImmediatePropagation()
      setHeld(heldOf(event, mac))
      if (event.type !== 'keydown' || event.repeat) return
      if (event.key === 'Escape') return latest.current.onCancel()
      const chord = chordOf(event, mac)
      if (chord) latest.current.onChord(chord)
    }
    window.addEventListener('keydown', onKey, true)
    window.addEventListener('keyup', onKey, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      window.removeEventListener('keyup', onKey, true)
      setHeld([])
      resume()
    }
  }, [isOn])
  return held
}
