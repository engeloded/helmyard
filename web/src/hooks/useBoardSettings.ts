import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { checkTaskSettings, getTaskSettings, saveTaskSettings, type BoardRead, type BoardSettings, type SettingsFault } from '@/api/tasks'
import { APIError } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'

/** How long after the last change the daemon is asked whether it is right. */
const CHECK_MS = 500

/** `again` says that the settings may be right: they could not be asked about, or not saved just now. */
export type Fault = SettingsFault & { again?: boolean }

const isRefusal = (failure: unknown) => failure instanceof APIError && ['settings_invalid', 'settings_missing'].includes(failure.body.reason ?? '')
const faultOf = (failure: unknown): Fault => ({
  again: !isRefusal(failure), key: failure instanceof APIError ? (failure.body.key ?? '') : '',
  message: errorMessage(failure),
})
const reasonOf = (failure: unknown) => (failure instanceof APIError ? failure.body.reason : undefined)

/** The settings of one board: what the file has, what was typed, and what is wrong with that. */
export function useBoardSettings({ project, id, origin }: BoardRead) {
  const board = useMemo(() => ({ project, id }), [project, id])
  // It gets longer once a repair of the settings tells where the board is. What is typed does not begin anew for it.
  const from = useRef(origin)
  from.current = origin
  const [file, setFile] = useState<BoardSettings | null>(null)
  const [text, setText] = useState('')
  const [loadError, setLoadError] = useState<string | null>(null)
  const [fault, setFault] = useState<Fault | null>(null)
  const [theirs, setTheirs] = useState<BoardSettings | null>(null)
  const [saving, setSaving] = useState(false)
  const dirty = file?.text != null && text !== file.text
  const gone = useRef(false)
  // Counts what was taken from the file, so that a late answer about an earlier state is left.
  const taken = useRef(0)
  useEffect(() => {
    gone.current = false
    return () => void (gone.current = true)
  }, [])

  const take = useCallback((next: BoardSettings) => {
    taken.current++
    setFile(next)
    setText(next.text ?? '')
    setFault(next.error)
    setTheirs(null)
  }, [])

  const load = useCallback(async () => {
    setLoadError(null)
    try {
      const next = await getTaskSettings(board)
      if (!gone.current) take(next)
    } catch (failure) {
      if (!gone.current) setLoadError(errorMessage(failure))
    }
  }, [board, take])
  useEffect(() => void load(), [load])

  const conflict = useCallback(async () => {
    const before = taken.current
    const isOld = () => gone.current || taken.current !== before
    try {
      const now = await getTaskSettings(board)
      if (!isOld()) setTheirs(now)
    } catch (failure) {
      if (!isOld()) setFault(faultOf(failure))
    }
  }, [board])

  // What is typed is checked once the typing stops. An answer for an older text does not count.
  const revision = file?.revision
  useEffect(() => {
    if (!dirty || theirs || saving || revision === undefined) return
    let old = false
    const timer = setTimeout(() => {
      checkTaskSettings({ ...board, origin: from.current }, text, revision).then(
        () => !old && setFault(null),
        (failure: unknown) => {
          if (old) return
          if (reasonOf(failure) === 'settings_changed') void conflict()
          else setFault(faultOf(failure))
        },
      )
    }, CHECK_MS)
    return () => {
      old = true
      clearTimeout(timer)
    }
  }, [board, text, revision, dirty, theirs, saving, conflict])

  const change = (next: string) => {
    setText(next)
    if (file && next === file.text) setFault(file.error)
  }

  /** Whether it was saved. */
  const save = async (): Promise<boolean> => {
    if (!file || saving) return false
    setSaving(true)
    try {
      const { revision: next } = await saveTaskSettings({ ...board, origin: from.current }, text, file.revision)
      if (!gone.current) take({ ...file, text, revision: next, error: null })
    } catch (failure) {
      if (!gone.current) {
        if (reasonOf(failure) === 'settings_changed') await conflict()
        else setFault(faultOf(failure))
        setSaving(false)
      }
      return false
    }
    if (!gone.current) {
      await load()
      setSaving(false)
    }
    return true
  }

  return {
    file, text, dirty, fault, theirs, saving, loadError, change, load, save,
    discard: () => file && take(file),
    useTheirs: () => theirs && take(theirs),
    /** The next save replaces what is there now. */
    keepMine: () => {
      if (!theirs) return
      setFile(theirs)
      setTheirs(null)
    },
  }
}

export type BoardSettingsState = ReturnType<typeof useBoardSettings>
