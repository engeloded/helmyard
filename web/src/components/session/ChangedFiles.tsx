import { useState } from 'react'
import type { ChangedFile, FileChange } from '@/api/types'
import { showHidden } from '@/components/chat/showHidden'
import { Button } from '@/components/ui/button'
import { folderName } from '@/lib/folderName'
import { cn } from '@/lib/utils'
import { DiffDialog } from './DiffDialog'
import { FileDiffText, NO_DIFF, WITHHELD, type DiffSource } from './FileDiffText'

/** What became of a file: a letter as git writes it, and the word for it. */
export const CHANGES: Record<FileChange, { letter: string; word: string; tone: string }> = {
  added: { letter: 'A', word: 'Added', tone: 'text-success' },
  untracked: { letter: 'U', word: 'New, not yet in git', tone: 'text-success' },
  modified: { letter: 'M', word: 'Modified', tone: 'text-primary' },
  renamed: { letter: 'R', word: 'Renamed', tone: 'text-primary' },
  deleted: { letter: 'D', word: 'Deleted', tone: 'text-destructive-text' },
  conflict: { letter: '!', word: 'In conflict', tone: 'text-destructive-text' },
}

/** The lines that came and went. */
export function Counts({ added = 0, removed = 0 }: { added?: number; removed?: number }) {
  if (added === 0 && removed === 0) return null
  return (
    <span className="shrink-0 whitespace-nowrap text-xs tabular-nums">
      {added > 0 && (
        <span className="text-success">
          <span className="sr-only">added </span>+{added}
        </span>
      )}{' '}
      {removed > 0 && (
        <span className="text-destructive-text">
          <span className="sr-only">removed </span>−{removed}
        </span>
      )}
    </span>
  )
}

const SHOWN = 12

interface ChangedFilesProps {
  source: DiffSource
  files: ChangedFile[]
  /** There is room for the diffs under their files. Else a click shows one over the page. */
  unfolds?: boolean
  /** The user began to read one. */
  onRead?: () => void
}

/** The files that changed. A click shows how, but not of one that can hold a password or a key, or
 *  that has nothing to show. */
export function ChangedFiles({ source, files, unfolds, onRead }: ChangedFilesProps) {
  const [openPath, setOpenPath] = useState<string | null>(null)
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set())
  const [all, setAll] = useState(false)
  const read = ({ path }: ChangedFile) => {
    onRead?.()
    if (!unfolds) return setOpenPath(path)
    setUnfolded((last) => (last.has(path) ? new Set([...last].filter((one) => one !== path)) : new Set([...last, path])))
  }
  return (
    <>
      <ul>
        {(all ? files : files.slice(0, SHOWN)).map((file) => {
          const isUnfolded = unfolds && unfolded.has(file.path) && !noDiffOf(file)
          return (
            <li key={file.path}>
              <FileRow file={file} isUnfolded={unfolds ? isUnfolded : undefined} onRead={() => read(file)} />
              {isUnfolded && (
                <div data-unfolded className="mb-2 overflow-hidden rounded-lg border border-border bg-background/60 font-mono">
                  <FileDiffText {...source} file={file} />
                </div>
              )}
            </li>
          )
        })}
      </ul>
      {files.length > SHOWN && (
        <Button size="sm" variant="ghost" className="w-full text-xs text-muted-foreground" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? 'Show less' : `Show ${files.length - SHOWN} more`}
        </Button>
      )}
      {!unfolds && openPath !== null && <DiffDialog source={source} files={files.filter((file) => !noDiffOf(file))} path={openPath} onPath={setOpenPath} onClose={() => setOpenPath(null)} />}
    </>
  )
}

const noDiffOf = ({ secret, why }: ChangedFile) => (secret ? WITHHELD : why && NO_DIFF[why])

function FileRow({ file, isUnfolded, onRead }: { file: ChangedFile; isUnfolded?: boolean; onRead: () => void }) {
  const { letter, word, tone } = CHANGES[file.change]
  // Git ends the name of a repository in this one with a slash.
  const path = file.path.replace(/\/$/, '')
  const name = folderName(path)
  const folder = path.slice(0, path.length - name.length).replace(/\/$/, '')
  const noDiff = noDiffOf(file)
  return (
    <button
      type="button"
      title={`${word}: ${file.from ? `${file.from} → ` : ''}${file.path}`}
      disabled={noDiff !== undefined}
      aria-expanded={isUnfolded}
      onClick={onRead}
      className="flex min-h-8 min-tap-44 w-full items-center gap-2 rounded-lg px-2 text-left text-[13px] enabled:hover:bg-foreground/[0.04] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span aria-hidden="true" className={cn('w-3 shrink-0 text-center font-mono text-xs font-semibold', tone)}>
        {letter}
      </span>
      <span className="sr-only">{word}: </span>
      <span className="max-w-[70%] shrink-0 truncate">{showHidden(name)}</span>
      <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{showHidden(folder)}</span>
      {noDiff ? <span className="shrink-0 text-xs text-muted-foreground">{noDiff}</span> : <Counts added={file.added} removed={file.removed} />}
    </button>
  )
}
