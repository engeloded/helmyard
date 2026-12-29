import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { config, makeRun } from './setup'

/** Two daemons, of which the first is connected to the second under the name my-vm. The helpers ask
 *  the one that was made last, so what the first needs of them is done in between. */
export async function twoServers(onFirst?: () => Promise<unknown>) {
  const bin = fs.mkdtempSync(path.join(process.env.TMPDIR ?? '/tmp', 'helmyard-ssh-'))
  const hub = await makeRun(() => config(), { PATH: `${bin}:/usr/local/bin:/usr/bin:/bin` })
  // The VPN: when it goes off, nothing ends the connection, and nothing comes through it any more.
  const vpn = {
    off: () => {
      fs.writeFileSync(path.join(bin, 'off'), '')
      for (const pid of fs.readFileSync(path.join(bin, 'pids'), 'utf8').trim().split('\n').map(Number)) {
        try {
          process.kill(-pid, 'SIGSTOP') // the hub gives each a group of its own
        } catch {
          // an earlier connection, which has ended
        }
      }
    },
    on: () => fs.rmSync(path.join(bin, 'off')),
  }
  let second: Awaited<ReturnType<typeof makeRun>> | undefined
  const teardown = async () => {
    await second?.teardown()
    await hub.teardown()
    fs.rmSync(bin, { recursive: true, force: true })
  }
  try {
    await onFirst?.()
    const there = await makeRun(() => config())
    second = there
    fs.mkdirSync(path.join(there.state.home, '.local/bin'), { recursive: true })
    fs.symlinkSync(there.state.bin, path.join(there.state.home, '.local/bin/helmyard'))
    const env = Object.entries(there.state.env).map(([name, value]) => `'${name}=${value}'`).join(' ')
    fs.writeFileSync(path.join(bin, 'ssh'), `#!/bin/sh\nwhile [ "$1" != -- ]; do shift; done\nif [ -e '${bin}/off' ]; then sleep 2; echo 'ssh: connect to host box port 22: Operation timed out' >&2; exit 255; fi\necho $$ >> '${bin}/pids'\nexec env -i ${env} /bin/sh -c "$3"\n`, { mode: 0o755 })
    cp.execFileSync(hub.state.bin, ['servers', 'add', '--use-my-ssh', '--name', 'my-vm', 'box'], { env: hub.state.env, stdio: 'pipe' })
    return { hub, there, teardown, vpn }
  } catch (error) {
    await teardown()
    throw error
  }
}
