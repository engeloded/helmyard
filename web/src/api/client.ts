// The one owner of every address the app calls. The page and the API have one origin, and the
// login cookie goes along by itself: no script ever holds a credential.

import { openFrontSignIn } from '@/lib/frontSignIn'
import { watched } from '@/lib/tasks/origins'
import { PAGE_ID } from '@/lib/pageUse'
import { isAgents, isFolderChoices, isFolders, isModels, isPlaces, isUpdate } from '@/lib/remoteShape'
import { adoptAbout, adoptBell, adoptConversations, adoptHistory, adoptMessage, adoptSession, adoptSnapshot, checked, refOf, serverPath, splitRef, webUrl } from '@/lib/serverRef'
import type { FolderChoice } from './folderChoice'
import type { AgentChanges, AgentConfig, AgentPlan } from './agentConfig'
import type { EditorSetup } from './editor'
import type { CloudflareStatus, LoginCode, RemoteAnswer, RemoteRequest, RemoteStatus, TailscaleStatus } from './remote'
import type { HookStatus, SetupInfo, TasksSetup } from './setup'
import type { ServerList } from './servers'
import type { BoardRead } from './tasks'
import type { UpdateStatus } from './update'
import { APIError } from './types'
import type {
  AgentVersion,
  ChatModesOffered,
  About,
  ActionPrompt,
  AgentModel,
  AgentScreen,
  AgentSetup,
  Agents,
  APIErrorBody,
  AlertKind,
  AlertSwitch,
  Bell,
  PullList,
  ChatAnswer,
  ChatBeside,
  ChatEntry,
  ChatKey,
  ChatMessage,
  ChatOffer,
  ChatPage,
  ChatPlan,
  ChatQuestionRef,
  ChatQueueResult,
  ChatRefusal,
  ChatSeen,
  ChatSent,
  RunningCommand,
  ChatStopped,
  ChatSubagent,
  ConfigCheck,
  ConfigFile,
  ContextLimit,
  ConversationList,
  DeleteResponse,
  FileDiff,
  FolderChanges,
  Healthz,
  History,
  Folders,
  Home,
  KillResponse,
  LaunchRequest,
  Login,
  ModeChosen,
  ModelChosen,
  PermissionMode,
  Progress,
  PushSubscribeRequest,
  RecoveryItem,
  ResumeResponse,
  Session,
  SessionMessage,
  SessionListQuery,
  SessionResponse,
  Since,
  Snapshot,
  TerminalText,
} from './types'

const API_PREFIX = '/api'
const UNAUTHORIZED = 401
/** "Network authentication required": a proxy wants a sign-in, not the daemon. */
const FRONT_SIGN_IN = 511
/** With it Cloudflare Access answers 401 when its sign-in has ended, and not with a redirect to another site,
 *  which looks to a page like a lost connection. */
const FROM_APP = { 'X-Requested-With': 'XMLHttpRequest' }

/** The one protocol a feed's WebSocket offers, and the one the terminal's offers. */
export const feedSubprotocol = 'sessionbay'
export const terminalSubprotocol = 'terminal'

/** Sent when the daemon no longer knows this browser: the app then shows the login page. */
export const AUTH_INVALID_EVENT = 'sessionbay:auth-invalid'

export function resolveWsBase(): string {
  return window.location.origin.replace(/^http/, 'ws') + API_PREFIX
}

async function send(path: string, options?: RequestInit): Promise<Response> {
  const res = await fetch(`${window.location.origin}${API_PREFIX}${path}`, { ...options, headers: { ...options?.headers, ...FROM_APP } })
  if (res.ok) return res
  let body: APIErrorBody = {}
  try {
    body = (await res.json()) as APIErrorBody
  } catch {
    // A proxy or a lost connection may give no JSON; the status still says what happened.
  }
  // The daemon always says why. Without that it is what stands in front that wants a sign-in, and the login
  // here is as good as before.
  if (res.status === UNAUTHORIZED && !body.error) {
    openFrontSignIn()
    throw new APIError('the sign-in in front of SessionBay has ended: load the page again', FRONT_SIGN_IN)
  }
  throw new APIError(body.error ?? `HTTP ${res.status} ${res.statusText} for ${path}`, res.status, body)
}

/** A call that needs the login: 401 means that it is over. */
export async function call(path: string, options?: RequestInit): Promise<Response> {
  try {
    return await send(path, options)
  } catch (error) {
    if (error instanceof APIError && error.status === UNAUTHORIZED) window.dispatchEvent(new CustomEvent(AUTH_INVALID_EVENT))
    throw error
  }
}

export async function get<T>(path: string, options?: RequestInit): Promise<T> {
  return (await call(path, options)).json() as Promise<T>
}

export async function change<T>(method: 'POST' | 'PUT' | 'PATCH' | 'DELETE', path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = { method, signal }
  if (body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  return (await call(path, init)).json() as Promise<T>
}

/** The address of a session at the server that has it. */
export function sessionPath(ref: string): string {
  const { server, id } = splitRef(ref)
  return serverPath(server, `/sessions/${encodeURIComponent(id)}`)
}

/** What was said of the session `ref`, with the ids that the pages know. */
async function ofServer<T extends { session: Session }>(ref: string, answer: Promise<T>): Promise<T> {
  const said = await answer
  return { ...said, session: adoptSession(splitRef(ref).server, said.session) }
}

// --- Other servers that this one is connected to ---

export function getServers(): Promise<ServerList> {
  return get('/servers')
}

/** reconnectServer tries now to reach a server that is away. */
export async function reconnectServer(server: string): Promise<void> {
  await change('POST', `/servers/${server}/reconnect`)
}

/** Ends a connection for good. `left` says that the other server was told, or had nothing to forget. */
export function removeServer(server: string): Promise<{ left: boolean }> {
  return change('DELETE', `/servers/${server}`)
}

// --- Login ---

/** Rejects with a 401 APIError when this browser is not logged in. */
export async function checkLogin(): Promise<void> {
  await send('/login')
}

/** `name` is what the list of devices calls this browser. */
export async function logIn(code: string, name?: string): Promise<void> {
  const post = (body: object) => send('/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  try {
    await post({ code, name })
  } catch (error) {
    // A page that the service worker kept can be newer than a daemon that went back to an older
    // version, which refuses a field that it does not know. Such a refusal uses up no code.
    if (!name || !(error instanceof APIError) || error.status !== 400) throw error
    await post({ code })
  }
}

export async function logOut(): Promise<void> {
  await send('/login', { method: 'DELETE' })
}

// --- Devices: the browsers that are logged in ---

const loginPath = (id: string) => `/logins/${encodeURIComponent(id)}`

export async function getLogins(): Promise<Login[]> {
  return (await get<{ items: Login[] }>('/logins')).items
}

export async function renameLogin(id: string, name: string): Promise<void> {
  await call(loginPath(id), { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name }) })
}

export async function endLogin(id: string): Promise<void> {
  await call(loginPath(id), { method: 'DELETE' })
}

// --- Remote access: the address at which the user's devices reach this SessionBay ---

export function getRemote(signal?: AbortSignal): Promise<RemoteStatus> {
  return get('/remote', { signal })
}

export function setRemote(request: RemoteRequest, signal?: AbortSignal): Promise<RemoteAnswer> {
  return change('PUT', '/remote', request, signal)
}

export function removeRemote(leave: boolean, signal?: AbortSignal): Promise<RemoteAnswer> {
  return change('DELETE', leave ? '/remote?leave=true' : '/remote', undefined, signal)
}

/** How far this machine is with Tailscale. The daemon asks the program, so only on the user's wish. */
export function getTailscale(): Promise<TailscaleStatus> {
  return get('/remote/tailscale')
}

/** How far this machine is with cloudflared. */
export function getCloudflare(): Promise<CloudflareStatus> {
  return get('/remote/cloudflare')
}

/** Has the daemon look now whether the address is as it should be. The status says what it found. */
export async function lookAtRemote(): Promise<void> {
  await call('/remote/look', { method: 'POST' })
}

/** Tries again to take away what an earlier change left, or drops the list of it. */
export async function clearLeftovers(forget: boolean): Promise<void> {
  await call(forget ? '/remote/leftovers?forget=true' : '/remote/leftovers', { method: 'DELETE' })
}

/** The user has deleted at Cloudflare what SessionBay cannot. */
export async function forgetTunnelNames(): Promise<void> {
  await call('/remote/names', { method: 'DELETE' })
}

/** A code for one more device, with the link and the QR code for `origin`. */
export function makeLoginCode(origin: string): Promise<LoginCode> {
  return change('POST', '/login/code', { origin })
}

// --- Sessions ---

function listParams(query: SessionListQuery): URLSearchParams {
  const params = new URLSearchParams()
  if (query.page) params.set('page', String(query.page))
  if (query.limit) params.set('limit', String(query.limit))
  if (query.state) params.set('state', query.state)
  if (query.include_dead) params.set('include_dead', 'true')
  if (query.q) params.set('q', query.q)
  if (query.agent) params.set('agent', query.agent)
  if (query.cwd) params.set('cwd', query.cwd)
  if (query.order) params.set('order', query.order)
  return params
}

/** The sessions, each with how it ended and what its agent said last. */
export async function getHistory(query: SessionListQuery, server = ''): Promise<History> {
  const params = listParams(query)
  params.set('history', 'true')
  return adoptHistory(server, await get<History>(serverPath(server, `/sessions?${params}`)))
}

/** Asks a server, '' for this one, whose own answer needs no look. */
async function ask<T>(server: string, path: string, fits: (value: unknown) => boolean, init?: RequestInit): Promise<T> {
  const answer = await get<T>(serverPath(server, path), init)
  return server ? checked(answer, fits) : answer
}

/** With `prefix` only the folders whose names start so, in any case. An older server gives all of them. */
export function getFolders(path: string, hidden: boolean, server = '', prefix = '', signal?: AbortSignal): Promise<Folders> {
  return ask(server, `/folders?${new URLSearchParams({ path, ...(hidden && { hidden: '1' }), ...(prefix && { prefix }) })}`, isFolders, { signal })
}

/** The folders to offer where one is asked for, the one to take first at the front. */
export async function getFolderChoices(server = ''): Promise<FolderChoice[]> {
  const answer = await ask<{ folders: string[]; details?: FolderChoice[] }>(server, '/folders/choices', isFolderChoices)
  // An older server sends only the paths.
  return answer.details ?? answer.folders.map((path) => ({ path, bare: true }))
}

/** Where the projects of a server are. */
export async function getPlaces(server = ''): Promise<string[]> {
  return (await ask<Pick<Home, 'projects'>>(server, '/home', isPlaces)).projects.map((project) => project.folder)
}

export function getHome(): Promise<Home> {
  return get<Home>('/home')
}

/** What happened to a session, and the sessions that belong with it. */
export async function getAbout(id: string): Promise<About> {
  return adoptAbout(splitRef(id).server, await get<About>(`${sessionPath(id)}/about`))
}

/** What the editor opens for a session, and the worktrees of its repository that it can open. */
export interface EditorFolder {
  folder: string
  /** The user chose it. */
  chosen: boolean
  worktrees: { folder: string; branch: string; main?: boolean }[]
}

/** getEditorFolder is the folder that the editor opens for a session of this machine. */
export const getEditorFolder = (id: string): Promise<EditorFolder> => get(`${sessionPath(id)}/editor-folder`)

/** chooseEditorFolder keeps the worktree that the editor opens for a session; "" leaves it to the daemon. */
export const chooseEditorFolder = (id: string, folder: string): Promise<EditorFolder> => change('PUT', `${sessionPath(id)}/editor-folder`, { folder })

const gitQuery = (since: Since, folder: string) => ({ ...(since && { since }), ...(folder && { folder }) })

/** getFolderChanges asks git what changed in a folder of the session, for '' the one where the agent
 *  changed a file last. A fresh answer is read anew, also when the last one is only a moment old. */
export function getFolderChanges(id: string, since: Since = '', folder = '', fresh = false): Promise<FolderChanges> {
  const asked = new URLSearchParams({ ...gitQuery(since, folder), ...(fresh && { fresh: 'true' }) }).toString()
  return get<FolderChanges>(`${sessionPath(id)}/git${asked && `?${asked}`}`)
}

/** How one of the files changed that getFolderChanges lists for the same folder. */
export function getFileDiff(id: string, path: string, since: Since = '', folder = ''): Promise<FileDiff> {
  return get<FileDiff>(`${sessionPath(id)}/git/diff?${new URLSearchParams({ path, ...gitQuery(since, folder) })}`)
}

/** The session, or null when there is none of that id. */
export async function getSession(id: string): Promise<Session | null> {
  try {
    return (await ofServer(id, get<{ session: Session }>(sessionPath(id)))).session
  } catch (error) {
    if (error instanceof APIError && error.status === 404) return null
    throw error
  }
}

/** Starts a session on a server, '' for this one. */
export async function launchSession(request: LaunchRequest, server = ''): Promise<SessionResponse> {
  try {
    return await ofServer(refOf(server, 'new'), change<SessionResponse>('POST', serverPath(server, '/sessions'), request))
  } catch (error) {
    if (!server || !(error instanceof APIError) || !error.body.session_id) throw error
    throw new APIError(error.message, error.status, { ...error.body, session_id: refOf(server, error.body.session_id) })
  }
}

export function resumeSession(id: string, prompt?: string): Promise<ResumeResponse> {
  return ofServer(id, change<ResumeResponse>('POST', `${sessionPath(id)}/resume`, prompt ? { prompt } : undefined))
}

export function restartSession(id: string, runID: string): Promise<SessionResponse> {
  return ofServer(id, change<SessionResponse>('POST', `${sessionPath(id)}/restart`, { run_id: runID }))
}

export function killSession(id: string): Promise<KillResponse> {
  return ofServer(id, change<KillResponse>('POST', `${sessionPath(id)}/kill`))
}

export function deleteSession(id: string): Promise<DeleteResponse> {
  return change<DeleteResponse>('DELETE', sessionPath(id))
}

/** An empty label clears it. */
export async function updateSessionLabel(id: string, label: string): Promise<Session> {
  return (await ofServer(id, change<{ session: Session }>('PATCH', sessionPath(id), { label }))).session
}

/** A temporary session stays from now on. */
export async function keepSession(id: string): Promise<Session> {
  return (await ofServer(id, change<{ session: Session }>('PATCH', sessionPath(id), { temporary: false }))).session
}

/** Puts a session in a group, see `join` of LaunchRequest. '' leaves it to the server again. */
export async function moveSession(id: string, join: string): Promise<Session> {
  return (await ofServer(id, change<{ session: Session }>('PATCH', sessionPath(id), { join }))).session
}

// --- The conversations that the agents keep ---

export async function findConversations(agent: string, q: string, limit: number, signal?: AbortSignal, server = ''): Promise<ConversationList> {
  return adoptConversations(server, await get(serverPath(server, `/conversations?${new URLSearchParams({ agent, q, limit: String(limit) })}`), { signal }))
}

/** Goes on with a conversation in its own folder, as a session of the app. */
export function resumeConversation(id: string, request: { agent: string; by_user?: boolean; model?: string; effort?: string; permission_mode?: PermissionMode }, server = ''): Promise<ResumeResponse> {
  return ofServer(refOf(server, 'new'), change<ResumeResponse>('POST', serverPath(server, `/conversations/${encodeURIComponent(id)}/resume`), request))
}

// --- Messages between sessions ---

function messagePath(ref: string): string {
  const { server, id } = splitRef(ref)
  return serverPath(server, `/messages/${encodeURIComponent(id)}`)
}

/** Those to and from the session, without their texts. */
export async function listMessages(session: string): Promise<SessionMessage[]> {
  const { server, id } = splitRef(session)
  const { items } = await get<{ items: SessionMessage[] }>(serverPath(server, `/messages?session=${encodeURIComponent(id)}`))
  return items.map((message) => adoptMessage(server, message))
}

export async function getMessage(id: string): Promise<SessionMessage> {
  return adoptMessage(splitRef(id).server, (await get<{ message: SessionMessage }>(messagePath(id))).message)
}

/** Takes back one of which nothing was typed yet. */
export async function cancelMessage(id: string): Promise<SessionMessage> {
  return adoptMessage(splitRef(id).server, (await change<{ message: SessionMessage }>('DELETE', messagePath(id))).message)
}

export function getSnapshot(): Promise<Snapshot> {
  return get<Snapshot>('/sessions/derived')
}

export function getHealthz(): Promise<Healthz> {
  return get<Healthz>('/healthz')
}

export async function listRecovery(): Promise<RecoveryItem[]> {
  return (await get<{ items: RecoveryItem[] }>('/recovery')).items
}

export function getAgents(server = ''): Promise<Agents> {
  return ask(server, '/agents', isAgents)
}

/** getAgentVersions names the version of each agent's program. */
export function getAgentVersions(): Promise<AgentVersion[]> {
  return get<{ items: AgentVersion[] }>('/agents/versions').then((answer) => answer.items)
}

/** getAgentModels is what a configured agent offers to a new session, as getChatModels is for one
 *  that is there. A model's `id` is what launchSession takes. */
export async function getAgentModels(agent: string, server = ''): Promise<AgentModel[]> {
  const { models } = await get<{ models: AgentModel[] }>(serverPath(server, `/agents/${encodeURIComponent(agent)}/models`), chatRead())
  return server ? checked(models, isModels) : models
}

// --- The configuration ---

export function getConfig(signal?: AbortSignal): Promise<ConfigFile> {
  return get('/config', { signal })
}

/** Checks a text and saves nothing. */
export function validateConfig(text: string): Promise<ConfigCheck> {
  return change('POST', '/config/validate', { text })
}

/** Saves the text in the place of the file that has this revision. It is not in force yet. */
export function saveConfig(text: string, revision: string): Promise<ConfigFile> {
  return change('PUT', '/config', { text, revision })
}

/** Restarts the daemon with the saved file, and only with that revision if one is given. The sessions live on. */
export function applyConfig(revision?: string): Promise<{ restarting: boolean; started_at: string }> {
  return change('POST', '/config/apply', revision === undefined ? undefined : { revision })
}

/** Sends a test message through ntfy, as the text would, saved or not. */
export function testNtfy(text: string): Promise<void> {
  return change('POST', '/ntfy/test', { text })
}

// --- The agents' own configuration ---

export function getAgentConfig(): Promise<AgentConfig> {
  return get('/agent-config')
}

/** What the changes would do. It changes nothing. */
export function previewAgentConfig(changes: AgentChanges): Promise<AgentPlan> {
  return change('POST', '/agent-config/preview', { changes })
}

/** Does what the plan of that id showed, or refuses. */
export function saveAgentConfig(changes: AgentChanges, plan: string): Promise<AgentConfig> {
  return change('PUT', '/agent-config', { changes, plan })
}

// --- The first-run setup and the agents' hooks ---

export function getSetup(): Promise<SetupInfo> {
  return get('/setup')
}

/** The setup does not open by itself again. */
export async function finishSetup(): Promise<void> {
  await call('/setup/done', { method: 'POST' })
}

/** Asks a Python on the daemon's machine, so only for who chose SessionBay Tasks. */
export function getTasksSetup(): Promise<TasksSetup> {
  return get('/setup/tasks')
}

/** Removes the ticket engine. Boards and tickets stay. */
export function uninstallTasks(): Promise<TasksSetup> {
  return change('POST', '/setup/tasks/uninstall')
}

/** Installs the ticket engine. It answers at once, and the install goes on. */
export function installTasks(): Promise<TasksSetup> {
  return change('POST', '/setup/tasks/install')
}

export async function getHooks(): Promise<HookStatus[]> {
  return (await get<{ items: HookStatus[] }>('/hooks')).items
}

/** Does what `plan` says, which is what the user was shown, or refuses. */
export async function installHooks(plan: string[]): Promise<HookStatus[]> {
  return (await change<{ items: HookStatus[] }>('POST', '/hooks/install', { plan })).items
}

export async function approveHooks(plan: string[]): Promise<HookStatus[]> {
  return (await change<{ items: HookStatus[] }>('POST', '/hooks/approve', { plan })).items
}

// --- Updates of SessionBay ---

/** Asks for the newest release now, for the SessionBay of a server, '' for this one. */
export const lookForUpdate = (server = ''): Promise<UpdateStatus> => updateOf(server, '/update/check')

/** Only for a user who approved this version. The daemon restarts meanwhile. */
export const startUpdate = (version: string, server = ''): Promise<UpdateStatus> => updateOf(server, '/update', { version })

async function updateOf(server: string, path: string, body?: object): Promise<UpdateStatus> {
  const status = await change<UpdateStatus>('POST', serverPath(server, path), body)
  return server ? checked(status, isUpdate) : status
}

// --- VS Code ---

export function getEditorSetup(): Promise<EditorSetup> {
  return get('/editor')
}

/** Only for a user who accepted the license of this version. The install goes on after the answer. */
export function installEditor(version: string): Promise<EditorSetup> {
  return change('POST', '/editor/install', { accept_license: true, version })
}

/** The settings and extensions of the editor stay. */
export function uninstallEditor(): Promise<EditorSetup> {
  return change('POST', '/editor/uninstall')
}

let lastEditorTheme: Promise<unknown> = Promise.resolve()

/** Makes the editor look like this app in the given mode. Each call waits for the one before, so
 *  that the last mode asked for is the one that stays. */
export function setEditorTheme(mode: 'light' | 'dark', palette: string): Promise<unknown> {
  const done = lastEditorTheme.then(() => change('POST', '/editor/theme', { mode, palette }))
  lastEditorTheme = done.catch(() => {})
  return done
}

// --- Pull requests of GitHub ---

export function getPulls(): Promise<PullList> {
  return get<PullList>('/pulls')
}

/** Asks the daemon to read GitHub again. The answer is what is known now. */
export function refreshPulls(): Promise<PullList> {
  return change<PullList>('POST', '/pulls/refresh')
}

export function connectGitHub(on: boolean): Promise<PullList> {
  return change<PullList>('PUT', '/pulls/connection', { on })
}

export function getActionPrompt(action: string, ticket: { key: string; board: BoardRead }, agent?: string): Promise<ActionPrompt> {
  return watched(ticket.board.project, change<ActionPrompt>('POST', `/actions/${encodeURIComponent(action)}/prompt`, { ticket_key: ticket.key, ticket_project: ticket.board.project, ticket_board: ticket.board.id, origin: ticket.board.origin, agent }))
}

// --- Terminal ---

/** The address of the WebSocket of a live terminal. */
export const terminalUrl = (id: string) => `${resolveWsBase()}${sessionPath(id)}/terminal`

/** What a live terminal shows, with the lines scrolled off above it. */
export function getTerminalText(id: string): Promise<TerminalText> {
  return get<TerminalText>(`${sessionPath(id)}/terminal/text`)
}

/** Only what a live terminal shows now. */
export function getTerminalScreen(id: string): Promise<TerminalText> {
  return get<TerminalText>(`${sessionPath(id)}/terminal/text?screen=1`)
}

export const TERMINAL_CHECK_TIMEOUT_MS = 10_000

/** Rejects with the daemon's answer if it would not admit a viewer now. The browser does not
 *  tell a page why its WebSocket was refused. */
export async function checkTerminal(id: string): Promise<void> {
  await call(`${sessionPath(id)}/terminal/check?viewer=${PAGE_ID}`, { signal: AbortSignal.timeout(TERMINAL_CHECK_TIMEOUT_MS) })
}

export { getTerminalViews } from './terminalViews'

/** Gives a live terminal one photo: the daemon stores it and pastes its path. */
export async function sendTerminalPhoto(id: string, photo: Blob): Promise<void> {
  await call(`${sessionPath(id)}/terminal/photos`, { method: 'POST', headers: { 'Content-Type': photo.type }, body: photo })
}

// --- Chat ---

const CHAT_TIMEOUT_MS = 20_000
/** The daemon looks for a while whether the agent took the message. */
const CHAT_SEND_TIMEOUT_MS = 45_000

const chatPath = (id: string, what = '') => `${sessionPath(id)}/chat${what}`
const chatRead = () => ({ signal: AbortSignal.timeout(CHAT_TIMEOUT_MS) })

/** One page of a session's conversation: its end, or what is before or after a cursor that an
 *  earlier page gave. */
export function getChat(id: string, cursor?: { before: string } | { after: string }, queue = false, agent = ''): Promise<ChatPage> {
  const asked = new URLSearchParams({ ...cursor, ...(queue && { queue: '1' }), ...(agent && { agent }) }).toString()
  return get(chatPath(id, asked && `?${asked}`), chatRead())
}

/** An entry again, with the whole of its texts. */
export function getChatEntry(id: string, conversation: string, entry: string, agent = ''): Promise<ChatEntry> {
  return get(chatPath(id, `/entry?${new URLSearchParams({ conversation, entry, ...(agent && { agent }) })}`), chatRead())
}

/** One photo of an entry. */
export async function getChatPhoto(id: string, conversation: string, entry: string, n: number, agent = ''): Promise<Blob> {
  return (await call(chatPath(id, `/photo?${new URLSearchParams({ conversation, entry, n: String(n), ...(agent && { agent }) })}`), chatRead())).blob()
}

/** Types a message into the session. The daemon never types one id twice. `shell` runs the text as a
 *  shell line. */
export function sendChatMessage(id: string, message: { id: string; text: string; photos: string[]; start?: string; sure?: boolean; shell?: boolean }): Promise<ChatSent> {
  return change('POST', chatPath(id, '/messages'), message, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))
}

/** Going back takes a step for each message in between. */
const CHAT_EDIT_TIMEOUT_MS = 120_000

/** editChatMessage has the agent forget an earlier message and what came after it, and sends this
 *  instead. The daemon keeps the result under the message's id until forgetChatResult. */
export function editChatMessage(id: string, message: { id: string; text: string; photos: string[]; conversation: string; entry: string }): Promise<ChatSent> {
  return change('POST', chatPath(id, '/edits'), message, AbortSignal.timeout(CHAT_EDIT_TIMEOUT_MS))
}

/** What became of a message. It fails with 404 for one that never came. */
export function getChatMessage(id: string, message: string): Promise<ChatSent> {
  return get(chatPath(id, `/messages/${encodeURIComponent(message)}`), chatRead())
}

/** cancelChatLine takes a shell line back that still waits for the agent. */
export function cancelChatLine(id: string, message: string): Promise<{ cancelled: boolean }> {
  return change('DELETE', chatPath(id, `/messages/${encodeURIComponent(message)}`), undefined, AbortSignal.timeout(CHAT_TIMEOUT_MS))
}

const postAnswer = (session: string, body: object) =>
  change<ChatSent>('POST', chatPath(session, '/answers'), body, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))

/** Enters the answers, one for each question, where the agent asks. */
export const answerChatQuestion = (session: string, id: string, ref: ChatQuestionRef, answers: ChatAnswer[]) => postAnswer(session, { id, ...ref, answers })

/** Closes the question without an answer. */
export const declineChatQuestion = (session: string, id: string, ref: ChatQuestionRef) => postAnswer(session, { id, ...ref, decline: true })

/** getAgentScreen reads what holds the agent in place of its message box. */
export async function getAgentScreen(session: string): Promise<AgentScreen> {
  const screen = await get<AgentScreen>(chatPath(session, '/screen'), chatRead())
  // The link is what an MCP server gave, through whatever machine the agent runs on.
  return screen.servers?.link ? { ...screen, servers: { ...screen.servers, link: webUrl(screen.servers.link) } } : screen
}

/** getAgentReady says whether the agent has started. */
export function getAgentReady(session: string): Promise<{ ready: boolean }> {
  return get(chatPath(session, '/ready'), chatRead())
}

/** pressChatKey presses a key in the dialog on the agent's screen, if that still ends with `seen`. */
export const pressChatKey = (session: string, key: ChatKey, seen: ChatSeen) => actInDialog(session, { key, ...seen })

/** chooseChatLine chooses a line there that has no number. */
export const chooseChatLine = (session: string, line: string, seen: ChatSeen) => actInDialog(session, { line, ...seen })

/** enterSignInAddress gives the agent the address where the sign-in to an MCP server ended. */
export const enterSignInAddress = (session: string, address: string, seen: ChatSeen) => actInDialog(session, { address, ...seen })

function actInDialog(session: string, act: ChatSeen & ({ key: ChatKey } | { line: string } | { address: string })): Promise<{ pressed: boolean; reason?: ChatRefusal }> {
  return change('POST', chatPath(session, '/keys'), act, AbortSignal.timeout(CHAT_TIMEOUT_MS))
}

/** getChatSubagents lists the subagents that run and those that ended since the user's last message. */
export const getChatSubagents = async (session: string) => (await get<{ items: ChatSubagent[] }>(chatPath(session, '/agents'), chatRead())).items

/** getChatRunning lists the commands that the agent has left running, with the end of their output or without. */
export const getChatRunning = async (session: string, withOutput: boolean) =>
  (await get<{ items: RunningCommand[] }>(chatPath(session, withOutput ? '/running?output=1' : '/running'), chatRead())).items

/** getChatBeside is the file beside the conversation, without its text when that is the version `has`. */
export const getChatBeside = (session: string, has: string) => get<ChatBeside>(chatPath(session, `/beside?${new URLSearchParams({ has })}`), chatRead())

/** getChatPlan is the plan that the agent asks about on its screen. */
export const getChatPlan = (session: string) => get<ChatPlan>(chatPath(session, '/plan'), chatRead())

/** answerChatPlan makes a choice, 0 to close the dialog, while the agent still asks about that plan. */
export const answerChatPlan = (session: string, answer: { plan: string; number: number; label: string; own: string; reading: string }) =>
  change<Pick<ChatSent, 'outcome' | 'reason'>>('POST', chatPath(session, '/plan'), answer, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))

/** What the user asks of an agent that works: to stop, to read at once what it has queued, or to
 *  give that back. */
export type ChatAsk = 'stop' | 'send' | 'back'

/** askChatAgent asks it once. `known` is what the page sent, for the messages that come back. The
 *  daemon keeps the result under `request` until forgetChatResult, since they are nowhere else. */
export function askChatAgent(id: string, request: string, ask: ChatAsk, known: ChatMessage[]): Promise<ChatStopped | ChatQueueResult> {
  const body = { id: request, known, ...(ask !== 'stop' && { action: ask }) }
  return change('POST', chatPath(id, ask === 'stop' ? '/stop' : '/queue'), body, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))
}

/** getChatResult is the answer to askChatAgent or editChatMessage, for a page that lost it. */
export function getChatResult<T = ChatStopped | ChatQueueResult>(id: string, request: string): Promise<T> {
  return get(chatPath(id, `/results/${request}`), { signal: AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS) })
}

export async function forgetChatResult(id: string, request: string): Promise<void> {
  await call(chatPath(id, `/results/${request}`), { method: 'DELETE', signal: AbortSignal.timeout(CHAT_TIMEOUT_MS) })
}

export function getChatCommands(id: string): Promise<ChatOffer> {
  return get(chatPath(id, '/commands'), chatRead())
}

export async function getChatModels(id: string): Promise<AgentModel[]> {
  return (await get<{ models: AgentModel[] }>(chatPath(id, '/models'), chatRead())).models
}

/** getContextLimit is how long a conversation of the session can be with that model. */
export function getContextLimit(id: string, model: string, window: AgentSetup['window'] = ''): Promise<ContextLimit> {
  return get(chatPath(id, `/context-limit?${new URLSearchParams({ model, window })}`), chatRead())
}

/** chooseChatModel changes the model of this session alone, or its effort. `restart` says that the
 *  user confirmed to have the agent started again for it. */
export function chooseChatModel(id: string, model: string, effort = '', restart = false): Promise<ModelChosen> {
  return change('POST', chatPath(id, '/model'), { model, effort, ...(restart && { restart }) }, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))
}

/** answerChatModel answers what the agent asks about that choice, on the question that it has open. */
export function answerChatModel(id: string, model: string, effort = '', answer: 'yes' | 'no'): Promise<ModelChosen> {
  return change('POST', chatPath(id, '/model'), { model, effort, answer }, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))
}

/** getChatModes are the permission modes that the session can change to while it runs. */
export function getChatModes(id: string): Promise<ChatModesOffered> {
  return get(chatPath(id, '/modes'), chatRead())
}

/** chooseChatMode changes the permission mode until the agent is started again. `sure` says that the
 *  user confirmed one that asks less. */
export function chooseChatMode(id: string, mode: PermissionMode, sure: boolean): Promise<ModeChosen> {
  return change('POST', chatPath(id, '/mode'), { mode, sure }, AbortSignal.timeout(CHAT_SEND_TIMEOUT_MS))
}

/** Stores a photo for a later message and returns its name. */
export async function uploadChatPhoto(id: string, photo: Blob): Promise<string> {
  const res = await call(chatPath(id, '/photos'), { method: 'POST', headers: { 'Content-Type': photo.type }, body: photo })
  return ((await res.json()) as { name: string }).name
}

export async function getUploadedChatPhoto(id: string, name: string): Promise<Blob> {
  return (await call(chatPath(id, `/photos/${encodeURIComponent(name)}`), chatRead())).blob()
}

// --- Live feeds ---

function feed<T>(path: string, type: string, onData: (data: T) => void, onError?: () => void): WebSocket {
  const socket = new WebSocket(`${resolveWsBase()}${path}`, [feedSubprotocol])
  socket.onmessage = (event) => {
    let message: { type?: string; data: T }
    try {
      message = JSON.parse(event.data as string) as { type?: string; data: T }
    } catch (error) {
      console.warn(`A message of ${path} could not be read:`, error)
      return
    }
    if (message.type === type) onData(message.data)
  }
  socket.onerror = () => onError?.()
  return socket
}

export function createWebSocket(onData: (snapshot: Snapshot) => void, onError?: () => void): WebSocket {
  return feed('/ws', 'derived', onData, onError)
}

/** The live list of another server, null for one that cannot be used. */
export function createServerWebSocket(server: string, onData: (snapshot: Snapshot | null) => void): WebSocket {
  return feed<Snapshot>(serverPath(server, '/ws'), 'derived', (sent) => {
    let snapshot: Snapshot | null = null
    try {
      snapshot = adoptSnapshot(server, sent)
    } catch (error) {
      console.warn('The live list of a server was dropped:', error)
    }
    onData(snapshot)
  })
}

export function createNotificationsWebSocket(onData: (bell: Bell) => void, onError?: () => void): WebSocket {
  return feed<Bell>('/notifications/ws', 'notification', (bell) => onData(adoptBell(bell)), onError)
}

/** Takes a report away until its session or tool reports again. */
export async function dropProgress({ session, group_key }: Pick<Progress, 'session' | 'group_key'>): Promise<void> {
  await change('DELETE', `/progress?${new URLSearchParams(session ? { session } : { group: group_key })}`)
}

// --- The bell and web push ---

export async function getNotifications(limit?: number): Promise<{ items: Bell[] }> {
  const { items } = await get<{ items: Bell[] }>(limit && limit > 0 ? `/notifications?limit=${limit}` : '/notifications')
  return { items: items.map(adoptBell) }
}

export async function dismissNotification(id: number): Promise<void> {
  await change('POST', `/notifications/${id}/dismiss`)
}

export async function clearNotifications(): Promise<void> {
  await change('POST', '/notifications/clear')
}

export async function getAlertSwitches(): Promise<AlertSwitch[]> {
  return (await get<{ items: AlertSwitch[] }>('/notifications/kinds')).items
}

/** Turns one kind of alert on or off, and returns all of them. */
export async function setAlertSwitch(kind: AlertKind, on: boolean): Promise<AlertSwitch[]> {
  return (await change<{ items: AlertSwitch[] }>('PATCH', '/notifications/kinds', { kind, on })).items
}

/** The keys that the user gave to commands, for each kind of keyboard, as they are kept. */
export const getShortcuts = (): Promise<unknown> => get('/shortcuts')

/** Gives commands other keys, null for the ones they have by default; or resets a whole keyboard. Returns
 *  what is kept then. */
export const changeShortcuts = (keyboard: 'mac' | 'other', changes: Record<string, readonly string[] | null> | null): Promise<unknown> =>
  change('PATCH', '/shortcuts', changes ? { keyboard, changes } : { keyboard, reset: true })

export function getPushKey(): Promise<{ public_key: string }> {
  return get('/push/key')
}

/** Answers why the last alert to this device did not arrive, "" when it did. */
export async function subscribePush(request: PushSubscribeRequest): Promise<string> {
  const answer = await call('/push/subscription', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(request) })
  return answer.status === 200 ? ((await answer.json()) as { last_error: string }).last_error : ''
}

export async function testPush(request: { endpoint: string }): Promise<void> {
  await call('/push/test', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(request) })
}

export async function unsubscribePush(request: { endpoint: string }): Promise<void> {
  await call('/push/subscription', { method: 'DELETE', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(request) })
}
