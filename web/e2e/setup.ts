import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as os from 'node:os'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { startDaemon, stopDaemon } from './daemon'
import { withFakeCloudflared } from './fake-cloudflared'
import { withFakeTailscale } from './fake-tailscale'
import { STATE_ENV, STORAGE_ENV, saveState, type E2EState } from './state'

// One daemon for the whole run, in a folder of its own: its own HOME, data, configuration and tmux
// socket. What it and its agents get of the environment is the short list below, never the
// caller's, so that no run reaches the user's own sessions.

const E2E_DIR = path.dirname(fileURLToPath(import.meta.url))
const PATH_OF_RUN = '/usr/local/bin:/usr/bin:/bin'

export function config(): string {
  const agent = (name: string, harness: string, mode: string, script = 'fake-agent.py') =>
    `  ${name}: { harness: ${harness}, command: [python3, ${JSON.stringify(path.join(E2E_DIR, script))}, ${mode}] }`
  return [
    'agents:',
    agent('claude', 'claude', 'claude'),
    agent('codex', 'codex', 'codex'),
    agent('shell', 'claude', 'shell'),
    ...['claude', 'codex'].flatMap((kind) => [
      agent(`${kind}-talk`, kind, kind, 'fake-talk.py'),
      agent(`${kind}-asks`, kind, `${kind}, asks`, 'fake-talk.py'),
    ]),
    agent('claude-asks-repository', 'claude', 'claude, asks, repository', 'fake-talk.py'),
    agent('codex-asks-limit', 'codex', 'codex, asks, limit', 'fake-talk.py'),
    agent('claude-asks-framed', 'claude', 'claude, asks, framed', 'fake-talk.py'),
    agent('claude-asks-inline', 'claude', 'claude, asks, inline', 'fake-talk.py'),
    agent('claude-asks-account-switch', 'claude', 'claude, asks, account-switch', 'fake-talk.py'),
    'default_agent: shell',
    // SESSIONBAY_E2E_VIEW=tmux runs the specs against tmux's view of a terminal, the way back.
    ...(process.env.SESSIONBAY_E2E_VIEW === 'tmux' ? ['terminal: { view: tmux }'] : []),
    '',
  ].join('\n')
}

/** Programs with the names of the real ones, which no run may start: the daemon asks them which
 *  commands and models they have. It reads the commands off a program's screen only once for each
 *  build of it, so it starts with what it would remember of these. */
function fakePrograms(root: string, data: string): string {
  const bin = path.join(root, 'fakes')
  fs.mkdirSync(bin, { mode: 0o700 })
  const model = path.join(E2E_DIR, 'fake-model.py')
  const builtin = JSON.parse(cp.execFileSync('python3', [model, 'builtin']).toString()) as Record<string, Record<string, string>>
  const remembered = Object.entries(builtin).map(([name, commands]) => {
    const file = path.join(bin, name)
    fs.writeFileSync(file, `#!/bin/sh\nexec python3 ${JSON.stringify(model)} ask ${name}\n`, { mode: 0o755 })
    const { size, mtimeNs } = fs.statSync(file, { bigint: true })
    return [name, { program: `${file} ${size} ${mtimeNs}`, commands: Object.entries(commands).map(([command, description]) => ({ name: command, description })) }]
  })
  // It answers from a file in the run's folder, which a spec writes. Nothing is asked unless one turns GitHub on.
  const gh = `#!/bin/sh\nexec python3 ${JSON.stringify(path.join(E2E_DIR, 'fake-gh.py'))} ${JSON.stringify(path.join(root, 'github.json'))}\n`
  fs.writeFileSync(path.join(bin, 'gh'), gh, { mode: 0o755 })
  fs.writeFileSync(path.join(data, 'builtin-commands.json'), JSON.stringify(Object.fromEntries(remembered)), { mode: 0o600 })
  return bin
}

/** Posts a code as the app's page does. Node itself may not resolve names below localhost, as
 *  browsers do, so the connection goes to the daemon's address. */
function postCode(state: E2EState, code: string): Promise<http.IncomingMessage> {
  return new Promise((done, fail) => {
    const headers = { 'Content-Type': 'application/json', Host: new URL(state.baseURL).host, Origin: state.baseURL }
    const request = http.request(`${state.apiURL}/api/login`, { method: 'POST', headers }, (answer) => {
      answer.resume()
      done(answer)
    })
    request.once('error', fail)
    request.end(JSON.stringify({ code }))
  })
}

/** Logs a browser in as a user does: with the link from the command line, which also tells the
 *  address for browsers. */
async function login(state: E2EState) {
  const { code, links } = JSON.parse(cp.execFileSync(state.bin, ['login', '--json'], { env: state.env }).toString()) as {
    code: string
    links: string[]
  }
  state.baseURL = new URL(links[0]).origin
  saveState(state)
  const answer = await postCode(state, code)
  if (answer.statusCode !== 204) throw new Error(`login: ${answer.statusCode}`)
  const [name, value] = answer.headers['set-cookie']![0].split(';')[0].split('=')
  const cookie = { name, value, domain: new URL(state.baseURL).hostname, path: '/', expires: -1, httpOnly: true, secure: false, sameSite: 'Strict' as const }
  return { cookies: [cookie], origins: [] }
}

/** A daemon of its own, in a new folder, logged in as a browser. `configure` gets that folder
 *  and returns the configuration; `extraEnv` is added to the daemon's short environment, and `programs` is a folder of
 *  further fakes. */
export async function makeRun(configure: (root: string) => string, extraEnv: Record<string, string> = {}, programs = '') {
  const bin = process.env.SESSIONBAY_E2E_BIN ?? path.resolve(E2E_DIR, '../../bin/sessionbay')
  if (!fs.existsSync(bin)) throw new Error(`no program at ${bin}: run "make build" first`)

  // Keep the prefix short to leave room for the tmux socket under TMPDIR.
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'hy-e2e-')))
  const dir = (name: string) => {
    const made = path.join(root, name)
    fs.mkdirSync(made, { mode: 0o700 })
    return made
  }
  const home = dir('home')
  const configFile = path.join(root, 'config.yaml')
  fs.writeFileSync(configFile, configure(root))
  const data = dir('data')
  const wanted = {
    PATH: PATH_OF_RUN,
    HOME: home,
    SHELL: '/bin/bash',
    LANG: 'C.UTF-8',
    TERM: 'xterm-256color',
    HISTFILE: '/dev/null',
    TMPDIR: root,
    SESSIONBAY_DATA_DIR: data,
    SESSIONBAY_CONFIG: configFile,
    SESSIONBAY_TMUX_DIR: dir('tmux'),
    SESSIONBAY_SESSION_PATH: [programs, fakePrograms(root, data), PATH_OF_RUN].filter(Boolean).join(':'),
    ...extraEnv,
  }
  // Also in front of a PATH that a spec gives itself.
  const paths: ('PATH' | 'SESSIONBAY_SESSION_PATH')[] = ['PATH', 'SESSIONBAY_SESSION_PATH']
  const env = withFakeCloudflared(root, withFakeTailscale(root, wanted, paths), paths)
  const state: E2EState = { root, bin, env, home, work: dir('work'), baseURL: '', apiURL: '', socket: path.join(env.SESSIONBAY_TMUX_DIR, 'tmux.sock') }
  const stateFile = path.join(root, 'state.json')
  const before = process.env[STATE_ENV]
  process.env[STATE_ENV] = stateFile

  const teardown = async () => {
    try {
      await stopDaemon(state)
      // Only the server on this run's own socket.
      cp.spawnSync('tmux', ['-S', state.socket, 'kill-server'], { env, stdio: 'ignore' })
    } finally {
      // The specs after this one in the same worker go on with the run that was there before.
      if (process.env[STATE_ENV] === stateFile) {
        if (before === undefined) delete process.env[STATE_ENV]
        else process.env[STATE_ENV] = before
      }
      // The server's shells are still ending, and write their history as they do.
      fs.rmSync(root, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 })
    }
  }
  const storage = path.join(root, 'storage.json')
  try {
    await startDaemon(state, '127.0.0.1:0')
    const cookies = await login(state)
    fs.writeFileSync(storage, JSON.stringify(cookies), { mode: 0o600 })
    return { state, storage, cookies: cookies.cookies, teardown }
  } catch (error) {
    await teardown()
    throw error
  }
}

export default async function setup(): Promise<() => Promise<void>> {
  const run = await makeRun(() => config())
  process.env[STORAGE_ENV] = run.storage
  return run.teardown
}
