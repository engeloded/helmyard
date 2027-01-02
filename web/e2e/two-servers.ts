import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { config, makeRun } from './setup'

export const fixtureSSHPassword = 'made-up SSH password'
export const fixtureSSHFingerprint = 'SHA256:mock-server-key'

/** Two daemons, of which the first is connected to the second under the name my-vm. The helpers ask
 *  the one that was made last, so what the first needs of them is done in between. */
export async function twoServers(onFirst?: () => Promise<unknown>, connect = true, needsPassword = false) {
  const bin = fs.mkdtempSync(path.join(process.env.TMPDIR ?? '/tmp', 'sessionbay-ssh-'))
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
    fs.symlinkSync(there.state.bin, path.join(there.state.home, '.local/bin/sessionbay'))
    const env = Object.entries(there.state.env).map(([name, value]) => `'${name}=${value}'`).join(' ')
    const keys = path.join(there.state.home, '.ssh/authorized_keys')
    fs.writeFileSync(path.join(bin, 'ssh'), `#!/bin/sh
identity=
while [ "$1" != -- ]; do
  if [ "$1" = -i ]; then identity=$2; shift; fi
  shift
done
if [ -e '${bin}/off' ]; then
  sleep 2
  echo 'ssh: connect to host box port 22: Operation timed out' >&2
  exit 255
fi
echo $$ >> '${bin}/pids'
command=$3
if [ "$command" = sessionbay-connection-was-revoked ]; then
  public=$(ssh-keygen -y -f "$identity") || exit 255
  id=$(awk -v key="$public" 'BEGIN { split(key, fields, " "); key = fields[1] " " fields[2] } index($0, key " sessionbay-peer ") { print $(NF-1); exit }' '${keys}')
  if [ -z "$id" ]; then echo 'Permission denied (publickey).' >&2; exit 255; fi
  exec env -i ${env} '${there.state.bin}' bridge --peer "$id"
fi
if [ '${needsPassword}' = true ]; then
  if [ -z "$SSH_ASKPASS" ]; then echo 'Permission denied (password).' >&2; exit 255; fi
  trusted=$(export SSH_ASKPASS_PROMPT=confirm; exec "$SSH_ASKPASS" 'The server fingerprint is ${fixtureSSHFingerprint}. Continue connecting (yes/no/[fingerprint])? ')
  if [ "$trusted" != yes ]; then echo 'Host key verification failed.' >&2; exit 255; fi
  echo 'Use the test account password.' >&2
  if [ "$(exec "$SSH_ASKPASS" "me@box's password: ")" != '${fixtureSSHPassword}' ]; then
    echo 'Permission denied (password).' >&2
    exit 255
  fi
fi
exec env -i ${env} /bin/sh -c "$command"
`, { mode: 0o755 })
    if (connect) {
      cp.execFileSync(hub.state.bin, ['servers', 'add', '--use-my-ssh', '--name', 'my-vm', 'box'], { env: hub.state.env, stdio: 'pipe' })
    }
    return { hub, there, teardown, vpn }
  } catch (error) {
    await teardown()
    throw error
  }
}
