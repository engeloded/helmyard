import { useEffect, useId, useRef, useState } from 'react'
import { Plus, X } from 'lucide-react'
import type { FolderChoice } from '@/api/folderChoice'
import { FolderField } from '@/components/FolderField'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { Tip } from '@/components/ui/tip'
import { same } from '@/lib/config/configText'
import { cn } from '@/lib/utils'

interface Row {
  key: number
  text: string
}

interface Rows {
  /** The folders that these rows were made from or last gave. */
  of: string[]
  rows: Row[]
  next: number
}

/** What is written: a row that is empty is only on the page. */
const writtenOf = (rows: Row[]) => rows.map((row) => row.text.trim()).filter(Boolean)

/** The rows of folders that came from outside. Keys stay by place, so that a field is not made anew. */
function follow(folders: string[], { rows, next }: Rows): Rows {
  if (same(writtenOf(rows), folders)) return { of: folders, rows, next }
  const made = folders.map((text, i) => ({ key: rows[i]?.key ?? next++, text }))
  return { of: folders, rows: made, next }
}

/** Two ways to write one folder. */
const placeOf = (folder: string, home: string) => folder.trim().replace(/^~(?=\/|$)/, home || '~').replace(/(.)\/+$/, '$1')

interface FolderListProps {
  id?: string
  describedBy?: string
  folders: string[]
  /** Folders that are set elsewhere, and so are in the list already. */
  besides?: string[]
  choices: FolderChoice[] | null
  /** The project whose folders come first. */
  project?: string
  /** The name of a row's field, by its place. */
  rowLabel: (at: number) => string
  addLabel?: string
  /** A button that does not ask for attention. */
  quiet?: boolean
  onChange: (folders: string[]) => void
}

/** FolderList is several folders, each in a field of its own that can be removed, and a button that adds one. */
export function FolderList({ id, describedBy, folders, besides = [], choices, project, rowLabel, addLabel = 'Add a folder', quiet, onChange }: FolderListProps) {
  const own = useId()
  const base = id ?? own
  const rowId = (key: number) => `${base}row${key}`
  const [state, setState] = useState<Rows>(() => follow(folders, { of: [], rows: [], next: 0 }))
  if (!same(state.of, folders)) setState(follow(folders, state))
  const [added, setAdded] = useState<number | null>(null)
  const addRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (added !== null) document.getElementById(`${base}row${added}`)?.focus()
  }, [added, base])

  const put = (rows: Row[], next = state.next) => {
    const written = writtenOf(rows)
    setState({ of: written, rows, next })
    if (!same(written, state.of)) onChange(written)
  }
  const add = () => {
    const empty = state.rows.find((row) => !row.text)
    if (empty) return document.getElementById(rowId(empty.key))?.focus()
    put([...state.rows, { key: state.next, text: '' }], state.next + 1)
    setAdded(state.next)
  }

  const home = choices?.find((one) => one.home)?.path ?? ''
  const seen = new Set(besides.filter(Boolean).map((folder) => placeOf(folder, home)))
  return (
    <div id={id} role="group" aria-describedby={describedBy} className="min-w-0 space-y-1.5">
      {state.rows.map((row, i) => {
        const place = placeOf(row.text, home)
        const isTwice = place !== '' && seen.has(place)
        seen.add(place)
        const remove = `Remove ${row.text.trim() || rowLabel(i)}`
        return (
          <div key={row.key} className="space-y-1">
            <div className="flex items-start gap-2">
              <FolderField
                id={rowId(row.key)}
                aria-label={rowLabel(i)}
                aria-describedby={describedBy}
                className={cn(inputClass, 'font-mono md:text-[13px]')}
                placeholder="~/code/project"
                value={row.text}
                choices={choices}
                project={project}
                onPick={(text) => put(state.rows.map((one) => (one.key === row.key ? { ...one, text } : one)))}
              />
              <Tip label={remove}>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-9 w-9 shrink-0 p-0"
                  aria-label={remove}
                  onClick={() => {
                    put(state.rows.filter((one) => one.key !== row.key))
                    addRef.current?.focus()
                  }}
                >
                  <X aria-hidden="true" className="h-4 w-4" />
                </Button>
              </Tip>
            </div>
            {isTwice && (
              <p role="status" className="text-xs text-warning-foreground">
                This is in the list already.
              </p>
            )}
          </div>
        )
      })}
      <Button ref={addRef} type="button" variant={quiet ? 'ghost' : 'outline'} size="sm" className={cn('gap-1', quiet && 'text-muted-foreground')} onClick={add}>
        <Plus aria-hidden="true" className="h-4 w-4" />
        {addLabel}
      </Button>
    </div>
  )
}
