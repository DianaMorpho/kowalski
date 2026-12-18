import type { Group, SessionState, UsageRole } from './api'

export const groupLabels: Record<Group, string> = {
  urgent: '紧急',
  decide: '待决策',
  review: '待审阅',
  operate: '待操作',
  track: '待跟踪',
}

export const groups: Group[] = ['urgent', 'decide', 'review', 'operate', 'track']

export const usageRoleLabels: Record<UsageRole, string> = {
  daemon: 'Kowalski 后台',
  kowalski_bot: 'Kowalski 副手 Bot',
  worker: '干活 AI',
}

export const stateLabels: Record<SessionState, string> = {
  working: '工作中',
  needs_you: '等你处理',
  idle: '空闲',
  closed: '已关闭',
  unknown: '未知',
}

export const senderLabels: Record<string, string> = {
  human: '用户',
  session: '会话',
  bot: 'Bot',
  system: '系统',
  botmux: '系统',
}

export function formatDuration(seconds: number): string {
  if (seconds < 60) return `${Math.max(0, Math.round(seconds))} 秒`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes} 分钟`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return minutes % 60 ? `${hours} 小时 ${minutes % 60} 分` : `${hours} 小时`
  const days = Math.floor(hours / 24)
  return hours % 24 ? `${days} 天 ${hours % 24} 小时` : `${days} 天`
}

export function formatAgo(at?: string): string {
  if (!at) return '—'
  const time = new Date(at).getTime()
  if (!time || time < 0) return '—'
  return `${formatDuration((Date.now() - time) / 1000)}前`
}

export function formatTime(at?: string): string {
  if (!at) return '—'
  const date = new Date(at)
  if (!date.getTime() || date.getFullYear() < 2000) return '—'
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function shortPath(path?: string): string {
  if (!path) return ''
  return path.replace(/^\/(Users|home)\/[^/]+/, '~')
}

export const taskStatusLabels: Record<string, string> = {
  active: '进行中',
  waiting_user: '等你回复',
  completed: '已交付',
  closed: '已关闭',
}

export function formatUSD(usd: number): string {
  if (!usd) return '$0'
  if (usd < 0.01) return `$${usd.toFixed(4)}`
  return `$${usd.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`
}

export function formatTokens(tokens: number): string {
  if (tokens >= 1e9) return `${(tokens / 1e9).toFixed(2)}B`
  if (tokens >= 1e6) return `${(tokens / 1e6).toFixed(2)}M`
  if (tokens >= 1e3) return `${(tokens / 1e3).toFixed(1)}k`
  return String(tokens)
}

// formatUSDShort and formatTokensShort round to three significant digits for the labels of a chart: $48.2, 82.4M.
export function formatUSDShort(usd: number): string {
  return `$${formatShort(usd)}`
}

export function formatTokensShort(tokens: number): string {
  return formatShort(tokens)
}

const shortUnits: [number, string][] = [
  [1e9, 'B'],
  [1e6, 'M'],
  [1e3, 'k'],
]

function formatShort(value: number): string {
  const rounded = significant(value)
  const unit = shortUnits.find(([size]) => rounded >= size)
  return unit ? `${significant(value / unit[0])}${unit[1]}` : String(rounded)
}

function significant(value: number): number {
  return Number(value.toPrecision(3))
}

export function formatPercent(ratio: number): string {
  return `${(ratio * 100).toFixed(1)}%`
}

const minuteMs = 60_000
const hourMs = 60 * minuteMs

// formatHours shows a duration in hours to a tenth, as KPI subtitles do: 0.4h, 12.5h.
export function formatHours(ms: number): string {
  return `${(Math.max(0, ms) / hourMs).toFixed(1)}h`
}

// formatEffort shows a duration of work compactly: whole minutes under an hour, hours to a tenth above: 35m, 2.4h.
export function formatEffort(ms: number): string {
  if (ms < hourMs) return `${Math.round(Math.max(0, ms) / minuteMs)}m`
  return formatHours(ms)
}

// formatDelay shows how long a reply took: seconds under a minute, else as formatEffort does.
export function formatDelay(ms: number): string {
  if (ms < minuteMs) return `${Math.round(Math.max(0, ms) / 1000)}s`
  return formatEffort(ms)
}

// formatLeverage shows how many hours the agents ran for each hour of the user's: 3.2×.
export function formatLeverage(ratio: number): string {
  return `${ratio.toFixed(1)}×`
}
