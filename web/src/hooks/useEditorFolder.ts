import { useRef } from 'react'
import { chooseEditorFolder, getEditorFolder, type EditorFolder } from '@/api/client'
import { errorMessage } from '@/lib/errorMessage'
import { useShell } from '../routes/shellContext'
import { usePolled } from './usePolled'

const EVERY_MS = 60_000

export interface EditorChoice {
  /** Undefined until it is known. */
  data?: EditorFolder
  choose: (folder: string) => void
}

/** useEditorFolder is what the editor opens for a session. `stamp` changes with the state of the session. */
export function useEditorFolder(id: string, stamp: string, enabled: boolean): EditorChoice {
  const { toast } = useShell()
  const { data, reload } = usePolled(id, `${enabled} ${stamp}`, EVERY_MS, () => (enabled ? getEditorFolder(id) : Promise.resolve(undefined)))
  // The session that is shown when the choice is saved can be another one.
  const shown = useRef(id)
  shown.current = id
  // Read again also after a failure: the worktree can be gone.
  const choose = (folder: string) =>
    void chooseEditorFolder(id, folder)
      .catch((e) => toast({ title: 'The folder of the editor was not changed', description: errorMessage(e), variant: 'warning' }))
      .finally(() => shown.current === id && reload())
  return { data, choose }
}
