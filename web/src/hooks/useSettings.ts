import { useCallback, useEffect, useRef, useState } from 'react'
import { applyConfig, getConfig, saveConfig, validateConfig } from '@/api/client'
import { APIError, type ConfigCheck, type ConfigFile, type ConfigProblem } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { awaitRestart } from '@/lib/restart'

const CHECK_DELAY_MS = 400
/** Such an answer is one of a proxy: the daemon is away already. */
const BAD_GATEWAY = 502

export interface Failure {
  message: string
  reason?: string
  problems?: ConfigProblem[]
}

const failureOf = (error: unknown): Failure =>
  error instanceof APIError ? { message: error.message, reason: error.body.reason, problems: error.body.problems } : { message: errorMessage(error) }

/** useSettings holds the configuration file as it was read and the text that the user makes of it. */
export function useSettings(onRestarted: (now: ConfigFile) => void) {
  const [looks, setLooks] = useState(0)
  const [file, setFile] = useState<ConfigFile | null>(null)
  const [text, setText] = useState('')
  const [checked, setChecked] = useState<{ text: string; check: ConfigCheck } | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const [saving, setSaving] = useState(false)
  /** The file as somebody else left it, while the user decides whose text counts. */
  const [theirs, setTheirs] = useState<ConfigFile | null>(null)
  const [restart, setRestart] = useState<'no' | 'waiting' | 'late'>('no')
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const adopt = useCallback((next: ConfigFile) => {
    setFile(next)
    setText(next.text)
    setTheirs(null)
    setFailure(null)
    setRestart('no')
  }, [])

  const load = useCallback(() => {
    setFailure(null)
    getConfig().then(
      (read) => !gone.current && adopt(read),
      (error: unknown) => !gone.current && setFailure(failureOf(error)),
    )
  }, [adopt])
  useEffect(load, [load])

  // What is shown now, for an answer to be held against: a card that restarts the daemon calls refresh from
  // before it wrote the file.
  const shown = useRef({ file, text })
  useEffect(() => {
    shown.current = { file, text }
  }, [file, text])

  /** As load, but text that was not saved gives way only when the user says so. */
  const reload = () => {
    setFailure(null)
    getConfig().then(
      (read) => {
        if (gone.current) return
        const { text } = shown.current
        if (text === '' || text === read.text) return adopt(read)
        setFile(read)
        setTheirs(read.withheld ? null : read)
        setRestart('no')
      },
      (error: unknown) => !gone.current && setFailure(failureOf(error)),
    )
  }

  /** Reads the file anew after a restart that something else asked for. Text that was not saved stays,
   *  and nothing is asked unless the file itself differs. */
  const refresh = () => {
    getConfig().then(
      (read) => {
        if (gone.current) return
        const { file, text } = shown.current
        if (read.text === file?.text) return setFile(read)
        // Text that nobody touched is not the user's own, and gives way without a question.
        if (text === file?.text) return adopt(read)
        reload()
      },
      () => {}, // the page has what it had
    )
  }

  const dirty = file !== null && text !== file.text
  const check = !file ? null : !dirty ? file : checked?.text === text ? checked.check : null

  useEffect(() => {
    if (!dirty) return
    let stale = false
    const timer = setTimeout(() => {
      validateConfig(text).then(
        (answer) => !stale && setChecked({ text, check: answer }),
        () => {}, // saving checks again, and says what is wrong
      )
    }, CHECK_DELAY_MS)
    return () => {
      stale = true
      clearTimeout(timer)
    }
  }, [dirty, text, looks])

  /** Has the text checked again, when something that it needs is there now. */
  const recheck = useCallback(() => setLooks((count) => count + 1), [])

  const change = (next: string) => {
    setText(next)
    setFailure(null)
  }

  /** Checks the text now. Gives null when it cannot be saved. */
  const review = async (): Promise<ConfigCheck | null> => {
    setSaving(true)
    setFailure(null)
    try {
      const answer = await validateConfig(text)
      setChecked({ text, check: answer })
      return answer.valid ? answer : null
    } catch (error) {
      setFailure(failureOf(error))
      return null
    } finally {
      setSaving(false)
    }
  }

  /** Gives the file as it was written, or null. */
  const save = async (): Promise<ConfigFile | null> => {
    if (!file) return null
    setSaving(true)
    setFailure(null)
    try {
      const saved = await saveConfig(text, file.revision)
      adopt(saved)
      return saved
    } catch (error) {
      const why = failureOf(error)
      if (why.reason === 'config_changed' || why.reason === 'config_withheld') {
        try {
          const now = await getConfig()
          // The text stays the user's; one that is withheld takes the place of the file at once.
          if (now.withheld) setFile(now)
          else setTheirs(now)
          return null
        } catch {
          // Then the first failure is what there is to say.
        }
      }
      setFailure(why)
      return null
    } finally {
      setSaving(false)
    }
  }

  const useTheirs = () => theirs && adopt(theirs)
  /** The next save then takes the place of their text. */
  const keepMine = () => {
    setFile(theirs)
    setTheirs(null)
  }

  const waitFor = async (before: string) => {
    const now = await awaitRestart(before, getConfig, () => gone.current)
    if (now) {
      adopt(now)
      setRestart('no')
      return onRestarted(now)
    }
    if (!gone.current) setRestart('late')
  }

  /** Restarts with what is saved. `of` is the file of a save that is not shown yet. */
  const apply = async (of: ConfigFile | null = file) => {
    if (!of) return
    setRestart('waiting')
    setFailure(null)
    let before = of.started_at
    try {
      const answer = await applyConfig(of.revision)
      before = answer.started_at
      if (!answer.restarting) {
        setRestart('no')
        return load()
      }
    } catch (error) {
      if (error instanceof APIError && error.status < BAD_GATEWAY) {
        const why = failureOf(error)
        // Somebody else saved meanwhile. What they saved is shown, and not applied unseen.
        const now = why.reason === 'config_changed' ? await getConfig().catch(() => null) : null
        if (gone.current) return
        setRestart('no')
        if (now && shown.current.text === shown.current.file?.text) adopt(now)
        else if (now) setTheirs(now)
        return setFailure(why)
      }
      // The restart may have cut the answer off.
    }
    await waitFor(before)
  }

  return { file, text, change, dirty, check, failure, saving, theirs, restart, load, reload, refresh, recheck, review, save, useTheirs, keepMine, apply }
}

export type Settings = ReturnType<typeof useSettings>
