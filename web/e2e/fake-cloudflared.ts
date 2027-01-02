import * as fs from 'node:fs'
import * as path from 'node:path'

// A cloudflared and a systemctl for the browser tests, as internal/cloudflared/cloudflaredtest has for the
// Go ones. No run may start the real ones: the machine of a developer can have tunnels and services in use.

const ID = '11111111-2222-4333-8444-555555555555'

/** It keeps what Cloudflare would in its own folder, and ends with an error at every command that SessionBay
 *  has no need of. */
const CLOUDFLARED = `#!/bin/sh
here=$(dirname "$0")
echo "$*" >>"$here/calls"
[ "$1 $2 $4" = "tunnel --config --origincert" ] && [ -s "$3" ] && [ -s "$5" ] || { echo "the fake does not know: $*" >&2; exit 8; }
shift 5
case "$*" in
"create --credentials-file "*" --output json sessionbay-"*)
	[ -e "$3" ] && { echo "$3 already exists" >&2; exit 1; }
	echo '{"TunnelSecret":"made-up"}' >"$3"
	echo "$6" >"$here/tunnel"
	printf '{"id":"${ID}","name":"%s"}\\n' "$6" ;;
"route dns ${ID} "*)
	[ -e "$here/dns-$4" ] && { echo "$4 is already configured to route to your tunnel" >&2; exit 0; }
	echo ${ID} >"$here/dns-$4"
	echo "INF Added CNAME $4 which will route to this tunnel" >&2 ;;
"delete -f ${ID}" | "delete -f sessionbay-"*)
	[ -e "$here/tunnel" ] || { echo "Tunnel ${ID} has already been deleted" >&2; exit 1; }
	rm "$here/tunnel" ;;
*) echo "the fake does not know: $*" >&2; exit 8 ;;
esac
`

/** It says that systemd runs, so that the way can be set up this far, and does nothing at all. */
const SYSTEMCTL = `#!/bin/sh
echo "$*" >>"$(dirname "$0")/calls"
case "$*" in
"is-system-running" | "--user is-system-running") echo running ;;
*) exit 1 ;;
esac
`

const SYSTEM = ['/usr', '/bin', '/sbin']
const isSystem = (file: string) => SYSTEM.some((folder) => file === folder || file.startsWith(`${folder}/`))

/** Where the program of a PATH is, as the daemon looks for it. */
function found(program: string, searched: string): string | undefined {
  return searched
    .split(path.delimiter)
    .map((folder) => path.resolve(folder, program))
    .find((file) => {
      const stat = fs.statSync(file, { throwIfNoEntry: false })
      return stat?.isFile() && (stat.mode & 0o111) !== 0
    })
}

function install(root: string, folder: string, name: string, script: string): string {
  const made = path.join(root, folder)
  fs.mkdirSync(made, { mode: 0o700 })
  fs.writeFileSync(path.join(made, name), script, { mode: 0o755 })
  return made
}

/** The folder before those of the system and behind those that a spec put there, which have their own fake. */
function beforeSystem(searched: string, folder: string): string {
  const folders = searched.split(path.delimiter).filter(Boolean)
  const at = folders.findIndex(isSystem)
  folders.splice(at < 0 ? folders.length : at, 0, folder)
  return folders.join(path.delimiter)
}

/** Makes both fakes in the folder of a run, and gives each PATH with them. Throws rather than let a daemon
 *  start that would find another cloudflared or the systemctl of the system, or a HOME that is not the run's
 *  own: the certificate of a domain is looked for there. */
export function withFakeCloudflared<T extends Record<string, string>>(root: string, env: T, names: (keyof T & string)[]): T {
  const home = path.relative(root, env.HOME ?? '')
  if (!home || home.startsWith('..') || path.isAbsolute(home)) throw new Error('the HOME of a run is not in its own folder')
  const cloudflared = install(root, 'cloudflared', 'cloudflared', CLOUDFLARED)
  const systemd = install(root, 'systemd', 'systemctl', SYSTEMCTL)
  const searched = (name: keyof T & string) => [cloudflared, beforeSystem(env[name] ?? '', systemd)].join(path.delimiter)
  const out = { ...env, ...Object.fromEntries(names.map((name) => [name, searched(name)])) }
  for (const name of names) {
    if (found('cloudflared', out[name]) !== path.join(cloudflared, 'cloudflared')) throw new Error(`the fake cloudflared is not the first one on ${name}`)
    const systemctl = found('systemctl', out[name])
    if (!systemctl || isSystem(fs.realpathSync(systemctl))) throw new Error(`${name} reaches the systemctl of the system`)
  }
  return out
}

/** What the fakes of a run have been told, and the certificate of its HOME, by the run's folder. */
export function cloudflaredOf(root: string) {
  const cert = path.join(root, 'home', '.cloudflared', 'cert.pem')
  const calls = (folder: string) => {
    const file = path.join(root, folder, 'calls')
    return fs.existsSync(file) ? fs.readFileSync(file, 'utf8').split('\n').filter(Boolean) : []
  }
  return {
    cert,
    signIn: () => {
      fs.mkdirSync(path.dirname(cert), { recursive: true, mode: 0o700 })
      fs.writeFileSync(cert, 'made up', { mode: 0o600 })
    },
    signOut: () => fs.rmSync(cert, { force: true }),
    calls: () => calls('cloudflared'),
    systemctl: () => calls('systemd'),
  }
}
