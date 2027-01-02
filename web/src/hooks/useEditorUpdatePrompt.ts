import { useEffect, useRef } from 'react'
import { useNavigate } from '@tanstack/react-router'
import type { EditorUpdateStatus } from '@/api/editor'
import type { ToastFn } from '@/routes/shellContext'

const SEEN = 'sessionbay-editor-update-seen'
export const EDITOR_UPDATE_OFFER = 'editor-release-offer'
export const EDITOR_UPDATE_PROGRESS = 'editor-release-progress'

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
      dismiss(EDITOR_UPDATE_OFFER)
      return
    }
    toast({
      key: EDITOR_UPDATE_OFFER,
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
      toast({ key: EDITOR_UPDATE_PROGRESS, title: `Updating VS Code to ${target}…`, description: step, sticky: true })
    } else if (following.current === startedAt) {
      following.current = undefined
      toast(error
        ? { key: EDITOR_UPDATE_PROGRESS, title: `VS Code was not updated to ${target}`, description: error, variant: 'destructive' }
        : { key: EDITOR_UPDATE_PROGRESS, title: `VS Code was updated to ${target}` })
    }
  }, [target, startedAt, running, error, step, toast])
}
