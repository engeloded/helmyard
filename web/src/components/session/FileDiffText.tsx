import { useEffect, useState } from 'react'
import { getFileDiff } from '@/api/client'
import type { ChangedFile, FileDiff, NoDiff, Since } from '@/api/types'
import { Diff } from '@/components/chat/ChatChange'
import { errorMessage } from '@/lib/errorMessage'

/** Why there is no diff, as short as a row has room for. */
export const NO_DIFF: Record<NoDiff, string> = {
  binary: 'binary',
  empty: 'empty',
  mode: 'only its rights',
  name: 'only its name',
  large: 'too large to show',
  repository: 'a repository of its own',
  other: 'cannot be read',
}
export const WITHHELD = 'may hold a secret, not shown'

/** What a diff is asked for with. */
export interface DiffSource {
  sessionId: string
  /** The comparison and the folder that the files were asked for with. */
  since?: Since
  folder?: string
  /** Counts how often the user asked for all of it anew. */
  refreshes?: number
}

/** FileDiffText shows how one file changed, or says why it cannot. It reads again when the file has
 *  other numbers of lines, and keeps what it shows until then. */
export function FileDiffText({ sessionId, since, folder, refreshes, file: { path, added, removed } }: DiffSource & { file: ChangedFile }) {
  const [read, setRead] = useState<{ path: string; diff?: FileDiff; error?: string }>({ path: '' })
  useEffect(() => {
    let left = false
    getFileDiff(sessionId, path, since, folder).then(
      (diff) => !left && setRead({ path, diff }),
      (failure: unknown) => !left && setRead({ path, error: errorMessage(failure) }),
    )
    return () => {
      left = true
    }
  }, [sessionId, path, since, folder, refreshes, added, removed])
  const { diff, error } = read.path === path ? read : {}
  const why = diff?.secret ? WITHHELD : diff?.why && NO_DIFF[diff.why]
  return (
    <>
      {!diff && !error && <Note>Loading…</Note>}
      {error && <Note alert>{error}</Note>}
      {why && <Note>{`This file: ${why}.`}</Note>}
      {diff && !why && !diff.text && <Note>No line of it differs.</Note>}
      {diff?.text && <Diff diff={diff.text} path={path} />}
      {diff?.cut && <Note>This is the first part. The rest is too long to show here.</Note>}
    </>
  )
}

const Note = ({ alert, children }: { alert?: boolean; children: string }) => (
  <p role={alert ? 'alert' : undefined} className={alert ? 'px-4 py-3 font-sans text-sm text-destructive-text' : 'px-4 py-3 font-sans text-sm text-muted-foreground'}>
    {children}
  </p>
)
