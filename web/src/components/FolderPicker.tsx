import { useEffect, useRef, useState, type InputHTMLAttributes, type KeyboardEvent } from 'react'
import { ArrowUp, ChevronDown, Folder, FolderGit2, FolderOpen } from 'lucide-react'
import { getFolders, getPlaces } from '@/api/client'
import type { Folders } from '@/api/types'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { errorMessage } from '@/lib/errorMessage'
import { folderName } from '@/lib/folderName'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'
import { Tip } from '@/components/ui/tip'

const isPath = (text: string) => text.startsWith('/') || text === '~' || text.startsWith('~/')
const parentOf = (path: string) => path.replace(/\/+[^/]*\/*$/, '') || '/'
const join = (path: string, name: string) => `${path === '/' ? '' : path}/${name}`
const chip = 'min-tap-44 rounded-md px-1.5 py-1 font-mono text-xs hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

type FolderFieldProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> & {
  value: string
  choices: string[] | null
  /** The server whose folders these are, '' or none for this one. */
  server?: string
  onPick: (folder: string) => void
}

/** A folder to type, to take from the known ones, or to browse to. The list is the platform's own,
 *  so it always shows all of them, also on a phone and by keyboard. */
export function FolderField({ value, choices, server, onPick, className, ...input }: FolderFieldProps) {
  return (
    <div className="flex min-w-0 flex-1 gap-2">
      <div className="relative min-w-0 flex-1">
        <input
          {...input}
          className={cn(className, 'w-full', choices?.length && 'pr-11')}
          value={value}
          onChange={(e) => onPick(e.target.value)}
          spellCheck={false}
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete="off"
        />
        {Boolean(choices?.length) && (
          <span className="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-r-lg text-muted-foreground focus-within:ring-2 focus-within:ring-ring">
            <ChevronDown aria-hidden="true" className="h-4 w-4" />
            {/* Nothing stays chosen, so that the folder in the input can be taken again after typing. */}
            <select aria-label="Known places" className="absolute inset-0 w-full cursor-pointer text-base opacity-0" value="" onChange={(e) => onPick(e.target.value)}>
              <option value="" disabled hidden />
              {choices!.map((folder) => (
                <option key={folder} value={folder} className="bg-background text-foreground">
                  {folder}
                </option>
              ))}
            </select>
          </span>
        )}
      </div>
      <BrowseFolder value={value} server={server} onPick={onPick} />
    </div>
  )
}

/** The button beside a folder's input, and the picker that it opens. The input stays for typing. */
export function BrowseFolder({ value, server = '', onPick }: { value: string; server?: string; onPick: (folder: string) => void }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Tip label="Browse folders">
        <Button type="button" variant="outline" className="min-tap-44 shrink-0 gap-1.5" aria-haspopup="dialog" onClick={() => setOpen(true)}>
          <FolderOpen aria-hidden="true" className="h-4 w-4" />
          <span className="sr-only sm:not-sr-only">Browse</span>
        </Button>
      </Tip>
      {open && (
        <FolderPicker
          server={server}
          start={isPath(value.trim()) ? value.trim() : ''}
          onClose={() => setOpen(false)}
          onPick={(folder) => {
            onPick(folder)
            setOpen(false)
          }}
        />
      )}
    </>
  )
}

/** Walks the folders of the machine. It has no form of its own: it may stand inside another one. */
function FolderPicker({ server, start, onPick, onClose }: { server: string; start: string; onPick: (folder: string) => void; onClose: () => void }) {
  const [path, setPath] = useState(start)
  const [hidden, setHidden] = useState(false)
  const [filter, setFilter] = useState('')
  const [answer, setAnswer] = useState<{ of: string; data?: Folders; error?: string } | null>(null)
  const [places, setPlaces] = useState<string[]>([])
  const filterRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const touch = useCoarsePointer()
  const asked = `${hidden} ${path}`

  useEffect(() => {
    let left = false
    getFolders(path, hidden, server).then(
      (data) => !left && setAnswer({ of: asked, data }),
      (failure: unknown) => !left && setAnswer({ of: asked, error: errorMessage(failure) }),
    )
    return () => {
      left = true
    }
  }, [asked, path, hidden, server])

  useEffect(() => {
    let left = false
    getPlaces(server).then(
      (folders) => !left && setPlaces(folders),
      () => {}, // only shortcuts
    )
    return () => {
      left = true
    }
  }, [server])

  const loading = answer?.of !== asked
  const data = loading ? undefined : answer.data
  const shown = data?.path ?? path
  const parts = shown.startsWith('/') ? shown.split('/').filter(Boolean) : []
  const matches = data?.folders.filter((f) => f.name.toLowerCase().includes(filter.toLowerCase())) ?? []

  const go = (next: string) => {
    setPath(next)
    setFilter('')
    // The row that had the focus goes away. On a phone the filter would bring up the keyboard.
    if (!touch) filterRef.current?.focus()
  }
  const rows = () => [...(listRef.current?.querySelectorAll('button') ?? [])]

  const onFilterKey = (event: KeyboardEvent) => {
    if (event.key === 'ArrowDown') rows()[0]?.focus()
    else if (event.key === 'Backspace' && filter === '' && shown) go(parentOf(shown))
    else if (event.key === 'Enter' && isPath(filter)) go(filter)
    else if (event.key === 'Enter' && filter && matches[0]) go(join(shown, matches[0].name))
    else if (event.key !== 'Enter') return
    event.preventDefault()
  }
  const onListKey = (event: KeyboardEvent) => {
    const all = rows()
    const at = all.indexOf(event.target as HTMLButtonElement)
    if (event.key === 'ArrowDown') all[at + 1]?.focus()
    else if (event.key === 'ArrowUp') (all[at - 1] ?? filterRef.current)?.focus()
    else return
    event.preventDefault()
  }

  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        className="gap-3"
        onOpenAutoFocus={(event) => {
          event.preventDefault()
          const content = event.currentTarget as HTMLElement
          if (touch) content.focus()
          else filterRef.current?.focus()
        }}
      >
        <DialogHeader>
          <DialogTitle>Choose a folder</DialogTitle>
          <DialogDescription className="break-all font-mono text-xs">{shown || 'The usual folder'}</DialogDescription>
        </DialogHeader>
        <nav aria-label="Path" className="flex flex-wrap items-center">
          <Button type="button" variant="outline" size="sm" className="min-tap-44 mr-1 gap-1" disabled={shown === '/' || !shown} onClick={() => go(parentOf(shown))}>
            <ArrowUp aria-hidden="true" className="h-4 w-4" />
            Up
          </Button>
          <Tip label="The root folder">
            <button type="button" className={chip} onClick={() => go('/')}>
              /
            </button>
          </Tip>
          {parts.map((part, i) => (
            <button key={i} type="button" className={chip} onClick={() => go(`/${parts.slice(0, i + 1).join('/')}`)}>
              {part}
              {i < parts.length - 1 && ' /'}
            </button>
          ))}
        </nav>
        <div role="group" aria-label="Places" className="flex max-h-24 flex-wrap gap-1 overflow-y-auto">
          <button type="button" className={`${chip} border border-input`} onClick={() => go('~')}>
            Home
          </button>
          {places.map((place) => (
            <button key={place} type="button" className={`${chip} border border-input`} title={place} onClick={() => go(place)}>
              {folderName(place)}
            </button>
          ))}
        </div>
        <input
          ref={filterRef}
          className={inputClass}
          aria-label="Filter folders"
          placeholder="Filter, or type a path and press Enter"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          onKeyDown={onFilterKey}
          spellCheck={false}
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete="off"
        />
        <ul ref={listRef} aria-label="Folders" aria-busy={loading} className="h-[32vh] overflow-y-auto rounded-lg border border-input" onKeyDown={onListKey}>
          {matches.map((f) => (
            <li key={f.name}>
              <button
                type="button"
                className="min-tap-44 flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-accent focus-visible:bg-accent focus-visible:outline-none"
                onClick={() => go(join(shown, f.name))}
              >
                {f.git ? <FolderGit2 aria-hidden="true" className="h-4 w-4 shrink-0 text-primary" /> : <Folder aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />}
                <span className="min-w-0 break-all">{f.name}</span>
                {f.git && <span className="ml-auto text-xs text-muted-foreground">git</span>}
              </button>
            </li>
          ))}
          {data && matches.length === 0 && <li className="px-3 py-2 text-sm text-muted-foreground">{filter ? 'No folder has this in its name.' : 'No folders in here.'}</li>}
        </ul>
        {data?.truncated && <p className="text-xs text-muted-foreground">Only the first {data.folders.length} are listed. Type the path of another one.</p>}
        {!loading && answer.error && (
          <p role="alert" className="text-sm text-destructive-text">
            {answer.error}
          </p>
        )}
        <label className="min-tap-44 flex items-center gap-2 text-sm">
          <input type="checkbox" checked={hidden} onChange={(e) => setHidden(e.target.checked)} />
          Show hidden folders
        </label>
        <DialogFooter>
          <Button type="button" variant="outline" className="min-tap-44" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" className="min-tap-44" disabled={!data} onClick={() => data && onPick(data.path)}>
            Use this folder
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
