import { useEffect, useState } from 'react'
import { getFolderChoices } from '@/api/client'

/** The folders to offer on a server, '' for this one: those of the configured projects, then the recent ones, then home.
 *  null until the daemon has answered, and empty where it cannot: a folder can always be typed. */
export function useFolderChoices(server = ''): string[] | null {
  const [choices, setChoices] = useState<{ of: string; folders: string[] } | null>(null)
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
