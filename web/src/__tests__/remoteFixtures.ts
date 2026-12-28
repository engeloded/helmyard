import type { LoginCode, RemoteStatus } from '../api/remote'

export const ORIGIN = 'https://helmyard.example.com'

export const statusOf = (more: Partial<RemoteStatus> = {}): RemoteStatus => ({
  way: '', origin: '', in_force: true, ways: ['other'], origins: [], connected_servers: 0, restart: { available: true }, started_at: 't1', ...more,
})

export const setUp = (more: Partial<RemoteStatus> = {}) => statusOf({ way: 'other', origin: ORIGIN, origins: [ORIGIN], ...more })

export const codeOf = (more: Partial<LoginCode> = {}): LoginCode => ({
  code: 'ABCD2345EFGH', expires_at: new Date(Date.now() + 600_000).toISOString(), links: [`${ORIGIN}/login#code=ABCD2345EFGH`], squares: ['101', '011', '110'], ...more,
})
