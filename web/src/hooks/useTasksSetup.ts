import { useCallback, useEffect, useRef, useState } from 'react'
import { getTasksSetup, installTasks, uninstallTasks } from '@/api/client'
import type { TasksSetup } from '@/api/setup'
import { errorMessage } from '@/lib/errorMessage'

const ASK_EVERY_MS = 2000
/** So many questions in a row go wrong before the page says so, and waits for the user. */
const MOST_FAILURES = 3

/** Why the ticket engine cannot be chosen now, "" when it can. */
function whyNot(setup: TasksSetup | null, failure: string | null): string {
  if (!setup) return failure ?? 'looking whether it is installed…'
  if (!setup.supported) return 'it cannot be installed here.'
  // Nothing can restart meanwhile, so the choice could not be applied.
  if (setup.job?.running) return setup.job.action === 'uninstall' ? 'it is being removed.' : 'it is being installed.'
  if (setup.usable) return ''
  // The card has the details, which are in brackets.
  return (setup.problem && `${setup.problem.split(' (')[0]}.`) || (setup.installed ? 'its install is not complete.' : 'it is not installed.')
}

/** The ticket engine on the daemon's machine. Nothing is asked where the page does not need it, and it is asked again
 *  with another stamp. */
export function useTasksSetup(isWanted: boolean, stamp = '') {
  const [setup, setSetup] = useState<TasksSetup | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)

  // Counts the questions: an answer that comes after a newer question, or once nobody wants it, says nothing any more.
  const asked = useRef(0)
  const failed = useRef(0)

  const ask = useCallback(async (what: () => Promise<TasksSetup>) => {
    const mine = ++asked.current
    try {
      const now = await what()
      if (mine !== asked.current) return
      failed.current = 0
      setSetup(now)
      setFailure(null)
    } catch (error) {
      if (mine !== asked.current) return
      setFailure(errorMessage(error))
      // What was known says nothing about now: an install may long be over.
      if (++failed.current >= MOST_FAILURES) setSetup(null)
    }
  }, [])
  const forget = useCallback(() => {
    asked.current++
    setSetup(null)
    setFailure(null)
  }, [])
  useEffect(() => {
    if (!isWanted) return
    void ask(getTasksSetup)
    return forget
  }, [isWanted, stamp, ask, forget])

  const isWorking = isWanted && setup?.supported === true && setup.job?.running === true
  useEffect(() => {
    if (!isWorking) return
    let timer: ReturnType<typeof setTimeout> | undefined
    let isOver = false
    // Each question waits for the last answer, which a slow machine can take long for.
    const later = () => {
      timer = setTimeout(() => void ask(getTasksSetup).then(() => { if (!isOver) later() }), ASK_EVERY_MS)
    }
    later()
    return () => {
      isOver = true
      clearTimeout(timer)
    }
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
    why: whyNot(setup, failure),
    install: () => change(installTasks),
    uninstall: () => change(uninstallTasks),
  }
}
