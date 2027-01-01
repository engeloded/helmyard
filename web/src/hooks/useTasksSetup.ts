import { useCallback, useEffect, useState } from 'react'
import { getTasksSetup, installTasks } from '@/api/client'
import type { TasksSetup } from '@/api/setup'
import { errorMessage } from '@/lib/errorMessage'

const ASK_EVERY_MS = 2000

/** The ticket engine on the daemon's machine. Nothing is asked before the user chose it. */
export function useTasksSetup(isChosen: boolean) {
  const [setup, setSetup] = useState<TasksSetup | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)

  const ask = useCallback(async (what: () => Promise<TasksSetup>) => {
    try {
      setSetup(await what())
      setFailure(null)
    } catch (error) {
      setFailure(errorMessage(error))
    }
  }, [])
  useEffect(() => {
    if (isChosen) void ask(getTasksSetup)
  }, [isChosen, ask])

  const isWorking = setup?.supported === true && setup.job?.running === true
  useEffect(() => {
    if (!isWorking) return
    const timer = setInterval(() => void ask(getTasksSetup), ASK_EVERY_MS)
    return () => clearInterval(timer)
  }, [isWorking, ask])

  const change = async (what: () => Promise<TasksSetup>) => {
    setAsking(true)
    await ask(what)
    setAsking(false)
  }

  return {
    setup, failure, isWorking, busy: asking || isWorking,
    isUsable: setup?.supported === true && setup.usable && !isWorking,
    look: () => change(getTasksSetup),
    install: () => change(installTasks),
  }
}
