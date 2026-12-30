import { useEffect, useRef } from 'react'
import { useNavigate } from '@tanstack/react-router'
import type { EditorUpdateStatus } from '@/api/editor'
import type { ToastFn } from '@/routes/shellContext'

const SEEN = 'helmyard-editor-update-seen'
const OFFER = 'editor-release-offer'
const PROGRESS = 'editor-release-progress'

/** The same window-level toasts as the app updater. Approval happens in the VS Code Settings card. */
export function useEditorUpdatePrompt(status: EditorUpdateStatus | undefined, toast: ToastFn, dismiss: (key: string) => void) {
  const navigate = useNavigate()
  const following = useRef<string>(undefined)
  const current = status?.current
  const version = status?.offer?.version
  const { version: target, running, error, started_at: startedAt } = status?.job ?? {}
  const step = status?.job?.steps.at(-1)

  useEffect(() => {
    if (!version || running || (error && version === target) || window.localStorage.getItem(SEEN) === version) {
      dismiss(OFFER)
      return
    }
    toast({
      key: OFFER,
      title: `VS Code ${version} is available`,
      description: `You have ${current}.`,
      action: {
        label: 'Review update',
        onClick: () => void navigate({ to: '/settings/$section', params: { section: 'general' }, hash: 'editor' }),
      },
      decline: 'Later',
      sticky: true,
      onDismiss: () => window.localStorage.setItem(SEEN, version),
    })
  }, [version, current, target, running, error, navigate, toast, dismiss])

  useEffect(() => {
    if (!target || !startedAt) return
    if (running) {
      following.current = startedAt
      toast({ key: PROGRESS, title: `Updating VS Code to ${target}…`, description: step, sticky: true })
    } else if (following.current === startedAt) {
      following.current = undefined
      toast(error
        ? { key: PROGRESS, title: `VS Code was not updated to ${target}`, description: error, variant: 'destructive' }
        : { key: PROGRESS, title: `VS Code was updated to ${target}` })
    }
  }, [target, startedAt, running, error, step, toast])
}
