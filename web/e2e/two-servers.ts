import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { config, makeRun } from './setup'

/** Two daemons, of which the first is connected to the second under the name my-vm. The helpers ask
 *  the one that was made last, so what the first needs of them is done in between. */
export async function twoServers(onFirst?: () => Promise<unknown>) {
  const bin = fs.mkdtempSync(path.join(process.env.TMPDIR ?? '/tmp', 'helmyard-ssh-'))
  const hub = await makeRun(() => config(), { PATH: `${bin}:/usr/local/bin:/usr/bin:/bin` })
  await onFirst?.()
  const there = await makeRun(() => config())
  const teardown = async () => {
    await there.teardown()
    await hub.teardown()
    fs.rmSync(bin, { recursive: true, force: true })
  }
  try {
    fs.mkdirSync(path.join(there.state.home, '.local/bin'), { recursive: true })
    fs.symlinkSync(there.state.bin, path.join(there.state.home, '.local/bin/helmyard'))
    const env = Object.entries(there.state.env).map(([name, value]) => `'${name}=${value}'`).join(' ')
    fs.writeFileSync(path.join(bin, 'ssh'), `#!/bin/sh\nwhile [ "$1" != -- ]; do shift; done\nexec env -i ${env} /bin/sh -c "$3"\n`, { mode: 0o755 })
    cp.execFileSync(hub.state.bin, ['servers', 'add', '--use-my-ssh', '--name', 'my-vm', 'box'], { env: hub.state.env, stdio: 'pipe' })
  } catch (error) {
    await teardown()
    throw error
  }
  return { hub, there, teardown }
}
