import { useEffect, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { getAgents, launchSession, resumeSession } from '@/api/client'
import { APIError, type Agents, type Harness, type LaunchRequest, type Session } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { sessionLabel } from '@/lib/sessionName'
import { useShell } from '@/routes/shellContext'

export interface Starter {
  label: string
  harness: Harness | 'shell'
  request: Pick<LaunchRequest, 'agent' | 'shell'>
}

export const HARNESS_NAMES: Record<Harness, string> = { claude: 'Claude', codex: 'Codex' }

/** What one click can start: the first agent of each program, the default one before others, and a shell. */
export function startersOf(agents: Agents | null): Starter[] {
  const items = agents ? [...agents.items].sort((a, b) => Number(b.name === agents.default) - Number(a.name === agents.default)) : []
  const programs = (['claude', 'codex'] as const).flatMap((harness): Starter[] => {
    const agent = items.find((a) => a.harness === harness)
    return agent ? [{ label: HARNESS_NAMES[harness], harness, request: { agent: agent.name } }] : []
  })
  return [...programs, { label: 'Shell', harness: 'shell', request: { shell: true } }]
}

export function useAgents(): Agents | null {
  const [agents, setAgents] = useState<Agents | null>(null)
  useEffect(() => {
    let left = false
    getAgents().then(
      (answer) => !left && setAgents(answer),
      () => {}, // the New dialog, which has every agent, says why
    )
    return () => {
      left = true
    }
  }, [])
  return agents
}

/** useQuickStart starts or resumes a session and goes to it. An agent that is started so waits for
 *  its first message: nothing works by itself. */
export function useQuickStart() {
  const navigate = useNavigate()
  const { toast } = useShell()
  const [busy, setBusy] = useState('')

  const go = async (key: string, failed: string, act: () => Promise<string>) => {
    if (busy) return
    setBusy(key)
    try {
      void navigate({ to: '/sessions/$sessionId', params: { sessionId: await act() } })
    } catch (error) {
      toast({ title: failed, description: errorMessage(error), variant: 'destructive' })
      const left = error instanceof APIError && error.body.session_id
      if (left) void navigate({ to: '/sessions/$sessionId', params: { sessionId: left } })
    } finally {
      setBusy('')
    }
  }

  return {
    /** The key of what is being started, '' for nothing. */
    busy,
    start: (starter: Starter, folder: string) =>
      go(`${starter.label} ${folder}`, `${starter.label} did not start`, async () => (await launchSession({ ...starter.request, by_user: true, cwd: folder })).session.id),
    resume: (session: Pick<Session, 'id' | 'name' | 'label'>) => go(session.id, `${sessionLabel(session)} was not resumed`, async () => (await resumeSession(session.id)).session.id),
  }
}
