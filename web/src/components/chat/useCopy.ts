import { useEffect, useRef, useState } from 'react'
import { writeClipboardLater, writeClipboardText } from '@/lib/clipboard'
import { errorMessage } from '@/lib/errorMessage'

const COPIED_MS = 1500
/** A reason takes longer to read. */
const PROBLEM_MS = 4000

/** What became of a copy, in words for its button. */
export interface Copying {
  is: '' | 'loading' | 'copied' | 'loaded' | 'failed'
  says: string
}
const IDLE: Copying = { is: '', says: '' }
const COPIED: Copying = { is: 'copied', says: 'Copied' }
const REFUSED: Copying = { is: 'failed', says: 'Could not copy' }

/** useCopy copies a text, or one that has to be loaded first. */
export function useCopy() {
  const [copying, setCopying] = useState<Copying>(IDLE)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const loaded = useRef<string>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const show = (next: Copying) => {
    clearTimeout(timer.current)
    setCopying(next)
    if (next.is === 'copied' || next.is === 'failed') timer.current = setTimeout(() => setCopying(IDLE), next.is === 'copied' ? COPIED_MS : PROBLEM_MS)
  }

  const copy = async (text: string | (() => Promise<string>)) => {
    if (copying.is === 'loading') return
    const here = typeof text === 'string' ? text : loaded.current
    loaded.current = undefined
    if (here !== undefined) return show((await writeClipboardText(here)) ? COPIED : REFUSED)
    const coming = (text as () => Promise<string>)()
    show({ is: 'loading', says: 'Copying…' })
    if (await writeClipboardLater(coming)) return show(COPIED)
    try {
      loaded.current = await coming
      // The browser takes a text only in a tap, and that one is over.
      show({ is: 'loaded', says: 'Copy now' })
    } catch (error) {
      show({ is: 'failed', says: errorMessage(error) })
    }
  }
  return { copying, copy }
}
