import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import { closeSync, mkdtempSync, openSync, rmSync } from 'node:fs'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import type { Duplex } from 'node:stream'
import { setTimeout as delay } from 'node:timers/promises'
import type { ViewerCommand } from './viewer'

export type SandboxProof = { url: string; renderer: number }
type Exit = [number | null, NodeJS.Signals | null]

type Options = { python: string; entry: string; chrome: string; scratch: string; checkpoint: string }

function watch(child: ChildProcess) {
  // 'exit' reports that Node reaped its actual child, independent of held-open stdio.
  const exit = once(child, 'exit') as Promise<Exit>
  void exit.catch(() => {}) // Startup or teardown observes any spawn error.
  return { child, exit }
}

async function waitForExit(exit: Promise<Exit>, timeout: number) {
  const deadline = new AbortController()
  try {
    return await Promise.race([exit, delay(timeout, null, { signal: deadline.signal })])
  } finally {
    deadline.abort()
  }
}

async function reap({ child, exit }: ReturnType<typeof watch>, timeout: number) {
  const natural = await waitForExit(exit, timeout)
  if (natural) return { exit: natural, forced: false }
  child.kill('SIGTERM')
  const terminated = await waitForExit(exit, timeout)
  if (terminated) return { exit: terminated, forced: true }
  child.kill('SIGKILL')
  return { exit: await exit, forced: true }
}

function debuggerStream(child: ChildProcess, fd: number) {
  const stream = child.stdio[fd] as Duplex
  // Either end may shut down while the other still has an in-flight debugger write.
  stream.on('error', () => {})
  return stream
}

function startChrome(options: Options, profile: string, switches: string[]) {
  const log = openSync(join(profile, 'native.log'), 'w', 0o600)
  try {
    return watch(spawn(options.chrome, [
      '--headless', '--remote-debugging-pipe', '--user-data-dir=' + profile,
      '--disable-background-networking', '--no-first-run', '--no-default-browser-check',
      '--use-mock-keychain', ...switches, 'about:blank',
    ], {
      env: { HOME: profile, PATH: '/usr/bin:/bin', TMPDIR: profile },
      stdio: ['ignore', log, log, 'pipe', 'pipe'],
    }))
  } finally {
    closeSync(log)
  }
}

export function startBridge(options: Options, timeout = 5000) {
  const profile = mkdtempSync(join(options.scratch, 'chrome-'))
  const child = spawn(options.python, [options.entry, profile], {
    env: { PYTHONPATH: options.checkpoint, PATH: '/usr/bin:/bin', PYTHONDONTWRITEBYTECODE: '1' },
    stdio: ['pipe', 'pipe', 'inherit', 'pipe', 'pipe'],
  })
  const bridge = watch(child)
  const bridgeInput = debuggerStream(child, 3)
  const bridgeOutput = debuggerStream(child, 4)
  const commands = child.stdin!
  commands.on('error', () => {}) // The protocol reader reports EOF if the bridge exits early.
  const lines = createInterface({ input: child.stdout! })[Symbol.asyncIterator]()
  let native: ReturnType<typeof startChrome> | undefined
  let nativeInput: Duplex | undefined
  let nativeOutput: Duplex | undefined
  let shutdown: Promise<void> | undefined

  async function read<T>(): Promise<T> {
    const line = await lines.next()
    if (line.done) throw new Error('The Chromium fixture bridge exited before replying')
    return JSON.parse(line.value)
  }

  const ready = read<{ switches: string[] }>().then(({ switches }) => {
    if (shutdown) throw new Error('The Chromium fixture bridge stopped before launch')
    native = startChrome(options, profile, switches)
    nativeInput = debuggerStream(native.child, 3)
    nativeOutput = debuggerStream(native.child, 4)
    bridgeOutput.pipe(nativeInput)
    nativeOutput.pipe(bridgeInput)
    commands.write(JSON.stringify({ browserPid: native.child.pid }) + '\n')
    return read<{ first: string; second: string; target: string; sandbox: SandboxProof }>()
  })
  void ready.catch(() => {}) // The test may still be opening the workspace when startup fails.

  let last: Promise<unknown> = ready
  function request<T>(command: ViewerCommand | { kind: 'status' | 'linkedSandbox' }): Promise<T> {
    const next = last.then(() => {
      if (shutdown) throw new Error('The Chromium fixture bridge is stopping')
      commands.write(JSON.stringify(command) + '\n')
      return read<T>()
    })
    last = next
    return next
  }

  async function close() {
    commands.end()
    // Let an in-flight command finish. The bridge's fd 4 normally closes the browser's pipe.
    let browserResult: Awaited<ReturnType<typeof reap>> | undefined
    let bridgeResult: Awaited<ReturnType<typeof reap>>
    try {
      try {
        await waitForExit(bridge.exit, timeout)
      } finally {
        nativeInput?.end()
        if (native) browserResult = await reap(native, timeout)
      }
    } finally {
      try {
        bridgeResult = await reap(bridge, timeout)
      } finally {
        nativeInput?.destroy()
        nativeOutput?.destroy()
        bridgeInput.destroy()
        bridgeOutput.destroy()
        rmSync(profile, { recursive: true, force: true })
      }
    }
    if (browserResult?.forced || bridgeResult.forced) {
      throw new Error(`Workspace cleanup required signals (Chromium ${browserResult?.exit}, bridge ${bridgeResult.exit})`)
    }
    if (browserResult) {
      const [code, signal] = browserResult.exit
      if (code !== 0 || signal !== null) {
        throw new Error(`The native Chromium fixture exited with ${signal ? `signal ${signal}` : `code ${code}`}`)
      }
    }
    if (bridgeResult.exit[0] !== 0 || bridgeResult.exit[1]) {
      throw new Error(`The Chromium fixture bridge exited with ${bridgeResult.exit}`)
    }
  }

  // One worker owns both process handles and serializes all attempts to close them.
  return { ready, request, stop: () => shutdown ??= close() }
}
