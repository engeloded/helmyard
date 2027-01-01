import * as fs from 'node:fs'

export const STATE_ENV = 'SESSIONBAY_E2E_STATE'
export const STORAGE_ENV = 'SESSIONBAY_E2E_STORAGE'

/** What the setup made, for the specs and the teardown. */
export interface E2EState {
  root: string
  /** The program under test. */
  bin: string
  /** All that the daemon and the command line get of an environment. */
  env: Record<string, string>
  home: string
  /** A folder for sessions to run in. */
  work: string
  /** The app's address for browsers, under the private name of the run's daemon. */
  baseURL: string
  /** The daemon's address for everything else. */
  apiURL: string
  /** The socket of the run's own tmux server. */
  socket: string
}

export function saveState(state: E2EState): void {
  fs.writeFileSync(process.env[STATE_ENV]!, JSON.stringify(state), { mode: 0o600 })
}

export function loadState(): E2EState {
  const file = process.env[STATE_ENV]
  if (!file || !fs.existsSync(file)) throw new Error('no state of a run: did the setup run?')
  return JSON.parse(fs.readFileSync(file, 'utf8')) as E2EState
}
