import { useEffect, useState } from 'react'
import { useSearch } from '@tanstack/react-router'
import { setEditorTheme } from '@/api/client'
import { useTheme } from '@/components/ui/theme-provider'
import { usePageTitle } from '@/hooks/usePageTitle'
import { editorUrl } from '@/lib/editor'
import { errorMessage } from '@/lib/errorMessage'
import { hearEditor } from '@/lib/workspace/ask'
import { useShell } from '../shellContext'
import { NotFound } from './NotFound'

/** EditorPage shows VS Code on the folder in the address, else on the home folder of the host. It
 *  gets the whole area beside the menu (RootLayout). */
export function EditorPage() {
  const { folder } = useSearch({ from: '/editor' })
  const { healthz, toast } = useShell()
  const { mode } = useTheme()
  usePageTitle('Editor')

  // The editor opens once its theme is set, so that it does not show another one first. A theme that
  // cannot be set does not keep it closed.
  const [ready, setReady] = useState(false)
  const running = !!healthz?.editor?.running
  useEffect(() => {
    if (!running) return
    setEditorTheme(mode)
      .catch((e) => toast({ title: 'The editor keeps its old theme', description: errorMessage(e), variant: 'warning' }))
      .finally(() => setReady(true))
    // `toast` is another function on every render of the shell.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, healthz?.palette, running])

  if (!healthz) return <p className="text-sm text-muted-foreground">Connecting…</p>
  if (!healthz.editor?.installed) return <NotFound />
  if (!running) {
    return (
      <div className="flex flex-col gap-2">
        <h1 className="text-xl font-semibold">Editor</h1>
        <p className="text-sm text-muted-foreground">
          VS Code is not running. Check it on the host with <code className="font-mono">helmyard editor status</code>.
        </p>
      </div>
    )
  }
  const url = editorUrl(folder)
  return (
    <div data-fill-page className="h-full">
      <h1 className="sr-only">Editor</h1>
      {ready && <iframe key={url} src={url} title="VS Code" onLoad={(event) => hearEditor(event.currentTarget)} className="block h-full w-full" />}
    </div>
  )
}
