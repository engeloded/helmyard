import { useEffect, useRef, useState } from 'react'
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import type { useBrowserRuntime } from '@/hooks/useBrowserRuntime'
import type { ToastFn } from '@/routes/shellContext'

const SEEN_PREFIX = 'sessionbay-chromium-update-seen:'
const PROGRESS = 'chromium-release-progress'
const CHROMIUM_VERSION = /^\d+\.\d+\.\d+\.\d+$/

/** Chromium publishes four numeric components. Compare the build and patch as well as the major. */
function isNewer(offered: string, installed: string) {
  return CHROMIUM_VERSION.test(offered) && CHROMIUM_VERSION.test(installed) &&
    offered.localeCompare(installed, undefined, { numeric: true }) > 0
}

interface Props {
  browser: ReturnType<typeof useBrowserRuntime>
  enabled: boolean
  toast: ToastFn
}

/** Owned by the window shell. Settings and Browser share its runtime controller. */
export function ChromiumUpdateDialog({ browser: { runtime, install, pending, failure }, enabled, toast }: Props) {
  const [answered, setAnswered] = useState<string>()
  const [following, setFollowing] = useState<string>()
  const previousFocus = useRef<HTMLElement | null>(null)
  const { version, offered, supported, installed, usable, job } = runtime ?? {}
  const running = job?.running === true
  const canOffer = enabled && supported && installed && !pending && !running && offered && version &&
    isNewer(offered, version) && answered !== offered && !window.localStorage.getItem(SEEN_PREFIX + offered)

  useEffect(() => {
    if (!following || pending || running || !runtime) return
    setFollowing(undefined)
    const error = failure || job?.error
    if (!error && installed && usable && version === following) {
      toast({ key: PROGRESS, title: `Chromium was updated to ${following}` })
    } else {
      toast({
        key: PROGRESS,
        title: `Chromium was not updated to ${following}`,
        description: error || 'Check Chromium in Settings.',
        variant: 'destructive',
      })
    }
  }, [runtime, pending, running, failure, job?.error, installed, usable, version, following, toast])

  if (!canOffer) return null
  return (
    <AlertDialog open onOpenChange={(open) => {
      if (open) return
      window.localStorage.setItem(SEEN_PREFIX + offered, '1')
      setAnswered(offered)
    }}>
      <AlertDialogContent
        onOpenAutoFocus={() => {
          const active = document.activeElement
          previousFocus.current = active instanceof HTMLElement && active !== document.body ? active : null
        }}
        onCloseAutoFocus={(event) => {
          const target = previousFocus.current
          if (!target?.isConnected) return
          event.preventDefault()
          target.focus({ preventScroll: true })
        }}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>Chromium {offered} is available</AlertDialogTitle>
          <AlertDialogDescription>You have {version}. You can also update Chromium in Settings.</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Later</AlertDialogCancel>
          <AlertDialogAction onClick={() => {
            setFollowing(offered)
            toast({ key: PROGRESS, title: `Updating Chromium to ${offered}…`, sticky: true })
            void install(offered)
          }}>Update Chromium</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
