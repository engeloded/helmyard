import { useCallback, useEffect, useRef, useState } from 'react'
import { applyConfig, finishSetup, getConfig, getSetup, saveConfig, validateConfig } from '@/api/client'
import type { SetupInfo, SetupSettings } from '@/api/setup'
import { APIError, type ConfigFile, type ConfigProblem } from '@/api/types'
import { errorMessage } from '@/lib/errorMessage'
import { readListen } from '@/lib/listen'
import { applyDraft, defaultFor, draftOf, withoutTickets, type Draft } from '@/lib/setupText'

const ASK_EVERY_MS = 1000
const ASK_TIMEOUT_MS = 5000
const RESTART_TIMEOUT_MS = 60_000
/** Such an answer is one of a proxy: the daemon is away already. */
const BAD_GATEWAY = 502

/** How the save went on: done, or what the user does or waits for. */
export type Outcome = { kind: 'restarting' } | { kind: 'late' } | { kind: 'by-hand'; how: string } | { kind: 'moved'; port: string }

const saidBy = (problems: ConfigProblem[]) => problems.map((p) => `${p.path ? `${p.path}: ` : ''}${p.reason}`).join(' ')

const pause = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** useSetup reads what the setup starts from and saves what the user made of it. */
export function useSetup(onDone: () => void, onSkip: () => void) {
  const [info, setInfo] = useState<SetupInfo | null>(null)
  const [file, setFile] = useState<ConfigFile | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [failure, setFailure] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [outcome, setOutcome] = useState<Outcome | null>(null)
  const gone = useRef(false)

  const load = useCallback(async () => {
    setFailure(null)
    try {
      const [nextInfo, nextFile] = await Promise.all([getSetup(), getConfig()])
      if (gone.current) return
      setInfo(nextInfo)
      setFile(nextFile)
      setDraft((was) => was ?? (nextFile.settings ? draftOf(nextFile.settings as SetupSettings, nextFile.fields, defaultFor(nextFile.settings as SetupSettings, nextInfo, nextFile.text)) : null))
    } catch (error) {
      if (!gone.current) setFailure(errorMessage(error))
    }
  }, [])
  useEffect(() => {
    gone.current = false
    void load()
    return () => {
      gone.current = true
    }
  }, [load])

  const settings = (file?.settings ?? null) as SetupSettings | null

  const waitFor = async (before: string) => {
    const deadline = Date.now() + RESTART_TIMEOUT_MS
    while (!gone.current && Date.now() < deadline) {
      await pause(ASK_EVERY_MS)
      try {
        const now = await getConfig(AbortSignal.timeout(ASK_TIMEOUT_MS))
        if (!gone.current && now.started_at !== before) return onDone()
      } catch {
        // It is still away.
      }
    }
    if (!gone.current) setOutcome({ kind: 'late' })
  }

  const restart = async (saved: ConfigFile, port: string) => {
    const isMoving = port !== readListen(info!.listen.address).port
    setOutcome({ kind: 'restarting' })
    try {
      const { restarting } = await applyConfig(saved.revision)
      if (!restarting) return onDone()
    } catch (error) {
      if (error instanceof APIError && error.status < BAD_GATEWAY) {
        setOutcome(null)
        throw error
      }
      // The restart may have cut the answer off.
    }
    // This page's own address ends with the old port, so there is nothing to wait for.
    if (isMoving) setOutcome({ kind: 'moved', port })
    else await waitFor(saved.started_at)
  }

  const bringInForce = async (saved: ConfigFile) => {
    if (!saved.restart.available) return setOutcome({ kind: 'by-hand', how: saved.restart.how ?? '' })
    await restart(saved, info!.listen.by === '' ? draft!.listen.port : readListen(info!.listen.address).port)
  }

  /** Saves and restarts, or only leaves the setup when nothing changed. */
  const finish = async () => {
    if (!file || !settings || !draft || !info) return
    setSaving(true)
    setFailure(null)
    try {
      const { text, changes } = applyDraft(file.text, settings, draft, info)
      if (changes.length === 0) {
        await finishSetup()
        // An earlier try saved the file, but the daemon could not restart then.
        return file.restart.needed ? await bringInForce(file) : onDone()
      }
      const check = await validateConfig(text)
      if (!check.valid) {
        setFailure(saidBy(check.problems))
        return
      }
      const saved = await saveConfig(text, file.revision)
      setFile(saved)
      await finishSetup()
      if (!saved.restart.needed) return onDone()
      await bringInForce(saved)
    } catch (error) {
      if (gone.current) return
      const changed = error instanceof APIError && error.body.reason === 'config_changed'
      setFailure(changed ? 'The configuration was changed since you opened this. It was read again: look at it, then save once more.' : errorMessage(error))
      if (changed) {
        const now = await getConfig().catch(() => null)
        if (now && !gone.current) setFile(now)
      }
    } finally {
      if (!gone.current) setSaving(false)
    }
  }

  /** Whether the daemon takes what is chosen so far, with or without the tickets. Else the failure says why. */
  const check = async (hasTickets: boolean) => {
    if (!file || !settings || !draft || !info) return false
    setSaving(true)
    setFailure(null)
    try {
      const answer = await validateConfig(applyDraft(file.text, settings, hasTickets ? draft : withoutTickets(draft, settings), info).text)
      if (!gone.current && !answer.valid) setFailure(saidBy(answer.problems))
      return answer.valid
    } catch (error) {
      if (!gone.current) setFailure(errorMessage(error))
      return false
    } finally {
      if (!gone.current) setSaving(false)
    }
  }

  const skip = async () => {
    try {
      await finishSetup()
    } catch {
      // Then it is offered again, and the user leaves it all the same.
    }
    onSkip()
  }

  return { info, file, settings, draft, setDraft, failure, saving, outcome, load, check, finish, skip }
}
