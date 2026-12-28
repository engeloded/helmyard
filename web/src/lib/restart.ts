// How a page waits for a restart of the daemon that it asked for.

const ASK_EVERY_MS = 1000
const ASK_TIMEOUT_MS = 5000
/** Longer than the 70 s that the daemon may take to stop. */
const RESTART_TIMEOUT_MS = 90_000

const pause = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** Asks until the daemon that answers started at another time than `before`, and gives that answer.
 *  Gives null when it takes too long, or when `isGone` says that nobody waits any more.
 *  Where it is not known that a restart was asked for, good answers of the daemon of `before` for
 *  `staysMs` without a break end the wait: the last one is given, and its started_at says that it did not restart. */
export async function awaitRestart<T extends { started_at: string }>(before: string, ask: (signal: AbortSignal) => Promise<T>, isGone: () => boolean, staysMs = Infinity): Promise<T | null> {
  let since = Infinity
  let last: T | null = null
  const deadline = Date.now() + RESTART_TIMEOUT_MS
  while (!isGone() && Date.now() < deadline) {
    await pause(ASK_EVERY_MS)
    try {
      const now = await ask(AbortSignal.timeout(ASK_TIMEOUT_MS))
      if (isGone()) return null
      if (now.started_at !== before) return now
      since = Math.min(since, Date.now() - ASK_EVERY_MS)
      last = now
      if (Date.now() - since >= staysMs) return now
    } catch {
      // It is still away.
      since = Infinity
      last = null
    }
  }
  return !isGone() && staysMs < Infinity ? last : null
}
