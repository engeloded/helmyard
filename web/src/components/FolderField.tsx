import { useEffect, useId, useRef, useState, type InputHTMLAttributes, type KeyboardEvent } from 'react'
import { ChevronDown, FolderOpen } from 'lucide-react'
import { getFolders } from '@/api/client'
import type { FolderChoice } from '@/api/folderChoice'
import type { Folders } from '@/api/types'
import { BrowseFolder } from '@/components/FolderPicker'
import { inputClass } from '@/components/settings/inputClass'
import { Badge } from '@/components/ui/badge'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Tip } from '@/components/ui/tip'
import { folderRow, folderSections, isPath, tellApart, type FolderRow, type FolderSection } from '@/lib/folderRows'
import { formatRelative } from '@/lib/relativeTime'
import { useCoarsePointer } from '@/lib/useCoarsePointer'
import { cn } from '@/lib/utils'

type FolderFieldProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'value' | 'onChange'> & {
  value: string
  choices: FolderChoice[] | null
  /** The server whose folders these are, '' or none for this one. */
  server?: string
  /** The project whose folders come first. */
  project?: string | null
  /** Lists only the folders of `project`. The others still say what a typed path is. */
  onlyProject?: boolean
  /** On a phone browsing is only in the list, which leaves the field more room. */
  noBrowseOnPhone?: boolean
  /** Says under the field which project the folder is of. */
  showProject?: boolean
  /** typed says that the user may be in the middle of a path. */
  onPick: (folder: string, typed?: boolean) => void
}

const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

/** What the typed path asks for: the folder to list, and the start of the names that are wanted. */
function completionOf(typed: string | null) {
  if (typed === null || !isPath(typed)) return null
  const text = typed === '~' ? '~/' : typed
  const cut = text.lastIndexOf('/') + 1
  return { dir: text.slice(0, cut), part: text.slice(cut) }
}

const TYPING_PAUSE_MS = 120

/** How well a name fits what was typed, which it starts with in some case. */
const fitOf = (name: string, part: string) => (name === part ? 3 : name.startsWith(part) ? 2 : name.length === part.length ? 1 : 0)

/** The folders inside the one that is being typed. */
function useCompletion(typed: string | null, server = '') {
  const asked = completionOf(typed)
  const dir = asked?.dir
  const hidden = asked?.part.startsWith('.') ?? false
  const key = `${server} ${hidden} ${dir}`
  const part = asked?.part ?? ''
  const [answer, setAnswer] = useState<{ of: string; part: string; data?: Folders } | null>(null)
  // Once the list is closed folders can come and go.
  if (typed === null && answer) setAnswer(null)
  // A whole list also has the folders for more letters.
  const known = answer?.of === key && (answer.part === part || (answer.data && !answer.data.truncated && part.startsWith(answer.part))) ? answer : null
  const wanted = dir !== undefined && !known
  useEffect(() => {
    if (!wanted) return
    const gone = new AbortController()
    const timer = setTimeout(() => {
      getFolders(dir!, hidden, server, part, gone.signal).then(
        (data) => !gone.signal.aborted && setAnswer({ of: key, part, data }),
        () => !gone.signal.aborted && setAnswer({ of: key, part }),
      )
    }, TYPING_PAUSE_MS)
    return () => {
      clearTimeout(timer)
      gone.abort()
    }
  }, [wanted, key, dir, hidden, server, part])
  if (!asked) return null
  const data = known?.data
  const names = (data?.folders.map((f) => f.name).filter((name) => name.toLowerCase().startsWith(part.toLowerCase())) ?? []).sort((a, b) => fitOf(b, part) - fitOf(a, part))
  return { ...asked, base: data?.path ?? '', names, loading: !known, cut: data?.truncated }
}

const inside = (base: string, name: string) => `${base === '/' ? '' : base}/${name}`

/** A folder: one field and one list, of the known folders, or of the real ones under a typed path. Any path can be typed,
 *  and the folders of the machine can be browsed. On a phone the list fills the screen. */
export function FolderField({ value, choices, server, project = null, onlyProject, noBrowseOnPhone, showProject, onPick, className, ...input }: FolderFieldProps) {
  const id = useId()
  const listId = `${id}list`
  const phone = useCoarsePointer()
  const [open, setOpen] = useState(false)
  /** What was typed since the list opened, null for nothing. */
  const [typed, setTyped] = useState<string | null>(null)
  const [moved, setMoved] = useState<number | null>(null)
  /** Where the browse dialog starts, null while it is closed. */
  const [browsing, setBrowsing] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const completion = useCompletion(open ? typed : null, server)
  const home = choices?.find((one) => one.home)?.path ?? ''
  const words = typed !== null && !completion ? typed : ''
  let sections: FolderSection[] = []
  if (completion) {
    const { base, names } = completion
    const rows = names.map((name) => {
      const path = inside(base, name)
      return folderRow(path, home, choices?.find((one) => one.path === path && !one.bare && !one.home))
    })
    sections = tellApart([{ title: '', rows }], home)
    if (phone) sections.unshift({ title: '', rows: [{ path: typed!, name: `Use ${typed}`, where: '' }] })
  } else if (open) {
    sections = folderSections(choices ?? [], project, words, onlyProject)
  }
  const rows = sections.flatMap((section) => section.rows)
  /** The row after the last folder: the browse dialog. */
  const browseAt = rows.length

  const usual = () => {
    // On a phone the first row is the typed path itself.
    if (completion) return phone || (completion.part && rows.length) ? 0 : -1
    // Before anything is typed none is marked: the list opens at its top, and Enter keeps the folder.
    return words && rows.length ? 0 : -1
  }
  const active = open ? Math.min(moved ?? usual(), browseAt) : -1
  const optionId = (at: number) => `${id}option${at}`

  useEffect(() => {
    if (active >= 0) document.getElementById(`${id}option${active}`)?.scrollIntoView?.({ block: 'nearest' })
  }, [active, id])
  // Near the foot of a dialog the list would be below what is seen.
  const popupRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (open) popupRef.current?.scrollIntoView?.({ block: 'nearest' })
  }, [open])

  const show = () => {
    setOpen(true)
    setMoved(null)
  }
  const close = () => {
    setOpen(false)
    setTyped(null)
    setMoved(null)
  }
  // Escape closes the list and not the dialog around it, which listens at the document: before that.
  useEffect(() => {
    if (!open || phone) return
    const onEscape = (event: globalThis.KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.stopPropagation()
      // It ends the composing of a word only.
      if (event.isComposing) return
      event.preventDefault()
      close()
    }
    window.addEventListener('keydown', onEscape, true)
    return () => window.removeEventListener('keydown', onEscape, true)
  }, [open, phone])

  const type = (raw: string) => {
    // What is pasted can start with a space or a new line.
    const text = raw.trimStart()
    const before = typed
    setTyped(text)
    setMoved(null)
    setOpen(true)
    // A word only searches, so the folder stays, also when it is deleted again. On a phone a path is taken with its row.
    if (!phone && (isPath(text) || (text === '' && (before === null || isPath(before))))) onPick(text, true)
  }
  const choose = (at: number) => {
    // A name that is typed in part is no folder to start in.
    if (at === browseAt) setBrowsing(completion ? (completion.names.includes(completion.part) ? typed : completion.dir) : value)
    else onPick(rows[at].path)
    close()
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    if (!open) {
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp' && !(phone && event.key === 'Enter')) return
      show()
    } else if (event.key === 'ArrowDown') setMoved(active >= browseAt ? 0 : active + 1)
    else if (event.key === 'ArrowUp') setMoved(active <= 0 ? browseAt : active - 1)
    else if (event.key === 'Enter') {
      if (active >= 0) choose(active)
      else close()
    } else if (event.key === 'Tab') {
      if (phone) return
      if (!completion || event.shiftKey || active < 0 || active === browseAt) return close()
      // An older server starts nothing in a folder under ~.
      const older = choices?.some((one) => one.bare)
      type(`${older ? inside(completion.base, completion.names[active]) : completion.dir + completion.names[active]}/`)
    } else return
    event.preventDefault()
  }

  const full = value.replace(/^~(?=\/|$)/, home || '~').replace(/(.)\/+$/, '$1')
  const ofProject = showProject ? choices?.find((one) => one.path === full)?.project : undefined
  const nothing = !words && !completion && choices !== null && !choices.some((one) => one.bare || !one.home)

  const list = (
    <div
      id={listId}
      role="listbox"
      aria-label="Known places"
      aria-busy={completion?.loading || choices === null}
      // The field keeps the focus.
      onMouseDown={(event) => event.preventDefault()}
      className={cn('overflow-y-auto overscroll-contain p-1', phone ? 'min-h-0 flex-1' : 'max-h-64')}
    >
      {choices === null && !completion && <p className="px-3 py-2 text-sm text-muted-foreground">Reading folders…</p>}
      {nothing && <p className="px-3 py-2 text-sm text-muted-foreground">No folders used yet. Type a path or browse.</p>}
      {rows.length === 0 && (words || (completion && !completion.loading && !completion.cut)) && <p className="px-3 py-2 text-sm text-muted-foreground">No folder matches.</p>}
      {sections.map((section, s) => {
        const before = sections.slice(0, s).reduce((sum, one) => sum + one.rows.length, 0)
        return (
          <div key={s} role="group" aria-label={section.title || undefined}>
            {section.title && (
              <p aria-hidden="true" className="px-3 pb-0.5 pt-2 text-xs text-muted-foreground">
                {section.title}
              </p>
            )}
            {section.rows.map((row, i) => (
              <Option key={row.path} id={optionId(before + i)} row={row} active={active === before + i} onPoint={() => setMoved(before + i)} onChoose={() => choose(before + i)} />
            ))}
          </div>
        )
      })}
      {completion?.cut && <p className="px-3 py-2 text-sm text-muted-foreground">Not all folders are listed. Type more of the name.</p>}
      <div
        id={optionId(browseAt)}
        role="option"
        aria-selected={active === browseAt}
        onMouseMove={() => setMoved(browseAt)}
        onClick={() => choose(browseAt)}
        className={cn('min-tap-44 flex cursor-pointer items-center gap-2 rounded-md px-3 py-2 text-sm', active === browseAt && 'bg-accent')}
      >
        <FolderOpen aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
        Browse folders…
      </div>
    </div>
  )

  return (
    <div className="min-w-0 flex-1 space-y-1">
      <div className="flex gap-2">
        <div
          className="relative min-w-0 flex-1"
          onBlur={(event) => {
            if (!phone && !event.currentTarget.contains(event.relatedTarget)) close()
          }}
        >
          <input
            {...input}
            ref={inputRef}
            className={cn(className, 'w-full pr-11')}
            // A typed path is the value already: only a word is the field's own.
            value={phone || typed === null || isPath(typed) ? value : typed}
            // A tap on a phone opens the list and not the keyboard, which is for the search in there.
            inputMode={phone ? 'none' : undefined}
            role="combobox"
            aria-expanded={open}
            aria-controls={open ? listId : undefined}
            aria-activedescendant={!phone && active >= 0 ? optionId(active) : undefined}
            aria-autocomplete="list"
            aria-haspopup={phone ? 'dialog' : 'listbox'}
            onChange={(e) => (phone ? onPick(e.target.value.trimStart(), true) : type(e.target.value))}
            onClick={(event) => {
              if (open) return
              show()
              if (!phone) event.currentTarget.select()
            }}
            onKeyDown={onKeyDown}
            {...plain}
          />
          <Tip label="Show the list">
            <button
              type="button"
              tabIndex={-1}
              aria-label="Show the list"
              className="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground"
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                if (open) return close()
                if (!phone) inputRef.current?.focus()
                show()
              }}
            >
              <ChevronDown aria-hidden="true" className="h-4 w-4" />
            </button>
          </Tip>
          {open && !phone && <div ref={popupRef} className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-border bg-card shadow-lg">{list}</div>}
        </div>
        <BrowseFolder noButton={phone && noBrowseOnPhone} value={browsing ?? value} server={server} onPick={(folder) => onPick(folder)} open={browsing !== null} onOpenChange={(next) => setBrowsing(next ? value : null)} />
      </div>
      {ofProject && <p className="break-words text-xs text-muted-foreground">Project: {ofProject}</p>}
      {phone && (
        <Dialog open={open} onOpenChange={(next) => !next && close()}>
          <DialogContent
            className="flex h-[92vh] flex-col gap-3"
            // No keyboard until the search is tapped.
            onOpenAutoFocus={(event) => {
              event.preventDefault()
              ;(event.currentTarget as HTMLElement).focus()
            }}
          >
            <DialogHeader>
              <DialogTitle>Folders</DialogTitle>
              <DialogDescription className="break-all font-mono text-xs">{value || 'None chosen'}</DialogDescription>
            </DialogHeader>
            <input
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={active >= 0 ? optionId(active) : undefined}
              aria-autocomplete="list"
              aria-label="Search folders"
              placeholder="Search, or type a path"
              className={inputClass}
              value={typed ?? ''}
              onChange={(e) => type(e.target.value)}
              onKeyDown={onKeyDown}
              {...plain}
            />
            {list}
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}

function Option({ id, row, active, onPoint, onChoose }: { id: string; row: FolderRow; active: boolean; onPoint: () => void; onChoose: () => void }) {
  const choice = row.choice
  return (
    <div
      id={id}
      role="option"
      aria-selected={active}
      title={row.path}
      onMouseMove={onPoint}
      onClick={onChoose}
      className={cn('min-tap-44 cursor-pointer rounded-md px-3 py-1.5', active && 'bg-accent')}
    >
      <div className="flex items-center gap-2 text-sm">
        <span className={cn('min-w-0', choice?.bare ? 'break-all font-mono text-xs' : 'truncate')}>{row.name}</span>
        {choice?.worktree && <Badge variant="muted">worktree</Badge>}
        <span className="ml-auto shrink-0 text-xs text-muted-foreground">{choice?.unanswered ? 'not answering' : choice?.last_used && formatRelative(choice.last_used)}</span>
      </div>
      {row.where && <div className={cn('font-mono text-xs text-muted-foreground', row.full ? 'break-all' : 'truncate')}>{row.where}</div>}
    </div>
  )
}
