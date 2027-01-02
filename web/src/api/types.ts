import type { EditorUpdateStatus } from './editor'
// The shapes of the daemon's API (internal/api), field by field.

import type { UpdateStatus } from './update'
import type { ModelChosen, ModelQuestion } from './modelChoice'
import type { QuotaWindow, UsageLimit } from './limits'
export type { QuotaWindow, UsageLimit }

export type { ModelChosen, ModelQuestion }

export type SessionState = 'pending' | 'running' | 'stopping' | 'dead'
export type Harness = 'claude' | 'codex'
/** What a session runs: an agent, or only a shell. */
export type SessionHarness = Harness | 'shell'
export type PermissionMode = 'ask' | 'accept_edits' | 'plan' | 'auto' | 'yolo'
export type Recovery = 'resume' | 'continue' | 'ask' | 'off'

export interface Session {
  id: string
  /** The label, or else a name made of the folder. */
  name: string
  label?: string
  /** "shell" for a session without an agent. An agent can have that name too: harness tells. */
  agent: string
  harness: SessionHarness
  model: string
  /** The reasoning effort it was given, absent for the agent’s own. */
  effort?: string
  permission_mode: PermissionMode
  cwd: string
  tmux_session: string
  attach_command: string
  /** The agent's own conversation. */
  session_id: string
  state: SessionState
  /** The agent has ended and its terminal is a plain shell. */
  agent_exited: boolean
  /** The status that agent ended with, where it is known. */
  exit_code?: number
  /** Resume has something to reopen. */
  resumable: boolean
  /** Identifies the live run that the server offers to restart. */
  restart_run_id?: string
  ticket_key?: string
  group_name?: string
  group_key: string
  parent_id?: string
  action?: string
  recovery?: Recovery
  /** It is stopped once its work is finished and it was idle for a while. */
  temporary?: boolean
  created_at: string
  updated_at: string
}

/** A session in the snapshot. */
export interface LiveSession extends Session {
  activity?: Activity
  activity_held?: boolean // `activity` is from a moment ago: nothing tells how it stands now
  left_running?: boolean // "working" only by what it left running: no turn runs
  /** There while the session can be marked unread, and what marking it names. */
  seen_end_key?: string
  /** The live session that looks after this one. */
  helper_of?: string
  /** The nearest live session above this one. An older server has only `helper_of`. */
  under?: string
  /** The configured project it belongs to, absent for none and from an older server. */
  project?: string
  last_activity?: string
  latest?: LatestOutput
  /** The usage or rate limit that stopped its agent, absent while it can work. */
  paused?: UsageLimit
  /** How much of its usage limits a running Codex last wrote is used. */
  quota?: QuotaWindow[]
  /** What waits to be typed into it, in order. */
  mail?: SessionMessage[]
}

/** What a session or a tool reports of its work. It is shown and means nothing to the app. */
export interface Progress {
  /** Who reports; absent for a report that a tool made for the group itself. */
  session?: string
  group_key: string
  title?: string
  steps?: string[]
  /** The number of the step under way, from 1. */
  current?: number
  status?: string
  blocker?: string
  links?: { label: string; url: string }[]
  updated_at: string
}

/** A message from one session to another, or a notice of SessionBay about one. */
export interface SessionMessage {
  id: string
  kind: 'message' | 'notice'
  to: string
  /** The sending session, absent for a program outside any. */
  from?: string
  from_name?: string
  state: 'waiting' | 'typing' | 'delivered' | 'unclear' | 'refused' | 'expired' | 'cancelled'
  /** Its state, and why it waits, in words. */
  says: string
  created_at: string
  expires_at: string
  /** Only when it is asked for by itself, and until it has ended. */
  text?: string
}

/** The last thing an agent did or said. */
export interface LatestOutput {
  /** The kind of tool, absent for what it said. */
  verb?: ChatVerb
  text: string
}

export type Asks = 'question' | 'dialog' | 'plan' | 'message'
/** An alert can also be about a usage limit, which waits for nobody. */
export type BellAsks = Asks | 'limit' | 'new_device' | 'pr_failed' | 'pr_ready' | 'pr_review'

/** How the server says a session stands; absent when nobody can tell. */
export type Activity = 'needs_you' | 'finished' | 'working' | 'idle'

/** One thing that waits for the user. */
export interface Wait {
  /** Identifies a completed turn even if its marker changes. */
  turn_key?: string
  key: string
  name: string
  ledger_id?: string
  session_id: string
  cwd: string
  ticket_key?: string
  group_key?: string
  asks: Asks
  prompt?: string
  plan_preview?: string
  message: string
  since: string
  /** The app did not start this session, so it has no page. */
  outside: boolean
  /** Only its terminal can take the answer, such as a login. */
  in_terminal?: boolean
}

export type GroupKind = 'epic' | 'ticket' | 'name' | 'parent_session' | 'folder'

export interface GroupInfo {
  title: string
  kind: GroupKind
  ticket_key?: string
  url?: string
}

export interface Group extends GroupInfo {
  key: string
  session_ids: string[]
  live: number
  needs_you: number
  last_activity: string | null
}

export interface Snapshot {
  /** The sessions that have not ended. */
  sessions: LiveSession[]
  needs_you: Wait[]
  groups: Group[]
  /** Of these groups, the latest first. */
  progress: Progress[]
  projects?: import('./projects').ProjectFolder[]
  recovery_count: number
  unparseable_count: number
  /** How many sessions of a newer server this page cannot show. The page counts them, not the daemon. */
  left_out?: number
  updated_at: string
  /** When the tickets last changed: read them again. Absent with tasks off. */
  tickets_updated_at?: string
  /** The user's pull requests in numbers, only while they are read. */
  pulls?: PullCounts
}

/** `updated_at` moves when the list or a problem did: read them again. */
export interface PullCounts {
  failed: number
  ready: number
  running: number
  waiting: number
  review: number
  updated_at: string
}

export type PullGroup = 'failed' | 'ready' | 'running' | 'waiting'

export interface PullChecks {
  total: number
  passed: number
  failed: number
  running: number
  /** Never finished: cancelled or stale. */
  stopped?: number
  /** There are more than were read: the numbers are "at least". */
  more?: boolean
  failures?: { name: string; url?: string }[]
}

/** One open pull request. A review request has no group, reason, notes or checks. */
export interface Pull {
  id: string
  role: 'mine' | 'review'
  repo: string
  number: number
  title: string
  url?: string
  author?: string
  branch: string
  base: string
  draft: boolean
  auto_merge: boolean
  group?: PullGroup
  reason?: string
  notes?: string[]
  checks?: PullChecks
  since?: string
  updated_at: string
}

export interface PullList {
  status: 'missing' | 'off' | 'on'
  login?: string
  fetched_at?: string
  stale: boolean
  refreshing: boolean
  truncated: boolean
  partial: boolean
  error?: { reason: string; message: string; since: string; retry_at?: string; must_wait?: boolean }
  items: Pull[]
}

export interface Healthz {
  status: string
  ws_clients?: number
  time?: string
  default_cwd?: string
  unparseable_count?: number
  derived_updated_at?: string
  /** Of each harness, whether the app's hooks are installed. */
  hooks?: Partial<Record<Harness, boolean>>
  /** A new install, which nobody set up yet. */
  setup?: boolean
  /** Where tickets come from; anything but "jira" means there is no Tasks page. */
  tasks?: 'off' | 'jira'
  /** The experimental Jira is turned on. Without, the pages say nothing of it. */
  jira?: boolean
  /** theme.palette of the configuration. */
  palette?: string
  /** theme.clock of the configuration: the clock on the home page. */
  clock?: boolean
  /** VS Code, which the daemon serves at /vscode/ to a browser that is logged in. */
  editor?: { installed: boolean; running: boolean }
  /** The version of SessionBay itself. */
  version?: string
  /** Newer releases; absent for a build from the source. */
  update?: UpdateStatus
  editor_update?: EditorUpdateStatus
  alerts?: { browser: boolean; push: boolean; ntfy?: boolean; seen_within_minutes?: number }
  /** The pull requests of GitHub; absent without the program gh. */
  github?: 'off' | 'on'
}

export interface SessionList {
  items: Session[]
  page: number
  limit: number
  total: number
  /** Of the groups of this page's sessions; the snapshot leaves out ended ones. */
  groups?: Record<string, GroupInfo>
}

export interface SessionListQuery {
  page?: number
  limit?: number
  state?: SessionState
  include_dead?: boolean
  q?: string
  /** Only those of the agent, or of the folder. */
  agent?: string
  cwd?: string
  /** What was started last comes first, or what changed last. */
  order?: 'started' | 'changed'
}

// --- The home page, the history and the side of a session ---

/** How a run ended. */
export type Outcome = 'finished' | 'crashed' | 'stopped' | 'lost' | 'rebooted' | 'not_started'

export interface RunEnd {
  outcome: Outcome
  exit_code?: number
  at: string
}

/** A session with what became of it. */
export interface PastSession extends Session {
  /** Absent while its latest run goes on. */
  end?: RunEnd
  last_message?: string
}

export interface History extends Omit<SessionList, 'items'> {
  items: PastSession[]
  /** How many of this page a newer server has that cannot be shown. The page counts them, not the daemon. */
  left_out?: number
}

/** A folder to work in. */
export interface Project {
  folder: string
  name: string
  /** The ticket project that opens here. */
  key?: string
  branch?: string
  sessions: number
  live: number
  last_used?: string
}

/** One thing that happened to a session: a start, an end, or a wait for the user. */
export interface Happening {
  at: string
  what: Outcome | 'started' | 'resumed' | 'asked' | 'turn_ended' | 'undelivered' | 'paused'
  /** Absent for a session that the app did not start. */
  session_id?: string
  name: string
  harness?: SessionHarness
  exit_code?: number
  message?: string
}

/** How busy the machine is; sizes in bytes, and 0 for what is not known. */
export interface HostLoad {
  /** The averages of 1, 5 and 15 minutes, in processors. */
  load: [number, number, number]
  cpus: number
  memory_used: number
  memory_total: number
  disk_used: number
  disk_total: number
  uptime_seconds: number
}

export interface Home {
  recent: PastSession[]
  projects: Project[]
  activity: Happening[]
  /** The last days with today at the end. */
  days: { day: string; started: number }[]
  /** All sessions there have been. */
  sessions: number
  host?: HostLoad
}

export interface RelatedSession {
  id: string
  name: string
  agent: string
  harness: SessionHarness
  state: SessionState
  agent_exited: boolean
  created_at: string
  end?: RunEnd
}

export interface About {
  timeline: Happening[]
  parent?: RelatedSession
  /** All that started it, the ended ones too, the outermost first. An older server has only `parent`. */
  started_by?: RelatedSession[]
  helpers: RelatedSession[]
  /** Other live ones of the same ticket, and then those of the same epic. */
  same_work: RelatedSession[]
  /** Others in the same folder. */
  nearby: RelatedSession[]
  ticket?: { key: string; title?: string; url?: string }
}

export type FileChange = 'added' | 'modified' | 'deleted' | 'renamed' | 'untracked' | 'conflict'

export interface ChangedFile {
  path: string
  from?: string
  change: FileChange
  staged?: boolean
  /** Lines; absent where there are none, or where they were not counted. */
  added?: number
  removed?: number
  /** It can hold a password or a key: only its name is told. */
  secret?: boolean
  why?: NoDiff
}

/** Why there is no diff of a file to show. */
export type NoDiff = 'binary' | 'empty' | 'mode' | 'name' | 'large' | 'repository' | 'other'

/** What a repository is compared with: its last commit, or where its branch left the main one. */
export type Since = '' | 'branch'

/** What changed in a folder of a session. */
export interface FolderChanges {
  /** Absent for a folder without one. */
  repository?: Repository
  /** What to ask for the diffs with. */
  folder?: string
  /** The repositories that the session works in. */
  folders: string[]
  /** The conversation is so long that a folder from its start can be missing. */
  partial?: boolean
}

/** What changed in a repository since its last commit, or since its branch began. */
export interface Repository {
  root: string
  /** Absent when no branch is checked out. */
  branch?: string
  commit?: string
  /** The branch that this one left, only for 'branch' and absent when git knows none. */
  base?: string
  upstream?: string
  ahead: number
  behind: number
  files: ChangedFile[]
  added: number
  removed: number
  commits: { id: string; subject: string; at: string }[]
  /** More files changed than are listed, and how many: absent when they are too many to count. */
  truncated?: boolean
  more?: number
}

export interface FileDiff {
  path: string
  text: string
  cut?: boolean
  why?: NoDiff
  /** It can hold a password or a key, so there is no text. */
  secret?: boolean
}

export interface LaunchRequest {
  /** A person starts it here. */
  by_user?: boolean
  /** Only a shell: it takes nothing of an agent. */
  shell?: true
  agent?: string
  model?: string
  /** One of those that the model offers. */
  effort?: string
  permission_mode?: PermissionMode
  cwd?: string
  prompt?: string
  label?: string
  ticket_key?: string
  group?: string
  /** The group to start in, as lib/groups says it. Not with group, and unknown to an older server. */
  join?: string
  action?: string
  recovery?: Recovery
  parent_id?: string
}

export interface SessionResponse {
  session: Session
  attach_command: string
}

export interface ResumeResponse extends SessionResponse {
  already_running: boolean
}

export interface KillResponse extends SessionResponse {
  outcome: 'completed' | 'accepted-pending'
  reason?: string
}

export interface DeleteResponse {
  deleted: boolean
  id: string
}

export interface RecoveryItem {
  session: Session
  waiting: boolean
  after_reboot: boolean
  reason: string
}

export interface Agent {
  name: string
  harness: Harness
  /** The only ones it takes, when there are any. */
  models: string[]
  /** It does not run its maker's models. */
  other_provider?: boolean
}

/** A conversation that an agent keeps on this machine, whoever started it. */
export interface Conversation {
  id: string
  title?: string
  /** Messages to the agent. */
  first?: string
  last?: string
  cwd: string
  folder_gone?: boolean
  branch?: string
  updated_at: string
  /** The session that has it, or had it last. */
  session?: { id: string; name: string; live: boolean; /** The mode it is resumed with; absent when resuming makes a new session. */ keeps_mode?: PermissionMode }
  open_elsewhere?: boolean
}

export interface ConversationList {
  agent: string
  items: Conversation[]
  more: boolean
  /** How many were not looked at yet: the same question again goes on with them. */
  unread: number
}

export interface Agents {
  default: string
  permission_mode: PermissionMode
  items: Agent[]
  /** Configured agents that cannot be started now. */
  unavailable?: { name: string; harness: Harness; reason: string }[]
  /** The default agent, when it is one of those. */
  default_missing?: string
}

export interface TerminalText {
  text: string
  /** A full-screen program owns the terminal, so there is no scrollback. */
  screen_only: boolean
}

export interface Bell {
  id: number
  /** That of the wait it tells of. Those of an older daemon have none. */
  key?: string
  timestamp: string
  edge: string
  title: string
  ledger_id?: string
  session_id: string
  cwd: string
  ticket_key?: string
  asks: BellAsks
  prompt?: string
  message: string
  in_terminal?: boolean
  /** The key of the server where it rang, absent for this one. */
  server?: string
  /** The page that it leads to, absent for one of a session. */
  page?: string
  /** It tells of this browser's own login. */
  own?: boolean
}

/** A kind of alert that has a switch. */
export type AlertKind = 'question' | 'dialog' | 'plan' | 'message' | 'limit' | 'pr_failed' | 'pr_ready' | 'pr_review' | 'undelivered'

export interface AlertSwitch {
  kind: AlertKind
  on: boolean
}

/** A browser that is logged in. */
export interface Login {
  id: string
  /** Empty for a login from before there were names. */
  name: string
  created_at: string
  /** Written down once an hour at most. */
  last_used_at: string
  /** It holds a connection open now. */
  active: boolean
  /** It is the browser that asks. */
  current: boolean
}

export interface PushSubscribeRequest {
  endpoint: string
  keys: { p256dh: string; auth: string }
}

// --- Tickets ---

/** An action of the configuration that a ticket matches. */
export interface TicketAction {
  name: string
  label: string
  agent?: string
}

export interface Ticket {
  key: string
  url?: string
  project: string
  title?: string
  type?: string
  status?: string
  status_category?: string
  labels: string[]
  epic_key?: string
  is_epic: boolean
  mine: boolean
  /** Jira did not return it. */
  missing: boolean
  /** The sessions that have not ended. */
  session_ids: string[]
  /** In the configuration's order: the first is the main button. */
  actions: TicketAction[]
}

export interface TicketsError {
  reason: string
  message: string
  since: string
  retry_at?: string
  /** Jira is not asked before retry_at, also not by the user. */
  must_wait?: boolean
}

export interface TicketList {
  mode: string
  items: Ticket[]
  fetched_at?: string
  stale: boolean
  refreshing: boolean
  truncated: boolean
  /** How many of the user's tickets have a key that ticket_pattern does not match. */
  hidden: number
  error?: TicketsError
}

/** An action's template filled in for one ticket. Nothing has started. */
export interface ActionPrompt {
  prompt: string
  agent: string
  cwd: string
  label: string
  /** What of the ticket's text the prompt holds, as "title". */
  uses: string[]
  /** The placeholders that nothing was known for. */
  unfilled: string[]
}

export interface APIErrorBody {
  error?: string
  reason?: string
  /** What the user runs so that it works the next time. */
  command?: string
  /** The photo of a message that is no longer stored. */
  photo?: string
  /** A start that failed left this session: look at it rather than start another. */
  session_id?: string
  state?: SessionState
  /** What is wrong in a configuration. */
  problems?: ConfigProblem[]
  /** The repositories to choose from when one could not be read. */
  folders?: string[]
}

// --- The configuration ---

export interface ConfigProblem {
  line?: number
  /** The key, such as agents.work.models. */
  path?: string
  reason: string
}

/** One key of the file. A * in the path stands for a name that the user chooses. */
export interface ConfigField {
  path: string
  type: 'text' | 'number' | 'choice' | 'flag' | 'list' | 'folder' | 'folders' | 'command' | 'pattern' | 'secret' | 'prompt' | 'servers' | 'group'
  choices?: string[]
  /** What holds without the key; absent where that depends on others. */
  default?: string | number | boolean | string[]
  description: string
}

/** Where a secret is. One of these is set. */
export interface ConfigSecret {
  env?: string
  file?: string
  command?: string[]
}

/** The settings with the defaults filled in: what the page needs of them. */
export interface ConfigSettings {
  theme?: { palette: string }
  agents: { name: string; command: string[]; base_url: string; api_key: ConfigSecret | null }[]
  shell: string[]
  tasks: { token: ConfigSecret | null }
  permissions: PermissionMode
  allowed_origins: string[]
  listen?: string
  public_url?: string
  alerts?: { phone?: boolean; ntfy?: NtfySettings }
}

/** How alerts reach an ntfy topic. */
export interface NtfySettings {
  enabled: boolean
  server: string
  topic: string
  token_env: string
  include_text: boolean
}

/** What a text comes to. */
export interface ConfigCheck {
  valid: boolean
  problems: ConfigProblem[]
  warnings: string[]
  /** null for a text that is not valid. */
  settings: ConfigSettings | null
  /** The top keys that differ from what the daemon runs with. */
  changed: string[]
}

export interface ConfigFile extends ConfigCheck {
  path: string
  exists: boolean
  revision: string
  text: string
  /** Why the text is not shown. */
  withheld?: string
  fields: ConfigField[]
  restart: { needed: boolean; available: boolean; how?: string; look?: string }
  started_at: string
  /** An address that the remote access adds behind allowed_origins. */
  remote_origin?: string
  backup?: string
}

// --- Chat ---

export type ChatVerb = 'read' | 'edit' | 'run' | 'search' | 'fetch' | 'agent' | 'ask' | 'other'

export interface ChatQuestion {
  text: string
  multi?: boolean
  options?: { label: string; description?: string }[]
}

/** One call of a tool. */
export interface ChatTool {
  id?: string
  verb: ChatVerb
  target: string
  /** The whole of a target that does not fit on one line. */
  input?: string
  questions?: ChatQuestion[]
  /** The agent goes on without the answer. */
  async?: boolean
}

/** What came of a call. `for` is the call's id, `task` that of background work it started. */
export interface ChatResult {
  for?: string
  task?: string
  status: 'done' | 'failed' | 'running'
  output?: string
  /** The length of the whole output, or of the file that was read. */
  lines?: number
  /** What the call did to files, whichever tool it was. */
  changes?: ChatChange[]
  /** So many files more were changed than are named. */
  more_changes?: number
  ms?: number
  /** How a shell line ended, when the agent says so and it was no success. */
  exit?: number
  answers?: { question: string; answer: string }[]
}

/** What a call did to one file. */
export interface ChatChange {
  /** Absent when only the call's target has it. */
  path?: string
  kind?: 'new' | 'deleted'
  added?: number
  removed?: number
  /** Unified, and only the beginning of a long one: see getChatEntry. */
  diff?: string
  /** The length of the whole diff, absent when the agent kept none. */
  lines?: number
}

/** One thing in a conversation. Its id is its place in the transcript: "<offset>.<n>". */
export interface ChatEntry {
  id: string
  kind: 'user' | 'text' | 'photos' | 'plan' | 'tool' | 'finished' | 'interrupted' | 'compacted' | 'skipped' | 'unknown' | 'shell'
  at?: string
  text?: string
  /** Where to resume paging in either direction around a skipped record. */
  older?: string
  newer?: string
  /** Who wrote it, for what is of kind "user" and not the user's: another session, or SessionBay. */
  from?: string
  /** A message that is a shell line of the user, "! …". */
  shell?: boolean
  /** Words that stand with the result of a call. They cannot be edited. */
  beside?: true
  /** Its texts are longer than what is here: see getChatEntry. */
  cut?: boolean
  photos?: number
  ms?: number
  tool?: ChatTool
  result?: ChatResult
}

export interface ChatPage {
  conversation: string
  /** The oldest first. */
  entries: ChatEntry[]
  /** The cursor of the page before this one, absent at the start of the conversation. */
  older?: string
  /** The last message of the user before this page. Not set after a cursor. */
  prompt?: { id: string; text: string }
  /** The cursor of what comes after this page. */
  newer?: string
  /** There is already something after `newer`. */
  more?: boolean
  /** The last thing the page says about the agent's turn. */
  turn?: 'running' | 'ended'
  /** Since when the agent says that it waits for the user. */
  idle_since?: string
  /** What the agent has yet to read, absent when that is not known. */
  queued?: { text: string }[]
  /** What the agent writes now. The conversation gets it when it is complete. */
  draft?: ChatDraft
  /** What the agent runs with, as the conversation tells: after a cursor only what changed. */
  setup?: ChatSetup
  /** What the agent itself said that it runs with now. It can be newer than its conversation. */
  reported?: AgentSetup
  /** When the agent was started. */
  started?: string
}

export interface ChatDraft {
  id: string
  text: string
  /** When its first line came. */
  at: string
}

/** What an agent runs with. What is not known is absent. */
export interface AgentSetup {
  /** The readable name of its model. */
  model?: string
  /** What the provider calls that. */
  model_id?: string
  /** The size of its context where it has two, absent when that is not known. */
  window?: '' | 'usual' | 'larger'
  effort?: string
  /** In plain words what it may do without asking. */
  mode?: string
}

export interface ChatSetup extends AgentSetup {
  context?: ChatContextSize
}

/** How long a conversation can be, 0 when nobody knows. */
export interface ContextLimit {
  limit: number
  /** The agent sums the conversation up there. */
  compacts: boolean
}

export interface ChatContextSize extends ContextLimit {
  /** What the agent's last request had, 0 when it has been summed up since. */
  tokens: number
  /** The model it was with. */
  model?: string
}

/** A model that an agent offers. */
export interface AgentModel {
  id: string
  /** What the agent's own menu calls it. */
  name: string
  description?: string
  /** The readable name of the model that answers then. */
  runs: string
  /** The least first. */
  efforts?: string[]
  /** The menu of the running agent is without it, so the agent has to be started again. */
  restart?: boolean
}

export interface ChatModesOffered {
  modes: PermissionMode[]
  /** The one that the agent was started with. */
  began: PermissionMode | ''
  /** What the agent's screen tells, '' when it does not. */
  now: PermissionMode | ''
  harness: SessionHarness
}

export interface ModeChosen {
  /** `unsure`: it asks less than now, which the user has to confirm. `missing`: the agent went
   *  through its modes, and this one is not among them. `looser`: it was left in one on the way,
   *  which asks less than both. */
  outcome: Exclude<ModelChosen['outcome'], 'asks' | 'gone'> | 'unsure' | 'missing' | 'looser' | 'after-turn'
  reason?: ChatRefusal
  /** The one that the agent showed last, absent when it did not tell. */
  mode?: PermissionMode
}

/** A message as the user wrote it. */
export interface ChatMessage {
  text: string
  /** Names of stored photos. */
  photos: string[]
}

export type ChatRefusal = 'not-found' | 'dead' | 'busy' | 'question' | 'draft' | 'subagent' | 'side-pane' | 'unchecked' | 'command' | 'not-submitted' | 'queue' | 'unkept' | 'answered' | 'changed' | 'unfound' | 'terminal' | 'unsure' | 'default' | 'model' | 'stays' | 'unanswered' | 'unseen' | 'address' | 'shell-busy' | 'shell-waiting' | 'shell-menu' | 'shell-dropped' | 'shell-cancelled' | 'shell-unread' | 'shell-left' | 'shell-mode'

/** Something that a message can call by its name, such as "/compact". */
export interface ChatCommand {
  name: string
  description?: string
  /** What can follow the name. */
  hint?: string
  /** It is no part of the agent's program. */
  skill?: boolean
  /** It stands on top, asks before it is sent, counts for new sessions too, chooses the model, is in
   *  Chat elsewhere, or is for the terminal alone. */
  rule?: 'first' | 'ask' | 'default' | 'model' | 'elsewhere' | 'terminal'
  /** It gives something up, such as the conversation so far. */
  loses?: boolean
  /** By itself it only opens or shows something. */
  shows?: boolean
}

/** What the agent is known to offer. */
export interface ChatOffer {
  commands: ChatCommand[]
  /** The ones built into its program are still being read. */
  loading?: boolean
}

/** What became of a message from Chat. */
export interface ChatSent {
  id: string
  /** A shell line can be 'waiting' until the agent is free. */
  outcome: 'delivered' | 'unconfirmed' | 'refused' | 'waiting'
  /** Why nothing was typed. */
  reason?: ChatRefusal
  /** An error the agent displayed while SessionBay was composing the message. */
  detail?: string
  /** The command waits in the terminal for a choice. */
  opened_menu?: boolean
  /** The agent works, and keeps the message until it reads it. */
  queued?: boolean
  /** The agent forgot the earlier message that this one takes the place of. */
  went_back?: boolean
}

/** The plan that the agent wants approved. */
export interface ChatPlan {
  /** Empty when it is not known to be the plan on the agent's screen. */
  id: string
  /** Markdown, empty when it is not known. */
  text: string
  /** The text is longer than what is here. */
  cut?: boolean
  /** The agent's own, empty when they can only be made in the terminal. */
  choices: ChatPlanChoice[]
  /** The agent's screen has no room for its choices, so none are here. */
  clipped?: boolean
  /** Of a plan without an id: the user may have answered it already. */
  maybeAnswered?: boolean
  /** The daemon's name for this look at the screen. It comes back with the answer. */
  reading: string
}

/** An agent that the session's agent started within itself. */
export interface ChatSubagent {
  /** Missing until its conversation has begun. */
  id?: string
  /** The call that started it. */
  call: string
  title: string
  /** `left`: it had not ended when its session did. */
  state: 'running' | 'done' | 'failed' | 'left'
  /** 1 for one that a subagent started. */
  depth?: number
  started_at?: string
  ended_at?: string
}

/** A command that goes on while the agent does something else, or nothing. */
export interface RunningCommand {
  id: string
  /** As the conversation has it, or only the name of the program. */
  command: string
  name_only?: boolean
  started_at: string
  by_subagent?: boolean
  /** The last part of what it wrote. Only when it was asked for. */
  output?: string
  /** It wrote something that is no text. */
  not_text?: boolean
  /** The agent that shows the output only when the command has ended. */
  output_with?: string
}

/** The text file that the agent has put beside the conversation: a plan, mostly. */
export interface ChatBeside {
  /** Another one for each text, empty when there is no file. */
  version: string
  name?: string
  title?: string
  /** Missing when the page has it already. */
  text?: string
  markdown?: boolean
  plan?: boolean
  /** The user has not told the agent to begin with the plan. */
  waiting?: boolean
}

export interface ChatPlanChoice {
  number: number
  label: string
  detail?: string
  /** It takes the user's own words. */
  own?: boolean
}

/** Where a conversation has a question of the agent. */
export interface ChatQuestionRef {
  conversation: string
  entry: string
}

/** The answer to one question: what was chosen, from 0, and what the user wrote. */
export interface ChatAnswer {
  choices: number[]
  own: string
}

/** A key that a dialog on the agent's screen can take. */
export type ChatKey = '1' | '2' | '3' | '4' | '5' | '6' | '7' | '8' | '9' | 'Up' | 'Down' | 'Left' | 'Right' | 'Enter' | 'Escape' | 'Tab' | 'Space' | 'PageUp' | 'PageDown' | Letter

type Letter = 'a' | 'b' | 'c' | 'd' | 'e' | 'f' | 'g' | 'h' | 'i' | 'j' | 'k' | 'l' | 'm' | 'n' | 'o' | 'p' | 'q' | 'r' | 's' | 't' | 'u' | 'v' | 'w' | 'x' | 'y' | 'z'

/** What an agent has in place of its message box: something that it asks, a message of another
 *  session, a menu that the user opened, a page that Chat can only show, or any of them where it does not
 *  tell. In a terminal that is too 'low' nobody can tell what is there. '' is none. */
export type AgentHold = '' | 'request' | 'message' | 'plan' | 'menu' | 'page' | 'low' | 'unknown'

export interface AgentScreen {
  /** It is shown with the models, and is no dialog: nothing holds the agent then. */
  model_question?: ModelQuestion
  hold: AgentHold
  /** The screen, when something holds the agent. */
  text: string
  /** Names this look at the screen. A key comes with it. */
  reading?: string
  /** The dialog has just got its answer, and the agent may not have drawn yet what that did. */
  answered?: boolean
  /** How long the agent still waits before it goes on by itself, such as "1:16". `text` has no
   *  timer, so that it stays the same while the time runs. */
  time_left?: string
  /** What the agent runs with, by its message box. */
  now?: AgentSetup
  /** What it said about that when it started, or since. */
  began?: AgentSetup
  /** It shows a new conversation, which has no file before the first message. */
  fresh?: boolean
  /** What the last command from Chat wrote there, when that is not in the conversation. */
  said?: ScreenAnswer | null
  /** The agent asks it at its start: whether to trust the folder, or such. */
  start?: boolean
  startup_options?: { first: number; end: number; cancel: boolean; caption?: string } | null
  /** A part of the question is not here: only Terminal can have all of it. */
  cut?: boolean
  /** The agent asks something that SessionBay does not recognise. */
  unread?: boolean
  /** What the text says of the agent's MCP servers, when it is about them. */
  servers?: ServersPage | null
  /** The agent asks something, out of sight behind the menu of its servers. */
  waits?: boolean
  /** The agent is busy with something that its conversation does not have yet, as with a shell line. */
  works?: boolean
  /** The last turn was stopped, which its conversation does not have. */
  idle?: boolean
  /** A command of the user that waits until the agent is free, from whatever page it came. */
  line?: WaitingLine | null
}

export interface WaitingLine {
  /** The id of its message. */
  id: string
  text: string
  /** What it waited for at the last look, 'shell-busy' for the agent's work. */
  why?: ChatRefusal
}

/** One page of the agent's own menu of MCP servers, or its answer that has all in one. */
export interface ServersPage {
  /** An unread one can be any of them: nothing of it is told, since it could be a secret. */
  kind: 'list' | 'server' | 'tools' | 'tool' | 'sign-in' | 'loading' | 'unread'
  /** The server or tool. */
  title?: string
  /** What the agent says there. */
  notes?: string[]
  servers?: McpServer[]
  facts?: { name: string; value: string }[]
  actions?: ServerAction[]
  tools?: { name: string; note?: string; line?: string }[]
  /** So many lines of the list are out of sight. */
  above?: number
  below?: number
  /** The page itself goes on above or below the agent's screen. */
  earlier?: boolean
  later?: boolean
  /** Where the user signs in, once that is known. */
  link?: string
  /** The address where the sign-in ended can be given to the agent. */
  takes_address?: boolean
  /** The rest of the page has no room on the agent's screen. */
  cut?: boolean
  /** Tells an unread page from any other. */
  mark?: string
  /** The command that tells more. */
  more?: string
}

export interface McpServer {
  name: string
  /** Absent for one that is not known. The note has the agent's word for it. */
  state?: 'on' | 'connecting' | 'failed' | 'sign-in' | 'off'
  note?: string
  /** Where it is configured. */
  group?: string
  /** The line that opens it. */
  line?: string
  tools?: string[]
}

export interface ServerAction {
  line: string
  /** Which other sessions it counts for. */
  reach?: string
  /** The user is asked first. */
  loses?: boolean
}

export interface ScreenAnswer {
  command: string
  text: string
  /** Tells this run of the command from any other. */
  run: string
  /** Its start is no longer on the screen. */
  cut?: boolean
}

/** What the user saw of a dialog, and in which look at the screen. */
export interface ChatSeen {
  seen: string
  reading: string
}

export interface ChatStopped {
  outcome: 'stopped' | 'not-working' | 'unconfirmed' | 'refused'
  reason?: ChatRefusal
  /** What the agent gave back unread. */
  returned: ChatMessage[]
  /** Some text is still in the agent's own message box. */
  left?: boolean
  /** The command that waited, from whatever page. Stop has cancelled it, also when it was refused. */
  line?: WaitingLine
  /** The daemon ended before it knew what came of it. */
  lost?: boolean
}

/** What came of sending or taking back what the agent has queued. */
export interface ChatQueueResult extends Omit<ChatStopped, 'outcome'> {
  outcome: 'done' | 'unconfirmed' | 'refused'
}

export class APIError extends Error {
  readonly status: number
  readonly body: APIErrorBody

  constructor(message: string, status: number, body: APIErrorBody = {}) {
    super(message)
    this.name = 'APIError'
    this.status = status
    this.body = body
  }
}

/** The folders inside one folder. path is the absolute one that was read. */
export interface Folders {
  path: string
  folders: { name: string; git?: boolean }[]
  /** There are more than are listed. */
  truncated: boolean
}

/** One program of Claude Code or Codex, and the newest version of it that SessionBay was tested with. */
export interface AgentVersion {
  harness: Harness
  program: string
  version: string
  tested: string
  newer: boolean
  /** The configured agents that run it. */
  agents: string[]
}

/** A view of a session's terminal: SessionBay's own, or tmux's. */
export type TerminalView = 'own' | 'tmux'
