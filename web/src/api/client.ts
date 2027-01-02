// The one owner of every address the app calls. The page and the API have one origin, and the
// login cookie goes along by itself: no script ever holds a credential.

import { PAGE_ID } from '@/lib/pageUse'
import type { AgentChanges, AgentConfig, AgentPlan } from './agentConfig'
import type { EditorSetup } from './editor'
import type { HookStatus, SetupInfo, TasksSetup } from './setup'
import type { BoardAt, BoardSettings, StartedMove, TaskBoards, TaskChange, TaskDetail, TaskHistory, TaskListing, TaskLook, TaskMade, TaskOutcome, TaskPlan, TaskProject, TaskQuery, TicketAt } from './tasks'
import type { UpdateStatus } from './update'
import { APIError } from './types'
import type {
  ChatModesOffered,
  About,
  ActionPrompt,
  AgentModel,
  AgentScreen,
  AgentSetup,
  Agents,
  APIErrorBody,
  Bell,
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
  ModeChosen,
  ModelChosen,
  PermissionMode,
  Progress,
  PushSubscribeRequest,
  RecoveryItem,
  ResumeResponse,
  Session,
  SessionList,
  SessionMessage,
  SessionListQuery,
  SessionResponse,
  Since,
  Snapshot,
  TerminalText,
} from './types'

const API_PREFIX = '/api'

/** The one protocol a feed's WebSocket offers, and the one the terminal's offers. */
export const feedSubprotocol = 'helmyard'
export const terminalSubprotocol = 'terminal'

/** Sent when the daemon no longer knows this browser: the app then shows the login page. */
export const AUTH_INVALID_EVENT = 'helmyard:auth-invalid'

export function resolveWsBase(): string {
  return window.location.origin.replace(/^http/, 'ws') + API_PREFIX
}

async function send(path: string, options?: RequestInit): Promise<Response> {
  const res = await fetch(`${window.location.origin}${API_PREFIX}${path}`, options)
  if (res.ok) return res
  let body: APIErrorBody = {}
  try {
    body = (await res.json()) as APIErrorBody
  } catch {
    // A proxy or a lost connection may give no JSON; the status still says what happened.
  }
  throw new APIError(body.error ?? `HTTP ${res.status} ${res.statusText} for ${path}`, res.status, body)
}

/** A call that needs the login: 401 means that it is over. */
async function call(path: string, options?: RequestInit): Promise<Response> {
  try {
    return await send(path, options)
  } catch (error) {
    if (error instanceof APIError && error.status === 401) window.dispatchEvent(new CustomEvent(AUTH_INVALID_EVENT))
    throw error
  }
}

async function get<T>(path: string, options?: RequestInit): Promise<T> {
  return (await call(path, options)).json() as Promise<T>
}

async function change<T>(method: 'POST' | 'PUT' | 'PATCH' | 'DELETE', path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = { method, signal }
  if (body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  return (await call(path, init)).json() as Promise<T>
}

const sessionPath = (id: string) => `/sessions/${encodeURIComponent(id)}`

// --- Login ---

/** Rejects with a 401 APIError when this browser is not logged in. */
export async function checkLogin(): Promise<void> {
  await send('/login')
}

export async function logIn(code: string): Promise<void> {
  await send('/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code }) })
}

export async function logOut(): Promise<void> {
  await send('/login', { method: 'DELETE' })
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

export function listSessions(query: SessionListQuery = {}): Promise<SessionList> {
  const search = listParams(query).toString()
  return get<SessionList>(search ? `/sessions?${search}` : '/sessions')
}

/** The same list, where each session has how it ended and what its agent said last. */
export function getHistory(query: SessionListQuery): Promise<History> {
  const params = listParams(query)
  params.set('history', 'true')
  return get<History>(`/sessions?${params}`)
}

export function getFolders(path: string, hidden: boolean): Promise<Folders> {
  return get<Folders>(`/folders?${new URLSearchParams({ path, ...(hidden && { hidden: '1' }) })}`)
}

/** The folders to offer where one is asked for, the one to take first at the front. */
export async function getFolderChoices(): Promise<string[]> {
  return (await get<{ folders: string[] }>('/folders/choices')).folders
}

export function getHome(): Promise<Home> {
  return get<Home>('/home')
}

/** What happened to a session, and the sessions that belong with it. */
export function getAbout(id: string): Promise<About> {
  return get<About>(`${sessionPath(id)}/about`)
}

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
    return (await get<{ session: Session }>(sessionPath(id))).session
  } catch (error) {
    if (error instanceof APIError && error.status === 404) return null
    throw error
  }
}

export function launchSession(request: LaunchRequest): Promise<SessionResponse> {
  return change<SessionResponse>('POST', '/sessions', request)
}

export function resumeSession(id: string, prompt?: string): Promise<ResumeResponse> {
  return change<ResumeResponse>('POST', `${sessionPath(id)}/resume`, prompt ? { prompt } : undefined)
}

export function killSession(id: string): Promise<KillResponse> {
  return change<KillResponse>('POST', `${sessionPath(id)}/kill`)
}

export function deleteSession(id: string): Promise<DeleteResponse> {
  return change<DeleteResponse>('DELETE', sessionPath(id))
}

/** An empty label clears it. */
export async function updateSessionLabel(id: string, label: string): Promise<Session> {
  return (await change<{ session: Session }>('PATCH', sessionPath(id), { label })).session
}

/** Says which ticket the session is about, or that it is about none. */
export async function linkSession(id: string, ticket: TicketAt | null): Promise<Session> {
  return (await change<{ session: Session }>('PATCH', sessionPath(id), { ticket: ticket ?? { key: '' } })).session
}

// --- The conversations that the agents keep ---

export function findConversations(agent: string, q: string, limit: number, signal?: AbortSignal): Promise<ConversationList> {
  return get(`/conversations?${new URLSearchParams({ agent, q, limit: String(limit) })}`, { signal })
}

/** Goes on with a conversation in its own folder, as a session of the app. */
export function resumeConversation(id: string, request: { agent: string; by_user?: boolean; model?: string; effort?: string; permission_mode?: PermissionMode }): Promise<ResumeResponse> {
  return change('POST', `/conversations/${encodeURIComponent(id)}/resume`, request)
}

// --- Messages between sessions ---

/** Those to and from the session, without their texts. */
export async function listMessages(session: string): Promise<SessionMessage[]> {
  return (await get<{ items: SessionMessage[] }>(`/messages?session=${encodeURIComponent(session)}`)).items
}

export async function getMessage(id: string): Promise<SessionMessage> {
  return (await get<{ message: SessionMessage }>(`/messages/${encodeURIComponent(id)}`)).message
}

/** Takes back one of which nothing was typed yet. */
export async function cancelMessage(id: string): Promise<SessionMessage> {
  return (await change<{ message: SessionMessage }>('DELETE', `/messages/${encodeURIComponent(id)}`)).message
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

export function getAgents(): Promise<Agents> {
  return get<Agents>('/agents')
}

/** getAgentModels is what a configured agent offers to a new session, as getChatModels is for one
 *  that is there. A model's `id` is what launchSession takes. */
export async function getAgentModels(agent: string): Promise<AgentModel[]> {
  return (await get<{ models: AgentModel[] }>(`/agents/${encodeURIComponent(agent)}/models`, chatRead())).models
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

/** Asks a Python on the daemon's machine, so only for who chose Helmyard Tasks. */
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

// --- Updates of Helmyard ---

/** Asks for the newest release now. */
export function lookForUpdate(): Promise<UpdateStatus> {
  return change('POST', '/update/check')
}

/** Only for a user who approved this version. The daemon restarts meanwhile. */
export function startUpdate(version: string): Promise<UpdateStatus> {
  return change('POST', '/update', { version })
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
export function setEditorTheme(mode: 'light' | 'dark'): Promise<unknown> {
  const done = lastEditorTheme.then(() => change('POST', '/editor/theme', { mode }))
  lastEditorTheme = done.catch(() => {})
  return done
}

// --- Tickets; these routes exist only with tasks on ---

const inBoard = ({ project, id }: BoardAt) => ({ project, board: id })
const at = (board: BoardAt, more: Record<string, string> = {}) => new URLSearchParams({ ...inBoard(board), ...more }).toString()

/** The projects that have tickets. No source is asked. */
export async function getTaskProjects(): Promise<TaskProject[]> {
  return (await get<{ projects: TaskProject[] }>('/tasks/projects')).projects
}

/** The source of a project's tickets and what each of its boards can do. */
export async function getTaskBoards(project: string): Promise<TaskBoards> {
  const told = await get<TaskBoards>(`/tasks?${new URLSearchParams({ project })}`)
  return { ...told, boards: told.boards.map((board) => ({ ...board, project })) }
}

/** The tickets of a board. `fresh` asks the source again, and waits for it. */
export function getTasks({ board, closed, q }: TaskQuery, fresh = false): Promise<TaskListing> {
  return get(`/tasks/tickets?${at(board, { ...(closed && { closed: 'true' }), ...(q && { q }), ...(fresh && { fresh: 'true' }) })}`)
}

export function getTask(board: BoardAt, key: string): Promise<TaskDetail> {
  return get(`/tasks/ticket?${at(board, { key })}`)
}

export function getTaskHistory(board: BoardAt, key: string): Promise<TaskHistory> {
  return get(`/tasks/history?${at(board, { key })}`)
}

export function createTask(board: BoardAt, fields: Record<string, string[]>): Promise<TaskMade> {
  return change('POST', '/tasks/create', { ...inBoard(board), fields })
}

/** `confirmed` are the keys that may be changed although somebody works on them. */
export async function changeTasks(board: BoardAt, changes: TaskChange[], confirmed: string[] = []): Promise<TaskOutcome[]> {
  return (await change<{ outcomes: TaskOutcome[] }>('POST', '/tasks/change', { ...inBoard(board), changes, confirmed })).outcomes
}

/** What the plan would do. Nothing changes. */
export function lookTasks(board: BoardAt, plan: TaskPlan): Promise<TaskLook> {
  return change('POST', '/tasks/look', { ...inBoard(board), ...plan })
}

/** Does what the look with this code told. If the board has changed since, it only looks again. */
export function applyTasks(board: BoardAt, plan: TaskPlan, code: string, confirmed: string[] = []): Promise<TaskLook> {
  return change('POST', '/tasks/apply', { ...inBoard(board), ...plan, code, confirmed })
}

export async function commentTask(board: BoardAt, key: string, text: string): Promise<void> {
  await change('POST', '/tasks/comment', { ...inBoard(board), key, text })
}

export function getActionPrompt(action: string, ticket: { key: string; board: BoardAt }, agent?: string): Promise<ActionPrompt> {
  return change<ActionPrompt>('POST', `/actions/${encodeURIComponent(action)}/prompt`, { ticket_key: ticket.key, ticket_project: ticket.board.project, ticket_board: ticket.board.id, agent })
}

/** Tells that a session was started from the ticket, which a setting then moves. */
export function startedTask(board: BoardAt, key: string): Promise<StartedMove> {
  return change('POST', '/tasks/started', { ...inBoard(board), key })
}

export function getTaskSettings(board: BoardAt): Promise<BoardSettings> {
  return get(`/tasks/settings?${at(board)}`)
}

/** Rejects with what is wrong, and writes nothing. */
export async function checkTaskSettings(board: BoardAt, text: string, revision: string): Promise<void> {
  await change('POST', '/tasks/settings/check', { ...inBoard(board), text, revision })
}

/** Gives the new revision. */
export function saveTaskSettings(board: BoardAt, text: string, revision: string): Promise<{ revision: string }> {
  return change('PUT', '/tasks/settings', { ...inBoard(board), text, revision })
}

// --- Terminal ---

/** What a live terminal shows, with the lines scrolled off above it. */
export function getTerminalText(id: string): Promise<TerminalText> {
  return get<TerminalText>(`${sessionPath(id)}/terminal/text`)
}

/** Only what a live terminal shows now. */
export function getTerminalScreen(id: string): Promise<TerminalText> {
  return get<TerminalText>(`${sessionPath(id)}/terminal/text?screen=1`)
}

const TERMINAL_CHECK_TIMEOUT_MS = 10_000

/** Rejects with the daemon's answer if it would not admit a viewer now. The browser does not
 *  tell a page why its WebSocket was refused. */
export async function checkTerminal(id: string): Promise<void> {
  await call(`${sessionPath(id)}/terminal/check?viewer=${PAGE_ID}`, { signal: AbortSignal.timeout(TERMINAL_CHECK_TIMEOUT_MS) })
}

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
export function getAgentScreen(session: string): Promise<AgentScreen> {
  return get(chatPath(session, '/screen'), chatRead())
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

export function createNotificationsWebSocket(onData: (bell: Bell) => void, onError?: () => void): WebSocket {
  return feed('/notifications/ws', 'notification', onData, onError)
}

/** Takes a report away until its session or tool reports again. */
export async function dropProgress({ session, group_key }: Pick<Progress, 'session' | 'group_key'>): Promise<void> {
  await change('DELETE', `/progress?${new URLSearchParams(session ? { session } : { group: group_key })}`)
}

// --- The bell and web push ---

export function getNotifications(limit?: number): Promise<{ items: Bell[] }> {
  return get(limit && limit > 0 ? `/notifications?limit=${limit}` : '/notifications')
}

export async function dismissNotification(id: number): Promise<void> {
  await change('POST', `/notifications/${id}/dismiss`)
}

export async function clearNotifications(): Promise<void> {
  await change('POST', '/notifications/clear')
}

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
