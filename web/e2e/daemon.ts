import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { saveState, type E2EState } from './state'

// The daemon of a run. It is found again by the record it writes of itself, so that a spec can
// stop and start it, and only ever this one is signalled.

const infoFile = (state: E2EState) => path.join(state.env.HELMYARD_DATA_DIR, 'daemon.json')

/** Whether the process that started then still runs: another one can have its number by now. */
function runs(pid: number, start: number): boolean {
  try {
    const stat = fs.readFileSync(`/proc/${pid}/stat`, 'utf8')
    const fields = stat.slice(stat.lastIndexOf(')') + 2).split(' ')
    return fields[0] !== 'Z' && Number(fields[19]) === start
  } catch {
    return false
  }
}

/** The process that the daemon's record names, if it runs. */
function daemonProcess(state: E2EState): { pid: number; start: number } | undefined {
  try {
    const named = JSON.parse(fs.readFileSync(infoFile(state), 'utf8')) as { pid: number; start: number }
    return runs(named.pid, named.start) ? named : undefined
  } catch {
    return undefined
  }
}

const sleep = (ms: number) => new Promise((done) => setTimeout(done, ms))

/** Starts the daemon and waits until it answers. Writes the state with the address it took.
 *  Without an address the configuration has to name one: the usual one can be the user's own. */
export async function startDaemon(state: E2EState, address: string): Promise<void> {
  const log = path.join(state.root, 'daemon.log')
  const out = fs.openSync(log, 'a')
  fs.rmSync(infoFile(state), { force: true })
  const child = cp.spawn(state.bin, address ? ['serve', '--addr', address] : ['serve'], { env: state.env, cwd: state.root, stdio: ['ignore', out, out], detached: true })
  fs.closeSync(out)
  let ended = false
  child.once('exit', () => (ended = true))
  child.unref()
  for (let attempt = 0; attempt < 100 && !ended; attempt += 1) {
    try {
      const info = JSON.parse(fs.readFileSync(infoFile(state), 'utf8')) as { address: string }
      const apiURL = `http://${info.address}`
      if ((await fetch(`${apiURL}/api/healthz`)).ok) {
        state.apiURL = apiURL
        saveState(state)
        return
      }
    } catch {
      /* not up yet */
    }
    await sleep(100)
  }
  if (!ended) child.kill('SIGKILL')
  throw new Error(`the daemon did not start:\n${fs.readFileSync(log, 'utf8')}`)
}

export async function stopDaemon(state: E2EState): Promise<void> {
  const daemon = daemonProcess(state)
  if (daemon === undefined) return
  const { pid, start } = daemon
  process.kill(pid, 'SIGTERM')
  // Until the process has ended: it removes its record before it gives up its data folder, and the
  // next daemon is refused until it has.
  for (let attempt = 0; attempt < 100; attempt += 1) {
    if (!runs(pid, start)) return
    await sleep(100)
  }
  process.kill(pid, 'SIGKILL')
}
