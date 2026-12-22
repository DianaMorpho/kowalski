export type Group = 'urgent' | 'decide' | 'review' | 'operate' | 'track'
export type StatusFilter = 'pending' | 'done' | 'all'
export type ItemStatus = 'pending' | 'handled' | 'closed'
export type SessionState = 'working' | 'needs_you' | 'idle' | 'closed' | 'unknown'
// ReplyMode is headless when the dashboard can reply to the session, managed_thread when Kowalski posts the reply into
// the thread of the session's managed task and wakes the worker bot, open_only when the user must reply in its chat.
export type ReplyMode = 'headless' | 'managed_thread' | 'open_only'

export interface DecisionOption {
  key: string
  text: string
}

export interface DecisionSummary {
  title: string
  background?: string
  stuck?: string
  ask?: string
  options: DecisionOption[]
  recommendation?: string
  recommendationReason?: string
}

export interface QueueSession {
  title: string
  state: SessionState
  cli?: string
  botName?: string
  workingDirectory?: string
  link?: string
}

export interface QueueItem {
  sessionId: string
  messageId: string
  needs: Group
  group: Group
  status: ItemStatus
  urgent: boolean
  headline: string
  summary: DecisionSummary | null
  message: string
  messageAt: string
  waitingSeconds: number
  updatedAt?: string
  direction: string
  obsidianUrl?: string
  // messageLink opens the message itself, when the message link command found it.
  messageLink?: string
  session: QueueSession
  replyMode: ReplyMode
  replyHint: string
  taskId?: number
}

export interface ReplyResult {
  sessionId: string
  messageId: string
  status: ItemStatus
  updatedAt: string
  triggerId: string
  taskId?: number
  threadMessageId?: string
}

export interface Bot {
  botAppId: string
  botName: string
  cli?: string
  workingDirs: string[]
}

export interface SessionStartInput {
  botAppId: string
  workingDir: string
  title: string
  prompt: string
}

export interface StartedSession {
  sessionId: string
  headlessId: string
  triggerId: string
  direction: string
  title: string
}

export interface Queue {
  items: QueueItem[]
  groupCounts: Record<Group, number>
  directionCounts: Record<string, number>
  unassignedCount: number
  sessionsError?: string
}

export interface Direction {
  name: string
  description: string
  sessionIds: string[]
  notesFile?: string
  // externalRef ties the direction to an item outside Kowalski, such as a project in a tracker: an id or a link.
  externalRef?: string
  createdAt: string
  updatedAt: string
}

export interface NoteComment {
  id: number
  source: string
  quote?: string
  // quotePrefix and quoteSuffix are the words right before and after the quote, which tell repeated words apart.
  quotePrefix?: string
  quoteSuffix?: string
  body: string
  status: 'open' | 'resolved'
  reply?: string
  createdAt: string
  resolvedAt?: string
}

export interface NewComment {
  quote?: string
  quotePrefix?: string
  quoteSuffix?: string
  body: string
}

export interface NoteCommit {
  hash: string
  author: string
  at: string
  subject: string
  byKowalski: boolean
}

export interface Notes {
  direction: string
  path?: string
  obsidianUrl?: string
  written: boolean
  directionId?: number
  updatedAt?: string
  coveredUntil?: string
  extraFrontmatter?: string
  markdown: string
  openComments: NoteComment[]
  history: NoteCommit[]
  historyError?: string
}

export interface NotesUpdate {
  direction: string
  items: number
  written: boolean
  notesPath?: string
  repliedComments: number
  error?: string
}

export interface Session {
  id: string
  title: string
  state: SessionState
  taskKind?: string
  cli?: string
  botName?: string
  workingDirectory?: string
  link?: string
  agentSubSession?: boolean
  // nodeId is the kow node whose machine runs the session, absent for a session of this machine.
  nodeId?: string
  lastActivityAt?: string
  direction: string
  pendingItems: number
  urgentItems: number
}

export type TaskStatus = 'active' | 'waiting_user' | 'completed' | 'closed'

export interface ManagedTask {
  taskId: number
  direction: string
  title: string
  goal: string
  status: TaskStatus
  workerBot: { appId: string; name: string }
  chatId: string
  threadRootId: string
  threadId?: string
  threadLink?: string
  sessionId?: string
  autoRoundCount: number
  closeReason?: string
  // externalRef ties the task to an item outside Kowalski, such as an issue in a tracker: an id or a link.
  externalRef?: string
  createdAt: string
  updatedAt: string
}

export type UsageWindow = 'today' | '7d' | 'month' | '30d' | 'all'
export type UsageRole = 'daemon' | 'kowalski_bot' | 'worker'
export type LLMPurpose = 'triage' | 'notes' | 'summary' | 'grade' | 'classify' | 'route' | 'handoff'

export interface UsageTokens {
  input: number
  output: number
  cacheRead: number
  cacheCreate: number
  total: number
}

// UsageTotals add up usage and its estimated cost; unpricedTokens are of models without a price, which costUsd leaves
// out, and estimatedTokens are Kowalski's own calls whose LLM reported none.
export interface UsageTotals {
  tokens: UsageTokens
  costUsd: number
  cacheHitRate: number
  unpricedTokens: number
  estimatedTokens: number
}

export interface UsageSummary extends UsageTotals {
  monthlyBudgetUsd: number
  monthCostUsd: number
  budgetRatio: number
  kowalskiCostUsd: number
  kowalskiTokens: number
  kowalskiShare: number
  unpricedModels: string[]
  // unnamedModelClis are the CLIs whose usage named no model, so it has no price.
  unnamedModelClis: string[]
  // baselineTokens are what sessions used before Kowalski started counting; only the all window includes them.
  baselineTokens: number
  countingSince?: string
}

export interface UsageRoleRow extends UsageTotals {
  role: UsageRole
  sessions: number
}

export interface UsagePurposeRow extends UsageTotals {
  purpose: LLMPurpose
  calls: number
  failedCalls: number
  durationMs: number
}

export interface UsageBotRow extends UsageTotals {
  role: UsageRole
  botAppId?: string
  botName?: string
  sessions: number
}

export interface ModelPrice {
  prefix: string
  inputPerM: number
  outputPerM: number
  cacheReadPerM: number
  cacheCreatePerM: number
}

export interface UsageModelRow extends UsageTotals {
  model: string
  // cli is set only on the usage that named no model, which shows apart for each CLI.
  cli?: string
  price?: ModelPrice
}

export interface UsageDirectionRow extends UsageTotals {
  directionId: number
  name: string
}

export interface UsageDayRole {
  tokens: number
  costUsd: number
}

export interface UsageDay {
  day: string
  daemon: UsageDayRole
  kowalskiBot: UsageDayRole
  worker: UsageDayRole
}

export interface UsageSession extends UsageTotals {
  sessionId: string
  title: string
  botAppId: string
  botName: string
  cli: string
  models: string[]
  direction: string
  isKowalskiBot: boolean
  isManagedTask: boolean
}

export interface Usage {
  window: UsageWindow
  firstDay: string
  lastDay: string
  summary: UsageSummary
  byRole: UsageRoleRow[]
  byDaemonPurpose: UsagePurposeRow[]
  byBot: UsageBotRow[]
  byModel: UsageModelRow[]
  byDirection: UsageDirectionRow[]
  daily: UsageDay[]
  topSessions: UsageSession[]
}

export type WorklogWindow = 'today' | '7d' | 'month' | 'all'
// EffortSource says where a session's effort comes from: estimated from its messages, external from the worklog source
// command, or mixed when some days are each.
export type EffortSource = 'estimated' | 'external' | 'mixed'

export interface WorklogQuery {
  window?: WorklogWindow
  from?: string
  to?: string
}

export interface WorklogTotals {
  userDurationMs: number
  agentDurationMs: number
  totalDurationMs: number
  leverageRatio: number
  interactions: number
  activeSessions: number
  activeDirections: number
  externalSessions: number
  estimatedSessions: number
  totalTokens: number
  estimatedCostUsd: number
}

export interface MissionImpact {
  leverage: { ratio: number; userDurationMs: number; agentDurationMs: number; activeDirections: number; activeSessions: number }
  noiseFilter: { totalGraded: number; filteredInfo: number; surfacedItems: number; filterRate: number }
  deputy: {
    totalInterceptions: number
    autoAnswered: number
    pushedBack: number
    completedQuietly: number
    escalated: number
    ignored: number
    historicalFallbackUsed: boolean
  }
  decision: {
    totalItems: number
    handledItems: number
    summarizedItems: number
    // urgentItems reached the user in private; nonUrgentItems waited on the queue.
    urgentItems: number
    nonUrgentItems: number
    quietDmRate: number
    medianReplyDelayMs: number
    answered?: number
    awayOver30mMedianDelayMs: number
    awayOver30mAnswered: number
  }
  memoryAndCache: {
    notesUpdates: number
    resolvedComments: number
    totalRoutes: number
    reusedRoutes: number
    reopenedRoutes: number
    routeReuseRate: number
    promptCacheHitRate: number
  }
}

export interface DailyWorklog {
  date: string
  userDurationMs: number
  agentDurationMs: number
  leverageRatio: number
  interactions: number
  activeSessions: number
  activeDirections: number
}

// SessionWorklog is one session; taskId is 0 and status empty for a session that runs no task.
export interface SessionWorklog {
  sessionId: string
  taskId: number
  title: string
  externalRef: string
  status: string
  botName: string
  nodeId: string
  effortSource: EffortSource
  userDurationMs: number
  agentDurationMs: number
  interactions: number
  totalTokens: number
  estimatedCostUsd: number
  latestSummary: string
}

// DirectionWorklog with directionId 0 is the sessions of no direction.
export interface DirectionWorklog {
  directionId: number
  directionName: string
  externalRef: string
  userDurationMs: number
  agentDurationMs: number
  leverageRatio: number
  interactions: number
  sessionCount: number
  totalTokens: number
  estimatedCostUsd: number
  items: SessionWorklog[]
}

// Worklog covers the days from to to, both included; from is empty for the window all.
export interface Worklog {
  window: string
  from: string
  to: string
  syncConfigured: boolean
  externalSourceConfigured: boolean
  warnings: string[] | null
  totals: WorklogTotals
  impact: MissionImpact | null
  daily: DailyWorklog[] | null
  byDirection: DirectionWorklog[] | null
}

export interface WorklogSyncItem {
  direction: string
  externalRef: string
  action: string
  detail: string
  status: string
  error: string
}

export interface WorklogSyncResult {
  ok: boolean
  mode: 'preview' | 'apply'
  summary: string
  items: WorklogSyncItem[] | null
}

export interface ClosedTask extends ManagedTask {
  alreadyClosed: boolean
  sessionClosed: boolean
  closedItems: number
  error?: string
}

export interface SessionBoard {
  sessions: Session[]
  unreachableBotAppIds: string[]
  sessionsError?: string
}

export interface SessionMessage {
  id: string
  sender: string
  at: string
  text: string
  isTarget: boolean
}

export interface SessionMessages {
  sessionId: string
  title: string
  targetId?: string
  messages: SessionMessage[]
}

export interface RoundStep {
  step: string
  ok: boolean
  skipped: boolean
  error?: string
}

export interface RoundStatus {
  kind: string
  startedAt: string
  durationMs: number
  summary: string
  failed: boolean
  steps: RoundStep[]
}

export interface Health {
  home: string
  pid: number
  startedAt: string
  uptimeSeconds: number
  decisionRound: RoundStatus | null
  notesRound: RoundStatus | null
  notesIntervalSeconds: number
  llm: { cli: string; model?: string; baseUrl?: string; apiKeyEnv?: string; apiKeySet: boolean }
  notesDir: string
  obsidianVault: string
  botmux: { reachable: boolean; sessions: number; unreachableBotAppIds: string[]; error?: string }
  // nodes are the kow nodes on other machines that report to this kow run, online when one reported in the last two minutes.
  nodes?: RemoteNode[]
  nodesError?: string
}

export interface RemoteNode {
  nodeId: string
  hostname: string
  botmuxVersion?: string
  online: boolean
  lastSeenAt: string
  lastError?: string
  sessionCount: number
  botNames: string[]
}

export interface BackendProfile {
  id: string
  label: string
  description?: string
}

export interface BackendStatus {
  active: string
  daemon?: string
  deputy?: string
  note?: string
  profiles: BackendProfile[]
}

export interface BackendSwitchResult {
  ok: boolean
  active: string
  restarting: boolean
  message?: string
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
  }
}

let onUnauthorized: () => void = () => {}

export function setUnauthorizedHandler(handler: () => void) {
  onUnauthorized = handler
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (response.status === 401) {
    onUnauthorized()
  }
  if (!response.ok) {
    let message = `${response.status} ${response.statusText}`
    try {
      const data = await response.json()
      if (data?.error) message = data.error
    } catch {
      // the body was not JSON; keep the status line
    }
    throw new ApiError(response.status, message)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

const seg = encodeURIComponent

function worklogSearch(query: WorklogQuery): URLSearchParams {
  const search = new URLSearchParams()
  if (query.window) search.set('window', query.window)
  if (query.from) search.set('from', query.from)
  if (query.to) search.set('to', query.to)
  return search
}

export const api = {
  health: () => request<Health>('GET', '/api/health'),
  backend: () => request<BackendStatus>('GET', '/api/backend'),
  switchBackend: (profile: string) => request<BackendSwitchResult>('POST', '/api/backend', { profile }),
  queue: (params: { status: StatusFilter; direction?: string; unassigned?: boolean; q?: string }) => {
    const query = new URLSearchParams({ status: params.status })
    if (params.direction) query.set('direction', params.direction)
    if (params.unassigned) query.set('unassigned', 'true')
    if (params.q) query.set('q', params.q)
    return request<Queue>('GET', `/api/queue?${query}`)
  },
  setStatus: (item: { sessionId: string; messageId: string }, status: ItemStatus) =>
    request<unknown>('POST', `/api/queue/${seg(item.sessionId)}/${seg(item.messageId)}/status`, { status }),
  reply: (item: { sessionId: string; messageId: string }, text: string) =>
    request<ReplyResult>('POST', `/api/queue/${seg(item.sessionId)}/${seg(item.messageId)}/reply`, { text }),
  bots: () => request<Bot[]>('GET', '/api/bots'),
  startSession: (direction: string, input: SessionStartInput) =>
    request<StartedSession>('POST', `/api/directions/${seg(direction)}/sessions`, input),
  directions: () => request<Direction[]>('GET', '/api/directions'),
  addDirection: (name: string, description: string) => request<Direction>('POST', '/api/directions', { name, description }),
  changeDirection: (name: string, change: { name?: string; description?: string; externalRef?: string }) =>
    request<Direction>('PATCH', `/api/directions/${seg(name)}`, change),
  removeDirection: (name: string) => request<void>('DELETE', `/api/directions/${seg(name)}`),
  assign: (name: string, sessionIds: string[]) => request<unknown>('POST', `/api/directions/${seg(name)}/assign`, { sessionIds }),
  unassign: (name: string, sessionIds: string[]) => request<unknown>('POST', `/api/directions/${seg(name)}/unassign`, { sessionIds }),
  notes: (name: string) => request<Notes>('GET', `/api/directions/${seg(name)}/notes`),
  notesDiff: (name: string, commit: string) =>
    request<{ commit: string; diff: string }>('GET', `/api/directions/${seg(name)}/notes/diff?commit=${seg(commit)}`),
  syncNotes: (name: string) => request<NotesUpdate>('POST', `/api/directions/${seg(name)}/notes/sync`),
  comments: (name: string, all: boolean) => request<NoteComment[]>('GET', `/api/directions/${seg(name)}/comments?all=${all}`),
  addComment: (name: string, comment: NewComment) => request<NoteComment>('POST', `/api/directions/${seg(name)}/comments`, comment),
  editComment: (id: number, body: string) => request<NoteComment>('PATCH', `/api/comments/${id}`, { body }),
  deleteComment: (id: number) => request<void>('DELETE', `/api/comments/${id}`),
  resolveComment: (id: number, reply: string) => request<NoteComment>('POST', `/api/comments/${id}/resolve`, { reply }),
  sessions: () => request<SessionBoard>('GET', '/api/sessions'),
  tasks: (status = '', direction = '') => {
    const query = new URLSearchParams()
    if (direction) query.set('direction', direction)
    if (status) query.set('status', status)
    const search = query.toString()
    return request<ManagedTask[]>('GET', `/api/tasks${search ? `?${search}` : ''}`)
  },
  closeTask: (taskId: number, reason: string) => request<ClosedTask>('POST', `/api/tasks/${taskId}/close`, { reason }),
  setTaskRef: (taskId: number, externalRef: string) => request<ManagedTask>('PATCH', `/api/tasks/${taskId}`, { externalRef }),
  usage: (window: UsageWindow) => request<Usage>('GET', `/api/usage?window=${seg(window)}`),
  worklog: (query: WorklogQuery) => request<Worklog>('GET', `/api/worklog?${worklogSearch(query)}`),
  worklogSync: (query: WorklogQuery, apply: boolean) => request<WorklogSyncResult>('POST', '/api/worklog/sync', { ...query, apply }),
  sessionMessages: (sessionId: string, around?: string, limit = 21) => {
    const query = new URLSearchParams({ limit: String(limit) })
    if (around) query.set('around', around)
    return request<SessionMessages>('GET', `/api/sessions/${seg(sessionId)}/messages?${query}`)
  },
}
