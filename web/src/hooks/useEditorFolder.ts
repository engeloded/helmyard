import { getEditorFolder } from '@/api/client'
import { usePolled } from './usePolled'

const EVERY_MS = 60_000

/** useEditorFolder is the folder that the editor opens for a session, undefined until it is known.
 *  `stamp` changes with the state of the session. */
export function useEditorFolder(id: string, stamp: string, enabled: boolean) {
  return usePolled(id, `${enabled} ${stamp}`, EVERY_MS, () => (enabled ? getEditorFolder(id) : Promise.resolve(undefined))).data
}
