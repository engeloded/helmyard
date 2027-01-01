import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { saveState, type E2EState } from './state'

// The daemon of a run. It is found again by the record it writes of itself, so that a spec can
// stop and start it, and only ever this one is signalled.

const infoFile = (state: E2EState) => path.join(state.env.SESSIONBAY_DATA_DIR, 'daemon.json')

interface Running {
  pid: number
  start: number
}

/** Whether that process still runs, and not another one that has its number by now. */
function runs({ pid, start }: Running): boolean {
  try {
    const stat = fs.readFileSync(`/proc/${pid}/stat`, 'utf8')
    const fields = stat.slice(stat.lastIndexOf(')') + 2).split(' ')
    return fields[0] !== 'Z' && Number(fields[19]) === start
  } catch {
    return false
  }
}

/** The process that the daemon's record names, while it runs. */
function daemonProcess(state: E2EState): Running | undefined {
  try {
    const record = JSON.parse(fs.readFileSync(infoFile(state), 'utf8')) as Running
    return runs(record) ? record : undefined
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

/** Stops the daemon and waits for its process to end. It takes its record away before it gives back
 *  the ledger, and until then another one cannot start. */
export async function stopDaemon(state: E2EState): Promise<void> {
  const daemon = daemonProcess(state)
  if (!daemon) return
  process.kill(daemon.pid, 'SIGTERM')
  for (let attempt = 0; attempt < 100; attempt += 1) {
    if (!runs(daemon)) return
    await sleep(100)
  }
  process.kill(daemon.pid, 'SIGKILL')
}
