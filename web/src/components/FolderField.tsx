import { useEffect, useId, useRef, useState, type InputHTMLAttributes, type KeyboardEvent } from 'react'
import { ChevronDown, FolderOpen } from 'lucide-react'
import { getFolders } from '@/api/client'
import type { FolderChoice } from '@/api/folderChoice'
import type { Folders } from '@/api/types'
import { BrowseFolder } from '@/components/FolderPicker'
import { inputClass } from '@/components/settings/inputClass'
import { Badge } from '@/components/ui/badge'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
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
  /** Says under the field which project the folder is of. */
  showProject?: boolean
  onPick: (folder: string) => void
}

const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

/** What the typed path asks for: the folder to list, and the start of the names that are wanted. */
function completionOf(typed: string | null) {
  if (typed === null || !isPath(typed)) return null
  const text = typed === '~' ? '~/' : typed
  const cut = text.lastIndexOf('/') + 1
  return { dir: text.slice(0, cut), part: text.slice(cut) }
}

/** The folders inside the one that is being typed. */
function useCompletion(typed: string | null, server = '') {
  const asked = completionOf(typed)
  const dir = asked?.dir
  const hidden = asked?.part.startsWith('.') ?? false
  const key = `${server} ${hidden} ${dir}`
  const [answer, setAnswer] = useState<{ of: string; data?: Folders } | null>(null)
  useEffect(() => {
    if (dir === undefined) return
    let left = false
    getFolders(dir, hidden, server).then(
      (data) => !left && setAnswer({ of: key, data }),
      () => !left && setAnswer({ of: key }),
    )
    return () => {
      left = true
    }
  }, [key, dir, hidden, server])
  if (!asked) return null
  const data = answer?.of === key ? answer.data : undefined
  const part = asked.part.toLowerCase()
  const names = (data?.folders.map((f) => f.name).filter((name) => name.toLowerCase().startsWith(part)) ?? []).sort(
    // The one that is typed in full comes first.
    (a, b) => Number(b.toLowerCase() === part) - Number(a.toLowerCase() === part),
  )
  return { ...asked, base: data?.path ?? '', names, loading: answer?.of !== key }
}

/** A folder: one field and one list, of the known folders, or of the real ones under a typed path. Any path can be typed,
 *  and the folders of the machine can be browsed. On a phone the list fills the screen. */
export function FolderField({ value, choices, server, project = null, showProject, onPick, className, ...input }: FolderFieldProps) {
  const id = useId()
  const listId = `${id}list`
  const phone = useCoarsePointer()
  const [open, setOpen] = useState(false)
  /** What was typed since the list opened, null for nothing. */
  const [typed, setTyped] = useState<string | null>(null)
  const [moved, setMoved] = useState<number | null>(null)
  const [browsing, setBrowsing] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  const completion = useCompletion(open ? typed : null, server)
  const home = choices?.find((one) => one.home)?.path ?? ''
  const words = typed !== null && !completion ? typed : ''
  let sections: FolderSection[] = []
  if (completion) {
    const { base, names } = completion
    const rows = names.map((name) => {
      const path = `${base === '/' ? '' : base}/${name}`
      return folderRow(path, home, choices?.find((one) => one.path === path && !one.bare && !one.home))
    })
    sections = tellApart([{ title: '', rows }], home)
    if (phone) sections.unshift({ title: '', rows: [{ path: typed!, name: `Use ${typed}`, where: '' }] })
  } else if (open) {
    sections = folderSections(choices ?? [], project, words)
  }
  const rows = sections.flatMap((section) => section.rows)
  /** The row after the last folder: the browse dialog. */
  const browseAt = rows.length

  const usual = () => {
    if (completion) return completion.part && rows.length ? 0 : -1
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
      event.preventDefault()
      event.stopPropagation()
      close()
    }
    window.addEventListener('keydown', onEscape, true)
    return () => window.removeEventListener('keydown', onEscape, true)
  }, [open, phone])

  const type = (text: string) => {
    setTyped(text)
    setMoved(null)
    setOpen(true)
    // A word only searches, so the folder stays. On a phone a path is taken with its row.
    if (!phone && (text === '' || isPath(text))) onPick(text)
  }
  const choose = (at: number) => {
    if (at === browseAt) setBrowsing(true)
    else onPick(rows[at].path)
    close()
  }
  const onKeyDown = (event: KeyboardEvent) => {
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
      type(`${completion.dir}${completion.names[active]}/`)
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
      {rows.length === 0 && (words || (completion && !completion.loading)) && <p className="px-3 py-2 text-sm text-muted-foreground">No folder matches.</p>}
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
            value={phone || typed === null || typed === '' || isPath(typed) ? value : typed}
            // A tap on a phone opens the list and not the keyboard, which is for the search in there.
            inputMode={phone ? 'none' : undefined}
            role="combobox"
            aria-expanded={open}
            aria-controls={open ? listId : undefined}
            aria-activedescendant={!phone && active >= 0 ? optionId(active) : undefined}
            aria-autocomplete="list"
            aria-haspopup={phone ? 'dialog' : 'listbox'}
            onChange={(e) => (phone ? onPick(e.target.value) : type(e.target.value))}
            onClick={(event) => {
              if (open) return
              show()
              if (!phone) event.currentTarget.select()
            }}
            onKeyDown={onKeyDown}
            {...plain}
          />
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
          {open && !phone && <div ref={popupRef} className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-border bg-card shadow-lg">{list}</div>}
        </div>
        <BrowseFolder value={value} server={server} onPick={onPick} open={browsing} onOpenChange={setBrowsing} />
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
