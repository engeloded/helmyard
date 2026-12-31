import * as fs from 'node:fs'
import * as path from 'node:path'

// A tailscale for the browser tests, as internal/tailscale/tailscaletest has for the Go ones. No run may
// start the real one: the machine of a developer can have it signed in and in use.

export const TAILNET_NAME = 'my-machine.tail1234.ts.net'

export const SIGNED_OUT = JSON.stringify({ BackendState: 'NeedsLogin' })
// No address in the network, so that the daemon's check of an address connects to nothing.
export const SIGNED_IN = JSON.stringify({ BackendState: 'Running', Self: { DNSName: `${TAILNET_NAME}.`, TailscaleIPs: [] }, CertDomains: [TAILNET_NAME] })

/** It keeps what the real one would in its own folder, and ends with an error at every command that
 *  SessionBay has no need of. */
const SCRIPT = `#!/bin/sh
cd "$(dirname "$0")" || exit 9
echo "$*" >>calls
case "$*" in
"status --json --peers=false") cat status ;;
"serve status --json")
	[ -e serve ] && { cat serve; exit; }
	tcp=; web=
	for one in at-*; do
		[ -e "$one" ] || continue
		port=\${one#at-}
		tcp="$tcp\${tcp:+,}\\"$port\\":{\\"HTTPS\\":true}"
		web="$web\${web:+,}\\"${TAILNET_NAME}:$port\\":{\\"Handlers\\":{\\"/\\":{\\"Proxy\\":\\"$(cat "$one")\\"}}}"
	done
	echo "{\\"TCP\\":{$tcp},\\"Web\\":{$web}}" ;;
"serve --bg --yes --https="*" http://127.0.0.1:"*)
	[ -e deny ] && { echo "error: Access denied: serve config denied" >&2; exit 1; }
	port=\${4#--https=}
	printf %s "$5" >"at-$port" ;;
"serve --yes --https="*" off")
	[ -e deny ] && { echo "error: Access denied: serve config denied" >&2; exit 1; }
	port=\${3#--https=}
	rm "at-$port" ;;
*) echo "the fake does not know: $*" >&2; exit 8 ;;
esac
`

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

/** Makes the fake in the folder of a run, signed out, and gives each PATH with its folder in front.
 *  Throws rather than let a daemon start that would find another tailscale. The daemon looks on
 *  its PATH before anywhere else. */
export function withFakeTailscale<T extends Record<string, string>>(root: string, env: T, names: (keyof T & string)[]): T {
  const folder = path.join(root, 'tailscale')
  fs.mkdirSync(folder, { mode: 0o700 })
  const program = path.join(folder, 'tailscale')
  fs.writeFileSync(program, SCRIPT, { mode: 0o755 })
  fs.writeFileSync(path.join(folder, 'status'), SIGNED_OUT)
  const out = { ...env, ...Object.fromEntries(names.map((name) => [name, [folder, env[name]].filter(Boolean).join(path.delimiter)])) }
  for (const name of names) {
    if (found('tailscale', out[name]) !== program) throw new Error(`the fake tailscale is not the first one on ${name}`)
  }
  return out
}

/** What the fake of a run answers and has been told, by the run's folder. */
export function tailscaleOf(root: string) {
  const file = (name: string) => path.join(root, 'tailscale', name)
  return {
    /** "status", "serve" for the whole of what is served, or "deny" to let nothing be changed. */
    write: (name: 'status' | 'serve' | 'deny' | `at-${number}`, text = '') => fs.writeFileSync(file(name), text),
    forget: (name: 'serve' | 'deny' | `at-${number}`) => fs.rmSync(file(name), { force: true }),
    /** What is served at a port, "" for nothing. */
    at: (port: number) => (fs.existsSync(file(`at-${port}`)) ? fs.readFileSync(file(`at-${port}`), 'utf8') : ''),
  }
}
