import { mkdtempSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { startBridge } from './bridge-client'

const stalledBridge = `import json, os, signal, sys, time
signal.signal(signal.SIGTERM, signal.SIG_IGN)
print(json.dumps({'switches': []}), flush=True)
launch = json.loads(sys.stdin.readline())
if os.read(3, 1) != b'R':
    raise RuntimeError('The owned browser fixture did not start')
print(json.dumps({'target': str(os.getpid()), 'sandbox': {'renderer': launch['browserPid']}}), flush=True)
while True:
    time.sleep(60)
`

const stalledBrowser = `import os, signal, time
signal.signal(signal.SIGTERM, signal.SIG_IGN)
os.write(4, b'R')
while True:
    time.sleep(60)
`

test('forced bridge teardown reaps both owned children', async () => {
  const python = process.env.SPLIT_PYTHON!
  const scratch = mkdtempSync(join(tmpdir(), 'bridge-cleanup-'))
  const entry = join(scratch, 'stalled-bridge.py')
  const chrome = join(scratch, 'stalled-browser')
  try {
    writeFileSync(entry, stalledBridge)
    writeFileSync(chrome, `#!${python}\n${stalledBrowser}`, { mode: 0o700 })
    const bridge = startBridge({ python, entry, chrome, scratch, checkpoint: scratch }, 300)
    let pids: number[] = []
    try {
      const ready = await bridge.ready
      pids = [Number(ready.target), ready.sandbox.renderer]
      expect(new Set(pids).size).toBe(2)
    } finally {
      const stopping = bridge.stop()
      expect(bridge.stop()).toBe(stopping)
      await expect(stopping).rejects.toThrow('Workspace cleanup required signals (Chromium ,SIGKILL, bridge ,SIGKILL)')
    }
    for (const pid of pids) {
      expect(pid).toBeGreaterThan(1)
      expect(() => process.kill(pid, 0)).toThrow(/ESRCH/)
    }
    expect(readdirSync(scratch).sort()).toEqual(['stalled-bridge.py', 'stalled-browser'])
  } finally {
    rmSync(scratch, { recursive: true, force: true })
  }
})

test('normal bridge teardown rejects an already-exited Chromium child with a nonzero code', async () => {
  const python = process.env.SPLIT_PYTHON!
  const scratch = mkdtempSync(join(tmpdir(), 'bridge-cleanup-'))
  const entry = join(scratch, 'draining-bridge.py')
  const chrome = join(scratch, 'exiting-browser')
  try {
    writeFileSync(entry, `import json, sys
print(json.dumps({'switches': []}), flush=True)
launch = json.loads(sys.stdin.readline())
print(json.dumps({'sandbox': {'renderer': launch['browserPid']}}), flush=True)
sys.stdin.read()
`)
    writeFileSync(chrome, `#!${python}\nimport sys\nsys.exit(23)\n`, { mode: 0o700 })
    const bridge = startBridge({ python, entry, chrome, scratch, checkpoint: scratch })
    try {
      const { sandbox: { renderer: pid } } = await bridge.ready
      expect(pid).toBeGreaterThan(1)
      await expect.poll(() => {
        try {
          process.kill(pid, 0)
          return null
        } catch (error) {
          return (error as NodeJS.ErrnoException).code
        }
      }).toBe('ESRCH')
    } finally {
      await expect(bridge.stop()).rejects.toThrow('The native Chromium fixture exited with code 23')
    }
    expect(readdirSync(scratch).sort()).toEqual(['draining-bridge.py', 'exiting-browser'])
  } finally {
    rmSync(scratch, { recursive: true, force: true })
  }
})
