import { useEffect, useState } from 'react'
import { getFolderChoices } from '@/api/client'
import type { FolderChoice } from '@/api/folderChoice'

/** The folders to offer on a server, '' for this one: those of the configured projects, then the recent ones, then home,
 *  then the unused repositories of the projects.
 *  null until the daemon has answered, and empty where it cannot: a folder can always be typed. */
export function useFolderChoices(server = ''): FolderChoice[] | null {
  const [choices, setChoices] = useState<{ of: string; folders: FolderChoice[] } | null>(null)
  useEffect(() => {
    let left = false
    Promise.resolve()
      .then(() => getFolderChoices(server))
      .then(
        (folders) => !left && setChoices({ of: server, folders }),
        () => !left && setChoices({ of: server, folders: [] }),
      )
    return () => {
      left = true
    }
  }, [server])
  return choices?.of === server ? choices.folders : null
}
