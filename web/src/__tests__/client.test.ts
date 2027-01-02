import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  AUTH_INVALID_EVENT,
  checkLogin,
  clearLeftovers,
  createNotificationsWebSocket,
  createServerWebSocket,
  createWebSocket,
  findConversations,
  getAgentModels,
  getAgentScreen,
  getAgents,
  getCloudflare,
  getFolderChoices,
  getFolders,
  getHistory,
  getPlaces,
  resumeConversation,
  getSession,
  launchSession,
  listMessages,
  terminalUrl,
  logIn,
  removeRemote,
  resumeSession,
  setEditorTheme,
  setRemote,
  updateSessionLabel,
} from '../api/client'
import { getSessionPull, removeSessionPull, setSessionPull } from '../api/sessionPull'
import { APIError } from '../api/types'
import { make, snapshotOf } from './homeWorld'

const answer = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status })

const front = vi.hoisted(() => vi.fn())
vi.mock('../lib/frontSignIn', () => ({ openFrontSignIn: front }))

const fetchMock = vi.fn<typeof fetch>()
const invalid = vi.fn()

beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock)
  window.addEventListener(AUTH_INVALID_EVENT, invalid)
})
afterEach(() => {
  window.removeEventListener(AUTH_INVALID_EVENT, invalid)
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

const asked = () => {
  const [url, init] = fetchMock.mock.calls[0]
  return { path: String(url).replace(window.location.origin, ''), init }
}

describe('the API client', () => {
  it('sends no credential of its own: the cookie goes along by itself', async () => {
    fetchMock.mockResolvedValue(answer(200, { session: { id: 's1' } }))
    await updateSessionLabel('s1', 'name')
    const { path, init } = asked()
    expect(path).toBe('/api/sessions/s1')
    expect(init).toEqual({ method: 'PATCH', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' }, body: '{"label":"name"}' })
  })

  it('sends a body only when there is something to say', async () => {
    fetchMock.mockResolvedValue(answer(200, {}))
    await resumeSession('s1')
    expect(asked().init).toEqual({ method: 'POST', headers: { 'X-Requested-With': 'XMLHttpRequest' } })
  })

  it('sends quick changes of the editor\'s theme one after the other, also after a failure', async () => {
    let failFirst = (_: Error) => {}
    fetchMock.mockReturnValueOnce(new Promise((_, reject) => { failFirst = reject })).mockResolvedValue(answer(200, { mode: 'dark' }))
    const light = setEditorTheme('light', 'bay')
    const dark = setEditorTheme('dark', 'bay')
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(fetchMock).toHaveBeenCalledTimes(1)
    failFirst(new Error('gone'))
    await expect(light).rejects.toThrow('gone')
    await dark
    expect(asked().path).toBe('/api/editor/theme')
    expect(fetchMock.mock.calls.map(([, init]) => init?.body)).toEqual(['{"mode":"light","palette":"bay"}', '{"mode":"dark","palette":"bay"}'])
  })

  it('builds the query of a list', async () => {
    fetchMock.mockResolvedValue(answer(200, { items: [] }))
    await getHistory({ state: 'dead', page: 2, limit: 25, q: 'a b' })
    expect(asked().path).toBe('/api/sessions?page=2&limit=25&state=dead&q=a+b&history=true')
  })

  it('gives null for a session that is not there, and the error otherwise', async () => {
    fetchMock.mockResolvedValueOnce(answer(404, { error: 'not found' }))
    await expect(getSession('x')).resolves.toBeNull()
    fetchMock.mockResolvedValueOnce(answer(500, { error: 'internal error' }))
    await expect(getSession('x')).rejects.toThrow('internal error')
  })

  it('announces a login that is over on a 401, and not on a refusal of the origin', async () => {
    fetchMock.mockResolvedValueOnce(answer(403, { error: 'origin' }))
    await expect(getHistory({})).rejects.toBeInstanceOf(APIError)
    expect(invalid).not.toHaveBeenCalled()
    fetchMock.mockResolvedValueOnce(answer(401, { error: 'no' }))
    await expect(getHistory({})).rejects.toMatchObject({ status: 401 })
    expect(invalid).toHaveBeenCalledTimes(1)
  })

  it('logs in with the code, takes the empty answer, and announces nothing for a wrong one', async () => {
    fetchMock.mockResolvedValueOnce(answer(204))
    await logIn('ABCD')
    expect(asked().path).toBe('/api/login')
    expect(asked().init?.body).toBe('{"code":"ABCD"}')
    fetchMock.mockResolvedValueOnce(answer(401, { error: 'no' }))
    await expect(logIn('NOPE')).rejects.toMatchObject({ status: 401 })
    fetchMock.mockResolvedValueOnce(answer(401, { error: 'no' }))
    await expect(checkLogin()).rejects.toMatchObject({ status: 401 })
    expect(invalid).not.toHaveBeenCalled()
  })

  it('offers only its own protocol to the feeds and passes on their messages', () => {
    const sockets: { url: string; protocols: string[]; onmessage?: (e: { data: string }) => void }[] = []
    vi.stubGlobal('WebSocket', class {
      constructor(url: string, protocols: string[]) {
        const socket = this as unknown as (typeof sockets)[number]
        Object.assign(socket, { url, protocols })
        sockets.push(socket)
      }
    })
    const data = vi.fn()
    createWebSocket(data)
    createNotificationsWebSocket(vi.fn())
    const origin = window.location.origin.replace(/^http/, 'ws')
    expect(sockets.map((s) => [s.url, s.protocols])).toEqual([
      [`${origin}/api/ws`, ['sessionbay']],
      [`${origin}/api/notifications/ws`, ['sessionbay']],
    ])
    sockets[0].onmessage?.({ data: '{"type":"derived","data":{"updated_at":"1"}}' })
    expect(data).toHaveBeenCalledWith({ updated_at: '1' })
  })
})

describe('a session on another server', () => {
  it('reads and updates PR metadata on the session’s own server', async () => {
    const url = 'https://github.com/example/shop/pull/12'
    fetchMock.mockResolvedValueOnce(answer(200, { url, source: 'transcript' }))
      .mockResolvedValueOnce(answer(200, { url, source: 'manual' }))
      .mockResolvedValueOnce(answer(200, {}))
      .mockResolvedValueOnce(answer(403, { reason: 'not_forwarded' }))
    await expect(getSessionPull('kf3x9a~s1')).resolves.toEqual({ url, source: 'transcript' })
    await expect(setSessionPull('kf3x9a~s1', url)).resolves.toEqual({ url, source: 'manual' })
    await expect(removeSessionPull('kf3x9a~s1')).resolves.toEqual({})
    await expect(getSessionPull('older1~s1')).resolves.toBeNull()
    expect(fetchMock.mock.calls.map(([path, init]) => [String(path).replace(window.location.origin, ''), init?.method])).toEqual([
      ['/api/servers/kf3x9a/api/sessions/s1/git/pull', undefined],
      ['/api/servers/kf3x9a/api/sessions/s1/git/pull', 'PUT'],
      ['/api/servers/kf3x9a/api/sessions/s1/git/pull', 'DELETE'],
      ['/api/servers/older1/api/sessions/s1/git/pull', undefined],
    ])
  })

  const at = '2026-06-27T12:00:00Z'
  it('is asked for there, and keeps its id in the answer', async () => {
    fetchMock.mockResolvedValue(answer(200, { session: make({ group_key: 'g' }) }))
    await expect(getSession('kf3x9a~s1')).resolves.toMatchObject({ id: 'kf3x9a~s1', group_key: 'kf3x9a~g' })
    expect(asked().path).toBe('/api/servers/kf3x9a/api/sessions/s1')
    expect(terminalUrl('kf3x9a~s1')).toMatch(/^ws.*\/api\/servers\/kf3x9a\/api\/sessions\/s1\/terminal$/)
  })

  it('is started there, and one that a failed start left is found there', async () => {
    fetchMock.mockResolvedValueOnce(answer(200, { session: make({ id: 's2' }) }))
    expect((await launchSession({ cwd: '/w' }, 'kf3x9a')).session.id).toBe('kf3x9a~s2')
    expect(asked()).toMatchObject({ path: '/api/servers/kf3x9a/api/sessions', init: { body: '{"cwd":"/w"}' } })
    fetchMock.mockResolvedValueOnce(answer(500, { error: 'no', session_id: 's3' }))
    await expect(launchSession({}, 'kf3x9a')).rejects.toMatchObject({ body: { session_id: 'kf3x9a~s3' } })
  })

  it('has its messages there', async () => {
    fetchMock.mockResolvedValue(answer(200, { items: [{ id: 'm', kind: 'notice', to: 's1', state: 'waiting', says: 'x', created_at: at, expires_at: at }] }))
    expect(await listMessages('kf3x9a~s1')).toMatchObject([{ id: 'kf3x9a~m', to: 'kf3x9a~s1' }])
    expect(asked().path).toBe('/api/servers/kf3x9a/api/messages?session=s1')
  })
  it('has its live list dropped when that makes no sense, and the next one taken', () => {
    let socket: { onmessage?: (e: { data: string }) => void } = {}
    vi.stubGlobal('WebSocket', class { constructor() { socket = this as never } })
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    const got = vi.fn()
    createServerWebSocket('kf3x9a', got)
    const send = (data: unknown) => socket.onmessage!({ data: JSON.stringify({ type: 'derived', data }) })
    send({ ...snapshotOf([]), groups: [{ title: {} }] })
    send(null)
    send(snapshotOf([make()]))
    expect(got.mock.calls.map(([snapshot]) => snapshot?.sessions[0].id ?? null)).toEqual([null, null, 'kf3x9a~s1'])
  })

  it('leads to a sign-in only on the web', async () => {
    for (const [link, want] of [['javascript:alert(1)', undefined], ['vscode://x', undefined], ['https://x.example/a', 'https://x.example/a']]) {
      fetchMock.mockResolvedValueOnce(answer(200, { hold: 'menu', text: '', servers: { kind: 'sign-in', link } }))
      expect((await getAgentScreen('kf3x9a~s1')).servers?.link).toBe(want)
    }
  })
  it('is started from what its server offers, which is looked at first', async () => {
    const agents = { default: 'x', permission_mode: 'ask', items: [{ name: 'x', harness: 'claude', models: [] }] }
    const talk = { id: 'c', cwd: '/w', updated_at: at, session: { id: 's1', name: 'x', live: true } }
    const cases: [() => Promise<unknown>, string, unknown, unknown, unknown][] = [
      [() => getAgents('kf3x9a'), '/agents', agents, agents, { ...agents, items: [{ name: {} }] }],
      [() => getAgentModels('x', 'kf3x9a'), '/agents/x/models', { models: [{ id: 'm', name: 'M', runs: '' }] }, [{ id: 'm', name: 'M', runs: '' }], { models: [{ id: 'm', name: {} }] }],
      [() => getFolderChoices('kf3x9a'), '/folders/choices', { folders: ['/w'] }, [{ path: '/w', bare: true }], { folders: [{}] }],
      [() => getFolderChoices('kf3x9a'), '/folders/choices', { folders: ['/w'], details: [{ path: '/w', project: 'A' }] }, [{ path: '/w', project: 'A' }], { folders: ['/w'], details: [{}] }],
      [() => getPlaces('kf3x9a'), '/home', { projects: [{ folder: '/w' }] }, ['/w'], { projects: [{ folder: {} }] }],
      [() => getFolders('/w', false, 'kf3x9a'), '/folders?path=%2Fw', { path: '/w', folders: [{ name: 'a' }], truncated: false }, { path: '/w', folders: [{ name: 'a' }], truncated: false }, { path: '/w', folders: null }],
      [() => findConversations('x', 'q', 3, undefined, 'kf3x9a'), '/conversations?agent=x&q=q&limit=3', { agent: 'x', items: [talk], more: false, unread: 0 },
        { agent: 'x', items: [{ ...talk, session: { ...talk.session, id: 'kf3x9a~s1' } }], more: false, unread: 0 }, { agent: 'x', items: [{ ...talk, title: {} }], more: false, unread: 0 }],
    ]
    for (const [ask, path, sent, want, bad] of cases) {
      fetchMock.mockResolvedValueOnce(answer(200, sent))
      expect(await ask()).toEqual(want)
      expect(String(fetchMock.mock.lastCall![0]).replace(window.location.origin, '')).toBe(`/api/servers/kf3x9a/api${path}`)
      fetchMock.mockResolvedValueOnce(answer(200, bad))
      await expect(ask()).rejects.toThrow('does not understand')
    }
    fetchMock.mockResolvedValueOnce(answer(200, { session: make({ id: 's2' }) }))
    expect((await resumeConversation('c', { agent: 'x' }, 'kf3x9a')).session.id).toBe('kf3x9a~s2')
  })
  it('is in the history of its server, which is looked at first', async () => {
    const page = { page: 1, limit: 25, total: 1 }
    const past = { ...make({ parent_id: 'p' }), end: { outcome: 'lost', at }, last_message: 'x' }
    fetchMock.mockResolvedValueOnce(answer(200, { ...page, items: [past], groups: { g: { title: {} } } }))
    const got = await getHistory({ q: 'x' }, 'kf3x9a')
    expect(got).toMatchObject({ ...page, items: [{ id: 'kf3x9a~s1', parent_id: 'kf3x9a~p', end: past.end }] })
    expect(got.groups).toBeUndefined()
    expect(asked().path).toBe('/api/servers/kf3x9a/api/sessions?q=x&history=true')
    for (const bad of [{ end: { outcome: {}, at } }, { last_message: {} }, { id: {} }]) {
      fetchMock.mockResolvedValueOnce(answer(200, { ...page, items: [{ ...past, ...bad }] }))
      await expect(getHistory({}, 'kf3x9a')).rejects.toThrow('does not understand')
    }
  })
})

describe('logIn with a name', () => {
  const answers = (...statuses: number[]) => {
    const fetch = vi.fn()
    for (const status of statuses) fetch.mockResolvedValueOnce(new Response(status === 204 ? null : '{"error":"no"}', { status }))
    vi.stubGlobal('fetch', fetch)
    return () => fetch.mock.calls.map((call) => JSON.parse((call[1] as RequestInit).body as string) as object)
  }
  afterEach(() => vi.unstubAllGlobals())

  it('tries once more without it where an older daemon refuses the field', async () => {
    const sent = answers(400, 204)
    await logIn('ABCD', 'Chrome on Linux')
    expect(sent()).toEqual([{ code: 'ABCD', name: 'Chrome on Linux' }, { code: 'ABCD' }])
  })

  it('does not try a third time', async () => {
    const sent = answers(400, 400)
    await expect(logIn('ABCD', 'x')).rejects.toMatchObject({ status: 400 })
    expect(sent()).toHaveLength(2)
  })

  it.each([401, 429])('does not try again after %i', async (status) => {
    const sent = answers(status)
    await expect(logIn('ABCD', 'x')).rejects.toMatchObject({ status })
    expect(sent()).toHaveLength(1)
  })
})

describe('a change of the remote access', () => {
  it.each([
    ['setting', (signal: AbortSignal) => setRemote({ way: 'other', origin: 'https://a.example', anyway: false, leave: false }, signal)],
    ['removing', (signal: AbortSignal) => removeRemote(false, signal)],
  ])('can be given up while %s', async (_, change) => {
    fetchMock.mockImplementation((_url, init) => new Promise((_resolve, reject) => init?.signal?.addEventListener('abort', () => reject(new Error('given up')))))
    const limit = new AbortController()
    const asked = change(limit.signal)
    limit.abort()
    await expect(asked).rejects.toThrow('given up')
  })
})

describe('what a change of the remote access left', () => {
  it.each([[false, '/api/remote/leftovers'], [true, '/api/remote/leftovers?forget=true']])('is cleared with an answer that has nothing in it, forget %s', async (forget, path) => {
    fetchMock.mockResolvedValue(answer(204))
    await expect(clearLeftovers(forget)).resolves.toBeUndefined()
    expect(String(fetchMock.mock.calls[0][0]).endsWith(path)).toBe(true)
  })
})

describe('how far this machine is with cloudflared', () => {
  it('is asked for with a GET', async () => {
    fetchMock.mockResolvedValue(answer(200, { state: 'ready' }))
    await expect(getCloudflare()).resolves.toEqual({ state: 'ready' })
    expect(asked().path).toBe('/api/remote/cloudflare')
    expect(asked().init?.method).toBeUndefined()
  })

  it('fails with what the daemon says', async () => {
    fetchMock.mockResolvedValue(answer(400, { error: 'this version has no such way', reason: 'x' }))
    await expect(getCloudflare()).rejects.toMatchObject({ status: 400, message: 'this version has no such way', body: { reason: 'x' } })
    expect(invalid).not.toHaveBeenCalled()
  })

  it('fails with the status where the answer is no JSON', async () => {
    fetchMock.mockResolvedValue(new Response('<html>', { status: 502 }))
    await expect(getCloudflare()).rejects.toBeInstanceOf(APIError)
  })

  it('says that the login is over on a 401', async () => {
    fetchMock.mockResolvedValue(answer(401, { error: 'not logged in' }))
    await expect(getCloudflare()).rejects.toMatchObject({ status: 401 })
    expect(invalid).toHaveBeenCalled()
  })
})

describe('a sign-in in front of SessionBay that has ended', () => {
  it('is led to by a page load, and is not taken for the end of the login', async () => {
    fetchMock.mockResolvedValue(new Response('<html>', { status: 401 }))
    await expect(checkLogin()).rejects.toMatchObject({ status: 511 })
    expect(front).toHaveBeenCalledOnce()
    expect(invalid).not.toHaveBeenCalled()
  })

  it('is not meant by the 401 of the daemon', async () => {
    fetchMock.mockResolvedValue(answer(401, { error: 'not logged in' }))
    await expect(checkLogin()).rejects.toMatchObject({ status: 401 })
    expect(front).not.toHaveBeenCalled()
  })
})
