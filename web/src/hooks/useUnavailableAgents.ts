import { useEffect, useState } from 'react'
import { getAgents } from '@/api/client'

/** Why the agents that cannot be used cannot, by name, asked again after each `revision` of the file. */
export function useUnavailableAgents(revision: string | undefined): Record<string, string> {
  const [reasons, setReasons] = useState<Record<string, string>>({})
  useEffect(() => {
    let left = false
    void Promise.resolve()
      .then(() => getAgents())
      .then(
        (answer) => !left && setReasons(Object.fromEntries((answer.unavailable ?? []).map((a) => [a.name, a.reason]))),
        () => {}, // only a note: the form works without it
      )
    return () => {
      left = true
    }
  }, [revision])
  return reasons
}
