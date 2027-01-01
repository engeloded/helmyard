import type { CloudflareStatus, LoginCode, RemoteStatus, TailscaleStatus } from '../api/remote'

export const ORIGIN = 'https://sessionbay.example.com'

export const statusOf = (more: Partial<RemoteStatus> = {}): RemoteStatus => ({
  way: '', origin: '', in_force: true, ways: ['other'], origins: [], connected_servers: 0, leftovers: [], restart: { available: true }, started_at: 't1', ...more,
})

export const setUp = (more: Partial<RemoteStatus> = {}) => statusOf({ way: 'other', origin: ORIGIN, origins: [ORIGIN], ...more })

export const codeOf = (more: Partial<LoginCode> = {}): LoginCode => ({
  code: 'ABCD2345EFGH', expires_at: new Date(Date.now() + 600_000).toISOString(), links: [`${ORIGIN}/login#code=ABCD2345EFGH`], squares: ['101', '011', '110'], ...more,
})

export const TAILNET = 'https://my-machine.tail1234.ts.net:7443'
export const TAILNET_443 = 'https://my-machine.tail1234.ts.net'

export const tailscaleOf = (more: Partial<TailscaleStatus> = {}): TailscaleStatus => ({
  state: 'ready', ports: [{ port: 7443, origin: TAILNET, entry: 'none' }, { port: 443, origin: TAILNET_443, entry: 'none' }], ...more,
})

export const tailnetSetUp = (more: Partial<RemoteStatus> = {}) =>
  statusOf({ way: 'tailscale', origin: TAILNET, origins: [TAILNET], ways: ['tailscale', 'other'], ...more })

export const RULE = { team: 'my-team', audience: 'a1'.repeat(32), email: 'me@example.com' }

export const cloudflareOf = (more: Partial<CloudflareStatus> = {}): CloudflareStatus => ({ state: 'ready', ...more })

export const tunnelSetUp = (more: Partial<RemoteStatus> = {}) =>
  statusOf({ way: 'cloudflare', origin: ORIGIN, origins: [ORIGIN], ways: ['tailscale', 'cloudflare', 'other'], ...more })
