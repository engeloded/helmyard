import { useEffect, useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { getEditorFolder, setEditorTheme } from '@/api/client'
import { BayShore } from '@/components/scene/BayShore'
import { usePalette } from '@/components/scene/season'
import { useTheme } from '@/components/ui/theme-provider'
import { usePageTitle } from '@/hooks/usePageTitle'
import { editorUrl } from '@/lib/editor'
import { useSidebarLayout } from '@/lib/view'
import { errorMessage } from '@/lib/errorMessage'
import { hearEditor } from '@/lib/workspace/ask'
import { BackButton } from '../BackButton'
import { useShell } from '../shellContext'
import { NotFound } from './NotFound'

/** How long the folder of a session is looked for before the editor opens on the one that was given. */
const LOOK_UP_MS = 5_000

/** EditorPage shows VS Code on the folder in the address, else on the home folder of the host. It
 *  gets the whole area beside the menu (RootLayout). */
export function EditorPage() {
  const { folder, session, file, line } = useSearch({ from: '/editor' })
  const navigate = useNavigate()
  const { healthz, toast } = useShell()
  const { mode } = useTheme()
  const palette = usePalette()
  const hasSidebar = useSidebarLayout()
  usePageTitle('Editor')

  // The editor opens once its theme is set, so that it does not show another one first. A theme that
  // cannot be set does not keep it closed.
  const [ready, setReady] = useState(false)
  const running = !!healthz?.editor?.running
  useEffect(() => {
    if (!running) return
    setEditorTheme(mode, palette)
      .catch((e) => toast({ title: 'The editor keeps its old theme', description: errorMessage(e), variant: 'warning' }))
      .finally(() => setReady(true))
    // `toast` is another function on every render of the shell.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, palette, running])

  // An address that names a session is replaced by that of its folder before the editor opens.
  useEffect(() => {
    if (!session) return
    let isDone = false
    const go = (found?: string) => {
      if (isDone) return
      isDone = true
      void navigate({ to: '/editor', search: { folder: found ?? folder }, replace: true })
    }
    const timer = setTimeout(go, LOOK_UP_MS)
    getEditorFolder(session).then(
      (found) => go(found.folder),
      () => go(),
    )
    return () => {
      isDone = true
      clearTimeout(timer)
    }
  }, [session, folder, navigate])

  if (!healthz) return <p className="text-sm text-muted-foreground">Connecting…</p>
  if (!healthz.editor?.installed) return <NotFound />
  if (!running) {
    return (
      <div data-fill-page className="relative isolate flex h-full flex-col gap-2 bg-background px-4 py-5">
        <BayShore />
        <h1 className="text-xl font-semibold">Editor</h1>
        <p className="text-sm text-muted-foreground">
          VS Code is not running. Check it on the host with <code className="font-mono">sessionbay editor status</code>.
        </p>
      </div>
    )
  }
  const url = editorUrl(folder, file ? { file, line } : undefined)
  return (
    <div data-fill-page className="flex h-full">
      <h1 className="sr-only">Editor</h1>
      {hasSidebar && (
        <div data-editor-rail className="shrink-0 border-r border-border bg-background p-1 empty:hidden">
          <BackButton iconOnly />
        </div>
      )}
      {ready && !session && <iframe key={url} src={url} title="VS Code" onLoad={(event) => hearEditor(event.currentTarget)} className="block h-full min-w-0 flex-1" />}
    </div>
  )
}
