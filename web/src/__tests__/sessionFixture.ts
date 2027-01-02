import type { Session } from '../api/types'

/** A running session as the API gives it. */
export const make = (more: Partial<Session> = {}): Session => ({
  id: 's1', name: 'session in s1', agent: 'claude', harness: 'claude', model: 'opus', permission_mode: 'ask', cwd: '/home/u/s1',
  tmux_session: 'sessionbay-s1', attach_command: "tmux attach -t 'sessionbay-s1'", session_id: 'sid-s1', state: 'running',
  agent_exited: false, resumable: false, group_key: 'folder:/home/u/s1', created_at: '2026-06-27T12:00:00Z',
  updated_at: '2026-06-27T12:30:00Z', ...more,
})
