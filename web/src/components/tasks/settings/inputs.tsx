import { useEffect, useState } from 'react'
import { inputClass } from '@/components/settings/inputClass'
import type { Json } from '@/lib/tasks/boardSettings'
import { joinCommand, splitCommand } from '@/lib/commandLine'
import { cn } from '@/lib/utils'

export const plainInput = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

export interface InputProps {
  id: string
  value: Json | undefined
  onSet: (next: Json | undefined) => void
  'aria-describedby'?: string
  'aria-invalid'?: boolean
}

const same = (one: Json | undefined, other: Json | undefined) => JSON.stringify(one) === JSON.stringify(other)
const mono = cn(inputClass, 'font-mono md:text-[13px]')
const linesOf = (text: string) => text.split('\n').map((line) => line.trim()).filter(Boolean)

/** A list with one on each line. What is typed stays as it is while it says the same. */
export function LinesInput({ value, onSet, ...props }: InputProps) {
  const items = Array.isArray(value) ? value.map(String) : []
  const [draft, setDraft] = useState<string | null>(null)
  const text = draft !== null && same(linesOf(draft), items) ? draft : items.join('\n')
  return (
    <textarea
      className={mono}
      rows={Math.max(2, text.split('\n').length)}
      wrap="off"
      value={text}
      onChange={(event) => {
        setDraft(event.target.value)
        const next = linesOf(event.target.value)
        if (!same(next, items)) onSet(next.length > 0 ? next : undefined)
      }}
      {...plainInput}
      {...props}
    />
  )
}

/** A program with its arguments, as one line. Nothing is changed while a quote is open. */
export function CommandInput({ value, onSet, onBroken, ...props }: InputProps & { onBroken: (text: string | null) => void }) {
  const words = Array.isArray(value) ? value.map(String) : []
  const [draft, setDraft] = useState<string | null>(null)
  const typed = draft === null ? null : splitCommand(draft)
  const isBroken = typed?.open === true
  // A text field would make another line break of it.
  const hasReturn = words.some((word) => word.includes('\r'))
  const text = draft !== null && (isBroken || same(typed?.words, words)) ? draft : joinCommand(words)
  useEffect(() => () => onBroken(null), []) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="space-y-1">
      <textarea
        className={mono}
        rows={Math.max(2, text.split('\n').length)}
        value={text}
        readOnly={hasReturn}
        onChange={(event) => {
          const next = splitCommand(event.target.value)
          setDraft(event.target.value)
          onBroken(next.open ? event.target.value : null)
          if (!next.open && !same(next.words, words)) onSet(next.words.length > 0 ? next.words : undefined)
        }}
        {...plainInput}
        {...props}
        aria-invalid={isBroken || props['aria-invalid']}
      />
      {hasReturn && <p className="text-xs text-muted-foreground">An argument has a Windows line break, so change the command in the text below.</p>}
      {isBroken && <p className="text-sm text-destructive-text">A quote is not closed yet.</p>}
    </div>
  )
}

const shown = (value: Json | undefined) => (value === undefined ? '' : JSON.stringify(value, null, 2))

/** What the text says: nothing, a value, or null for no JSON. */
function parsed(text: string): { value: Json | undefined } | null {
  if (!text.trim()) return { value: undefined }
  try {
    return { value: JSON.parse(text) as Json }
  } catch {
    return null
  }
}

/** A part of the settings as JSON. Nothing is changed while it cannot be read, and `onBroken` hears of it. */
export function JsonInput({ value, onSet, onBroken, ...props }: InputProps & { onBroken: (text: string | null) => void }) {
  const [draft, setDraft] = useState<string | null>(null)
  const typed = draft === null ? null : parsed(draft)
  const isBroken = draft !== null && typed === null
  const text = draft !== null && (isBroken || same(typed?.value, value)) ? draft : shown(value)
  // With the page it goes, and then nothing of it is broken any more.
  useEffect(() => () => onBroken(null), []) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="space-y-1">
      <textarea
        className={mono}
        rows={Math.max(3, text.split('\n').length)}
        wrap="off"
        value={text}
        onChange={(event) => {
          const next = parsed(event.target.value)
          setDraft(event.target.value)
          onBroken(next === null ? event.target.value : null)
          if (next && !same(next.value, value)) onSet(next.value)
        }}
        {...plainInput}
        {...props}
        aria-invalid={isBroken || props['aria-invalid']}
      />
      {isBroken && <p className="text-sm text-destructive-text">This is not valid JSON yet.</p>}
    </div>
  )
}
