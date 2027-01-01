import { useEffect, useState } from 'react'
import { getAgents, getAgentVersions } from '@/api/client'
import { newerText } from '@/lib/versionText'

/** What to warn of on each agent, by name, asked again after each `revision` of the file: why it
 *  cannot be used, or that its program is newer than the last tested one. */
export function useUnavailableAgents(revision: string | undefined): Record<string, string> {
  const [reasons, setReasons] = useState<Record<string, string>>({})
  const [newer, setNewer] = useState<Record<string, string>>({})
  useEffect(() => {
    let left = false
    void Promise.resolve()
      .then(() => getAgents())
      .then(
        (answer) => !left && setReasons(Object.fromEntries((answer.unavailable ?? []).map((a) => [a.name, a.reason]))),
        () => {}, // only a note: the form works without it
      )
    void Promise.resolve()
      .then(() => getAgentVersions())
      .then(
        (all) => !left && setNewer(Object.fromEntries(all.filter((v) => v.newer).flatMap((v) => v.agents.map((name) => [name, newerText(v)])))),
        () => {},
      )
    return () => {
      left = true
    }
  }, [revision])
  return { ...newer, ...reasons }
}
