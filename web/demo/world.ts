import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { startDaemon, stopDaemon } from '../e2e/daemon'
import { daemonApi, tmux } from '../e2e/helpers'
import { STATE_ENV, saveState, type E2EState } from '../e2e/state'
import { fakePulls } from './pulls'

// A made-up machine: a home folder with a few projects, and a SessionBay of its own whose agents are
// agent.py. make-media.sh makes the home folder private, so nothing of the real one is in reach.
// A second one stands for another server: ssh is a stand-in too, which starts its bridge.

const DEMO = path.dirname(fileURLToPath(import.meta.url))
export const HOME = '/home/demo'
const FAR_HOME = '/home/build'
export const code = (project: string, home = HOME) => `${home}/code/${project}`

/** Each with its branch, its last commit and a file of it. */
const PROJECTS = [
  ['bakery-orders', 'opening-hours', 'Add the opening hours', 'site/hours.py', 'def status(now):\n    opens, closes = HOURS[now.weekday()]\n    return f"{opens} to {closes}"\n'],
  ['bike-shop', 'refunds', 'Refund cancelled bookings', 'refunds/job.py', 'def run(bookings):\n    for booking in bookings:\n        pay(booking)\n        record(booking)\n'],
  ['recipe-box', 'main', 'Store recipes', 'recipes/model.py', 'class Recipe:\n    servings: int\n'],
  ['trail-map', 'offline-tiles', 'Show a saved trail', 'src/map.ts', 'export const zoom = 12\n'],
  ['photo-sorter', 'main', 'Sort photos by day', 'sorter/clean.py', 'def clean(folder):\n    ...\n'],
  ['notes', 'main', 'First notes', 'README.md', '# Notes\n'],
] as const

/** The other server, which has to be made while the first one runs. */
export const makeFarWorld = () => makeWorld({ home: FAR_HOME, root: '/tmp/demo-far' })

export async function makeWorld({ home = HOME, root = '/tmp/demo', withPulls = false } = {}) {
  // It empties the home folder, so only in the sandbox.
  if (process.env.DEMO_SANDBOX !== '1' || process.env.HOME !== HOME) throw new Error('run this with web/demo/make-media.sh')
  fs.mkdirSync(home, { recursive: true })
  for (const left of fs.readdirSync(home)) fs.rmSync(`${home}/${left}`, { recursive: true, force: true })
  fs.rmSync(root, { recursive: true, force: true })
  const bin = `${home}/.local/bin`
  const data = `${home}/.local/share/sessionbay`
  const config = `${home}/.config/sessionbay/config.yaml`
  for (const dir of [bin, data, path.dirname(config), `${root}/tmux`]) fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
  for (const kind of ['claude', 'codex']) {
    fs.writeFileSync(`${bin}/${kind}`, `#!/bin/sh\nDEMO_DATA=${data} exec python3 ${path.join(DEMO, 'agent.py')} ${kind} "$@"\n`, { mode: 0o755 })
  }
  const PATH = `${bin}:/usr/bin:/bin`
  const folder = (project: string) => code(project, home)
  const env: Record<string, string> = {
    PATH,
    HOME: home,
    SHELL: '/bin/bash',
    LANG: 'C.UTF-8',
    TERM: 'xterm-256color',
    TZ: process.env.TZ ?? 'UTC',
    HISTFILE: '/dev/null',
    SESSIONBAY_DATA_DIR: data,
    SESSIONBAY_CONFIG: config,
    SESSIONBAY_TMUX_DIR: `${root}/tmux`,
    SESSIONBAY_SESSION_PATH: PATH,
  }
  fs.writeFileSync(
    config,
    [
      'projects:',
      ...PROJECTS.slice(0, 4).map(([name]) => `  ${name}: { folder: ${folder(name)} }`),
      'updates: { check: false }',
      '',
    ].join('\n'),
  )
  for (const [name, branch, message, file, text] of PROJECTS) {
    fs.mkdirSync(path.dirname(`${folder(name)}/${file}`), { recursive: true })
    fs.writeFileSync(`${folder(name)}/${file}`, text)
    const git = (...args: string[]) =>
      cp.execFileSync('git', ['-C', folder(name), '-c', 'user.name=Demo', '-c', 'user.email=demo@example.com', ...args], { env, stdio: 'ignore' })
    git('init', '-b', branch)
    git('add', '.')
    git('commit', '-m', message)
  }
  // What the agent of the bakery changed.
  fs.writeFileSync(
    `${folder('bakery-orders')}/site/hours.py`,
    'def status(now):\n    opens, closes = HOURS[now.weekday()]\n    if opens <= now.time() < closes:\n        return f"Open until {closes:%H:%M}"\n    return f"Closed, opens {next_opening(now):%a %H:%M}"\n',
  )

  const state: E2EState = {
    root,
    bin: path.resolve(DEMO, '../../bin/sessionbay'),
    env,
    home,
    work: folder('notes'),
    baseURL: '',
    apiURL: '',
    socket: `${root}/tmux/tmux.sock`,
  }
  process.env[STATE_ENV] = `${root}/state.json`
  // As on a machine that is set up: the agents report when they wait.
  cp.execFileSync(state.bin, ['hooks', 'install'], { env, stdio: 'ignore' })
  if (withPulls) fakePulls(state)
  await startDaemon(state, '127.0.0.1:0')
  const login = () => JSON.parse(cp.execFileSync(state.bin, ['login', '--json'], { env }).toString()) as { code: string; links: string[] }
  state.baseURL = new URL(login().links[0]).origin
  saveState(state)

  const launch = async (agent: string, project: string, label: string) => {
    const { session } = await daemonApi().post<{ session: { id: string; tmux_session: string } }>('/sessions', { agent, cwd: folder(project), label })
    return session
  }
  const shows = async (session: { tmux_session: string }, text: string) => {
    for (let n = 0; n < 150; n++) {
      try {
        if (tmux('capture-pane', '-p', '-t', session.tmux_session).includes(text)) return
      } catch {
        /* not there yet */
      }
      await new Promise((done) => setTimeout(done, 100))
    }
    throw new Error(`the agent never showed "${text}"`)
  }

  /** The sessions that are there when someone opens the page. */
  const seed = async () => {
    const notes = await launch('claude', 'notes', 'Tidy up the README')
    await shows(notes, 'broken links')
    await daemonApi().post(`/sessions/${notes.id}/kill`)
    const trails = await launch('codex', 'trail-map', 'Offline map tiles')
    await shows(trails, 'Working')
    const bakery = await launch('claude', 'bakery-orders', 'Show opening hours')
    await shows(bakery, 'All 14 tests')
    const bikes = await launch('claude', 'bike-shop', 'Stop double refunds')
    await shows(bikes, 'Would you like to proceed?')
    return { trails, bakery, bikes }
  }

  /** Connects this one to another, under that name. The helpers ask this one's daemon from then on. */
  const connect = (there: E2EState, name: string) => {
    fs.symlinkSync(there.bin, `${there.home}/.local/bin/sessionbay`)
    const itsOwn = Object.entries(there.env).map(([key, value]) => `'${key}=${value}'`).join(' ')
    fs.writeFileSync(`${bin}/ssh`, `#!/bin/sh\nwhile [ "$1" != -- ]; do shift; done\nexec env -i ${itsOwn} /bin/sh -c "$3"\n`, { mode: 0o755 })
    cp.execFileSync(state.bin, ['servers', 'add', '--use-my-ssh', '--name', name, name], { env, stdio: 'ignore' })
    saveState(state)
  }

  return {
    state,
    login,
    launch,
    shows,
    seed,
    connect,
    async end() {
      await stopDaemon(state)
      cp.spawnSync('tmux', ['-S', state.socket, 'kill-server'], { env, stdio: 'ignore' })
    },
  }
}
