import type { Page } from '@playwright/test'
import type { Home, LiveSession, RecoveryItem, Snapshot, Wait } from '../src/api/types'
import { make } from '../src/__tests__/sessionFixture'

/** Fixed feed states for UI ordering, including short-lived transitions and legacy servers. */
export async function overviewWorld(page: Page) {
  const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString()
  const session = (id: string, name: string, project: string, minutes: number, state: Partial<LiveSession> = {}): LiveSession => ({
    ...make({ id, name, cwd: `/fixtures/${project}`, group_key: project, created_at: ago(minutes), updated_at: ago(minutes) }),
    ...state,
  })
  const idle = session('logs', 'Import audit logs', 'Ops console', 59, { activity: 'idle' })
  const live = session('index', 'Index archives', 'Archive tool', 36, { activity: 'working' })
  const paused = session('pause', 'Format export', 'Ops console', 42, { paused: { since: ago(16), window: 'weekly' } })
  const plan = session('plan', 'Report schedule', 'Ops console', 31)
  const permit = session('permit', 'Repair thumbnails', 'Archive tool', 23)
  const question = session('question', 'Holiday calendar', 'Ops console', 15)
  const done = session('done', 'Export settings', 'Archive tool', 48, { activity: 'finished' })
  const starting = session('start', 'Warm up search', 'Archive tool', 2, { state: 'pending' })
  const stopping = session('stop', 'Retire worker', 'Ops console', 18, { state: 'stopping' })
  const open = session('open', 'Inspect migration', 'Archive tool', 7)
  const exited = session('exited', 'Old export terminal', 'Ops console', 29, { agent_exited: true })
  const sessions = [idle, live, paused, plan, permit, question, done, starting, stopping, open, exited]
  const wait = (row: LiveSession, asks: Wait['asks'], minutes: number, message: string, in_terminal?: boolean): Wait => ({
    key: `wait-${row.id}`, name: row.name, session_id: row.session_id, ledger_id: row.id, cwd: row.cwd, asks, message, since: ago(minutes), outside: false, in_terminal,
  })
  const projects = ['Ops console', 'Archive tool'].map((name) => ({ name, folder: `/fixtures/${name}`, live: sessions.filter((row) => row.group_key === name).length, sessions: 8 }))
  const snapshot: Snapshot = {
    sessions,
    groups: projects.map(({ name, live: count }) => ({
      key: name, title: name, kind: 'folder', live: count, needs_you: 0, last_activity: null,
      session_ids: sessions.filter((row) => row.group_key === name).map(({ id }) => id),
    })),
    needs_you: [
      { ...wait(plan, 'plan', 19, 'Plan to approve'), plan_preview: 'Schedule a weekly report and retry failed deliveries.' },
      wait(permit, 'dialog', 8, 'Run the thumbnail repair?'),
      wait(question, 'question', 4, 'Which days should the calendar exclude?', true),
      wait(done, 'message', 26, 'Export preferences now save across restarts.'),
    ],
    progress: [
      { session: live.id, group_key: 'Archive tool', title: live.name, status: 'Testing search and empty results.', steps: ['Read the files', 'Build the index', 'Check results', 'Review'], current: 3, updated_at: ago(5) },
      { session: idle.id, group_key: 'Ops console', title: idle.name, status: 'Reading the sample log files.', steps: ['Collect samples', 'Import', 'Compare'], current: 1, updated_at: ago(12) },
    ],
    pulls: { ready: 1, running: 1, review: 0, waiting: 0, failed: 0, updated_at: ago(5) },
    recovery_count: 1, unparseable_count: 0, updated_at: ago(0),
  }
  const past = session('past', 'Add archive tags', 'Archive tool', 1440, { state: 'dead', resumable: true })
  const recovery: RecoveryItem = {
    session: session('gone', 'Restore imports', 'Ops console', 62, { state: 'dead', resumable: true }),
    reason: 'Interrupted by a host restart', after_reboot: true, waiting: false,
  }
  const home: Home = {
    sessions: 16, projects, days: [{ day: '2026-06-26', started: 4 }, { day: '2026-06-27', started: 5 }],
    recent: [past],
    activity: [
      { name: live.name, what: 'started', session_id: live.id, at: live.created_at },
      { name: done.name, what: 'turn_ended', session_id: done.id, at: ago(26) },
    ],
    host: { load: [0.8, 0.9, 1], cpus: 4, memory_total: 8e9, memory_used: 3e9, disk_total: 200e9, disk_used: 60e9, uptime_seconds: 3600 },
  }
  await page.route('**/api/home', (route) => route.fulfill({ json: home }))
  await page.route('**/api/recovery', (route) => route.fulfill({ json: { items: [recovery] } }))
  await page.route('**/api/sessions/derived', (route) => route.fulfill({ json: snapshot }))
  await page.routeWebSocket(/\/api\/ws$/, (ws) => {
    const server = ws.connectToServer()
    server.onMessage((message) => {
      const frame = JSON.parse(String(message)) as { type: string }
      ws.send(frame.type === 'derived' ? JSON.stringify({ ...frame, data: snapshot }) : message)
    })
  })
  return { plan, permit, question, done, live, idle, paused, starting, stopping, open, exited }
}
