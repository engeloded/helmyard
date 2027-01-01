import { useCallback, useEffect, useState } from 'react'
import { getEditorSetup, installEditor, uninstallEditor } from '@/api/client'
import type { EditorOffer, EditorSetup } from '@/api/editor'
import { checkEditorUpdate, repairEditor, startEditorUpdate } from '@/api/editorUpdates'
import { errorMessage } from '@/lib/errorMessage'

const ASK_EVERY_MS = 1500

/** VS Code on the daemon's machine, and its install or removal while one goes on there. */
export function useEditorSetup(refresh = '') {
  const [setup, setSetup] = useState<EditorSetup | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [asking, setAsking] = useState(false)

  const load = useCallback(async () => {
    try {
      setSetup(await getEditorSetup())
      setFailure(null)
    } catch (error) {
      setFailure(errorMessage(error))
    }
  }, [])
  useEffect(() => void load(), [load, refresh])

  const isWorking = setup?.supported === true && setup.job?.running === true
  useEffect(() => {
    if (!isWorking) return
    const timer = setInterval(() => void load(), ASK_EVERY_MS)
    return () => clearInterval(timer)
  }, [isWorking, load])

  const change = async (ask: () => Promise<EditorSetup>) => {
    setAsking(true)
    try {
      setSetup(await ask())
      setFailure(null)
    } catch (error) {
      // What the page shows can be old: another page began something, or SessionBay was updated.
      await load()
      setFailure(errorMessage(error))
    } finally {
      setAsking(false)
    }
  }

  return {
    setup, failure, busy: asking || isWorking,
    install: (version: string) => change(() => installEditor(version)),
    repair: (version: string) => change(() => repairEditor(version)),
    uninstall: () => change(uninstallEditor),
    check: () => change(checkEditorUpdate),
    update: (offer: EditorOffer) => change(() => startEditorUpdate(offer)),
  }
}
