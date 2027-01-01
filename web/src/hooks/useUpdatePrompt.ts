import { useEffect, useRef } from 'react'
import { startUpdate } from '@/api/client'
import type { UpdateJob, UpdateStatus } from '@/api/update'
import { errorMessage } from '@/lib/errorMessage'
import { RESTARTS, updateTitle } from '@/lib/updateText'
import type { ToastFn } from '@/routes/shellContext'

/** The version whose offer this browser was done with. */
const SEEN_KEY = 'sessionbay-update-seen'
export const SESSIONBAY_UPDATE_OFFER = 'release-offer'
export const SESSIONBAY_UPDATE_PROGRESS = 'release-progress'

/** Offers a new release once, starts the update when the user says so, and tells how it goes. It
 *  installs nothing by itself, and takes no focus: somebody can be typing. */
export function useUpdatePrompt(update: UpdateStatus | undefined, toast: ToastFn, dismiss: (key: string) => void): void {
  /** When the update began that this page tells of. */
  const following = useRef<number>(undefined)
  const job = update?.job
  const isRunning = job?.running === true
  const { version, notes } = update?.offer ?? {}
  const hasFailed = job !== undefined && !isRunning && job.phase !== 'done' && job.to === version
  const current = update?.current
  const byHand = update?.by_hand

  useEffect(() => {
    if (!version || isRunning || hasFailed || window.localStorage.getItem(SEEN_KEY) === version) {
      dismiss(SESSIONBAY_UPDATE_OFFER)
      return
    }
    const start = async () => {
      toast({ key: SESSIONBAY_UPDATE_PROGRESS, title: `Starting the update to ${version}…`, sticky: true })
      try {
        const begun = (await startUpdate(version)).job
        if (begun) following.current = Date.parse(begun.started_at)
      } catch (error) {
        toast({ key: SESSIONBAY_UPDATE_PROGRESS, title: 'SessionBay was not updated', description: errorMessage(error), variant: 'destructive' })
      }
    }
    toast({
      key: SESSIONBAY_UPDATE_OFFER,
      title: `SessionBay ${version} is available`,
      description: byHand ? `You have ${current}. SessionBay cannot update itself here: ${byHand}` : `You have ${current}. ${RESTARTS}`,
      link: notes ? { label: 'Release notes', href: notes } : undefined,
      action: byHand ? undefined : { label: 'Update', onClick: () => void start() },
      decline: 'Later',
      sticky: true,
      onDismiss: () => window.localStorage.setItem(SEEN_KEY, version),
    })
  }, [version, notes, current, byHand, isRunning, hasFailed, toast, dismiss])

  const { phase, from, to, error, started_at: startedAt } = job ?? ({} as Partial<UpdateJob>)
  useEffect(() => {
    if (!phase || !from || !to || !startedAt) return
    const began = Date.parse(startedAt)
    if (isRunning) {
      following.current ??= began
      toast({ key: SESSIONBAY_UPDATE_PROGRESS, title: updateTitle({ phase, from, to }), description: RESTARTS, sticky: true })
      return
    }
    // One that ended before this page followed any is old news.
    if (following.current === undefined || began < following.current) return
    following.current = undefined
    const title = updateTitle({ phase, from, to })
    toast(phase === 'done' ? { key: SESSIONBAY_UPDATE_PROGRESS, title } : { key: SESSIONBAY_UPDATE_PROGRESS, title, description: error, variant: 'destructive' })
  }, [phase, from, to, error, startedAt, isRunning, toast])
}
