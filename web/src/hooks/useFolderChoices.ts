import { useEffect, useState } from 'react'
import { getFolderChoices } from '@/api/client'

/** The folders to offer: those of the configured projects, then the recent ones, then home.
 *  null until the daemon has answered, and empty where it cannot: a folder can always be typed. */
export function useFolderChoices(): string[] | null {
  const [choices, setChoices] = useState<string[] | null>(null)
  useEffect(() => {
    let left = false
    Promise.resolve()
      .then(() => getFolderChoices())
      .then(
        (folders) => !left && setChoices(folders),
        () => !left && setChoices([]),
      )
    return () => {
      left = true
    }
  }, [])
  return choices
}
