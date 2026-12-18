import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Usage, UsageDay, UsageTotals, UsageWindow } from '../api'
import UsageView from './UsageView'

const sessionId = '11111111-2222-3333-4444-555555555555'

function totals(total: number, costUsd: number, extra: Partial<UsageTotals> = {}): UsageTotals {
  return {
    tokens: { input: total / 4, output: total / 4, cacheRead: total / 4, cacheCreate: total / 4, total },
    costUsd,
    cacheHitRate: 0.25,
    unpricedTokens: 0,
    estimatedTokens: 0,
    ...extra,
  }
}

function emptyDay(day: string): UsageDay {
  return { day, daemon: { tokens: 0, costUsd: 0 }, kowalskiBot: { tokens: 0, costUsd: 0 }, worker: { tokens: 0, costUsd: 0 } }
}

// usedDay is a day of $12.50 and 4M tokens, times the scale: $1 and 200k for the daemon, $0.25 and 100k for the deputy
// bot, $11.25 and 3.7M for the workers; unpriced, it has the tokens but no cost.
function usedDay(day: string, { scale = 1, priced = true } = {}): UsageDay {
  const cost = (usd: number) => (priced ? usd * scale : 0)
  return {
    day,
    daemon: { tokens: 200_000 * scale, costUsd: cost(1) },
    kowalskiBot: { tokens: 100_000 * scale, costUsd: cost(0.25) },
    worker: { tokens: 3_700_000 * scale, costUsd: cost(11.25) },
  }
}

// daysUpTo lists the days before 2026-12-16 and it, the oldest first.
function daysUpTo(count: number): string[] {
  return Array.from({ length: count }, (_, index) => new Date(Date.UTC(2026, 11, 16 - (count - 1 - index))).toISOString().slice(0, 10))
}

function usageOf(window: UsageWindow): Usage {
  return {
    window,
    firstDay: '2026-12-09',
    lastDay: '2026-12-15',
    summary: {
      ...totals(4_000_000, 12.5, { unpricedTokens: 5000, estimatedTokens: 1200 }),
      cacheHitRate: 0.852,
      monthlyBudgetUsd: 100,
      monthCostUsd: window === 'month' ? 95 : 40,
      budgetRatio: window === 'month' ? 0.95 : 0.4,
      kowalskiCostUsd: 1.25,
      kowalskiTokens: 300_000,
      kowalskiShare: 0.1,
      unpricedModels: ['gpt-5.6-terra'],
      unnamedModelClis: ['agy'],
      baselineTokens: window === 'all' ? 50_000_000 : 0,
      countingSince: '2026-12-01T08:00:00Z',
    },
    byRole: [
      { role: 'daemon', sessions: 0, ...totals(200_000, 1.0) },
      { role: 'kowalski_bot', sessions: 1, ...totals(100_000, 0.25) },
      { role: 'worker', sessions: 3, ...totals(3_700_000, 11.25) },
    ],
    byDaemonPurpose: [
      { purpose: 'triage', calls: 12, failedCalls: 2, durationMs: 90_000, ...totals(150_000, 0.8) },
      { purpose: 'notes', calls: 3, failedCalls: 0, durationMs: 30_000, ...totals(40_000, 0.15) },
      { purpose: 'summary', calls: 0, failedCalls: 0, durationMs: 0, ...totals(0, 0) },
      { purpose: 'grade', calls: 5, failedCalls: 0, durationMs: 5_000, ...totals(10_000, 0.05, { estimatedTokens: 1200 }) },
      { purpose: 'classify', calls: 0, failedCalls: 0, durationMs: 0, ...totals(0, 0) },
      { purpose: 'route', calls: 0, failedCalls: 0, durationMs: 0, ...totals(0, 0) },
      { purpose: 'handoff', calls: 1, failedCalls: 0, durationMs: 40_000, ...totals(0, 0) },
    ],
    byBot: [
      { role: 'worker', botAppId: 'cli_claude', botName: 'Claude', sessions: 2, ...totals(3_000_000, 11.25) },
      { role: 'daemon', sessions: 0, ...totals(200_000, 1.0) },
      { role: 'worker', botAppId: 'cli_codex', botName: 'Codex', sessions: 1, ...totals(5000, 0, { unpricedTokens: 5000 }) },
    ],
    byModel: [
      {
        model: 'claude-opus-5-5',
        price: { prefix: 'claude-opus-5-5', inputPerM: 4, outputPerM: 20, cacheReadPerM: 0.2, cacheCreatePerM: 8 },
        ...totals(3_900_000, 12.5),
      },
      { model: 'gpt-5.6-terra', ...totals(5000, 0, { unpricedTokens: 5000 }) },
      { model: '', cli: 'agy', ...totals(1200, 0, { unpricedTokens: 1200 }) },
      { model: '', cli: 'codex', ...totals(300, 0, { unpricedTokens: 300 }) },
    ],
    byDirection: [
      { directionId: 1, name: 'proj', ...totals(3_000_000, 10) },
      { directionId: 0, name: '', ...totals(1_000_000, 2.5) },
    ],
    daily: [emptyDay('2026-12-14'), usedDay('2026-12-15')],
    topSessions: [
      {
        sessionId,
        title: '修美区延迟',
        botAppId: 'cli_claude',
        botName: 'Claude',
        cli: 'claude-code',
        models: ['claude-opus-5-5'],
        direction: 'proj',
        isKowalskiBot: false,
        isManagedTask: true,
        ...totals(3_000_000, 10),
      },
    ],
  }
}

function emptyUsage(window: UsageWindow): Usage {
  const zero = totals(0, 0)
  return {
    window,
    firstDay: '2026-12-15',
    lastDay: '2026-12-15',
    summary: {
      ...zero,
      monthlyBudgetUsd: 0,
      monthCostUsd: 0,
      budgetRatio: 0,
      kowalskiCostUsd: 0,
      kowalskiTokens: 0,
      kowalskiShare: 0,
      unpricedModels: [],
      unnamedModelClis: [],
      baselineTokens: 0,
    },
    byRole: [],
    byDaemonPurpose: [],
    byBot: [],
    byModel: [],
    byDirection: [],
    daily: [emptyDay('2026-12-15')],
    topSessions: [],
  }
}

// FakeServer answers the usage API from memory, as kow run would.
class FakeServer {
  windows: string[] = []
  empty = false
  status = 200
  daily: Partial<Record<UsageWindow, UsageDay[]>> = {}

  handle = async (input: RequestInfo | URL): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1')
    if (url.pathname !== '/api/usage') return json({ error: 'no such API' }, 404)
    const window = (url.searchParams.get('window') ?? '') as UsageWindow
    this.windows.push(window)
    if (this.status !== 200) return json({ error: 'model_pricing.json: model price needs a prefix' }, this.status)
    if (this.empty) return json(emptyUsage(window))
    const usage = usageOf(window)
    return json({ ...usage, daily: this.daily[window] ?? usage.daily })
  }
}

function json(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), { status, headers: { 'Content-Type': 'application/json' } })
}

let server: FakeServer

beforeEach(() => {
  server = new FakeServer()
  vi.stubGlobal('fetch', vi.fn(server.handle))
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function renderUsage(onOpenMessages = vi.fn()) {
  render(<UsageView version={0} onOpenMessages={onOpenMessages} />)
  await waitFor(() => expect(screen.getByText('估算费用')).toBeTruthy())
  return onOpenMessages
}

function card(title: string): HTMLElement {
  return screen.getByText(title).closest('section') as HTMLElement
}

function chart(): HTMLElement {
  return card('每日消耗趋势')
}

function ticks(): string[] {
  return Array.from(chart().querySelectorAll('.chart-tick'), (tick) => tick.textContent ?? '')
}

function columns(): HTMLElement[] {
  const plot = within(chart()).queryByRole('list', { name: '每日消耗趋势' })
  return plot ? within(plot).getAllByRole('listitem') : []
}

function barValues(): string[] {
  return Array.from(chart().querySelectorAll('.bar-value'), (value) => value.textContent ?? '')
}

function legendOf(role: string): string {
  return within(chart()).getByText(role).closest('li')?.textContent ?? ''
}

async function pickWindow(label: string, window: UsageWindow) {
  fireEvent.click(screen.getByRole('tab', { name: label }))
  await waitFor(() => expect(server.windows).toContain(window))
}

describe('UsageView', () => {
  it('when the page opens, asks for the last 7 days and shows the cost, the tokens by kind, the cache hit rate and Kowalski\'s own share', async () => {
    await renderUsage()

    expect(server.windows).toEqual(['7d'])
    expect(within(card('估算费用')).getByText('$12.50')).toBeTruthy()
    expect(within(card('总 Token')).getByText('4.00M')).toBeTruthy()
    expect(within(card('总 Token')).getByText(/输入 1\.00M · 缓存读 1\.00M · 缓存写 1\.00M · 输出 1\.00M/)).toBeTruthy()
    expect(within(card('缓存命中率')).getByText('85.2%')).toBeTruthy()
    expect(within(card('Kowalski 自身开销')).getByText('10.0%')).toBeTruthy()
    expect(screen.getByText('2026-12-09 至 2026-12-15')).toBeTruthy()
  })

  it('when a monthly budget is set, shows this month\'s cost against it, warning from 80%', async () => {
    await renderUsage()

    const bar = screen.getByRole('progressbar')
    expect(bar.className).toContain('budget-ok')
    expect(screen.getByText('本月 $40.00 / 额度 $100.00（40.0%）')).toBeTruthy()

    fireEvent.click(screen.getByRole('tab', { name: '本月' }))

    await waitFor(() => expect(screen.getByRole('progressbar').className).toContain('budget-near'))
  })

  it('when the user picks another window, asks for it and marks it picked', async () => {
    await renderUsage()

    fireEvent.click(screen.getByRole('tab', { name: '近 30 天' }))

    await waitFor(() => expect(server.windows).toEqual(['7d', '30d']))
    expect(screen.getByRole('tab', { name: '近 30 天' }).getAttribute('aria-selected')).toBe('true')
    expect(screen.getByRole('tab', { name: '近 7 天' }).getAttribute('aria-selected')).toBe('false')
  })

  it('when the window is all, says the totals include the baselines of the sessions that ran before counting started', async () => {
    await renderUsage()

    fireEvent.click(screen.getByRole('tab', { name: '全部' }))

    await waitFor(() => expect(screen.getByText(/含开启统计前会话已用的 50\.00M token/)).toBeTruthy())
  })

  it('when the usage has unpriced models and estimated calls, says which models need a price and that it includes estimates', async () => {
    await renderUsage()

    expect(screen.getByText(/这些模型没有单价/).textContent).toContain('gpt-5.6-terra')
    expect(screen.getByText(/model_pricing\.json 里补上单价/)).toBeTruthy()
    expect(screen.getByText(/含估算：Kowalski 后台有 1\.2k token/)).toBeTruthy()
  })

  it('when usage named no model, as agy\'s calls do, shows it under its CLI and says that llm_model names the model of Kowalski\'s own calls', async () => {
    await renderUsage()

    const models = card('按模型')
    expect(within(within(models).getByText('agy（未指定模型）').closest('tr') as HTMLElement).getAllByText('未定价').length).toBeGreaterThan(0)
    expect(within(models).getByText('codex（未指定模型）')).toBeTruthy()
    expect(within(models).queryByText('（未知模型）')).toBeNull()
    const notice = screen.getByText(/没报模型名/)
    expect(notice.textContent).toContain('agy')
    expect(notice.textContent).toContain('llm_model')
  })

  it('when Kowalski\'s own calls are split by purpose, lists every purpose with its calls, failures and cost, marking estimates', async () => {
    await renderUsage()

    const purposes = card('Kowalski 后台按用途')
    for (const label of ['托管任务分诊', '方向笔记', '决策摘要', '识别处理要求', '会话归类', '任务派发', '会话接力']) {
      expect(within(purposes).getByText(label)).toBeTruthy()
    }
    const triage = within(purposes).getByText('托管任务分诊').closest('tr') as HTMLElement
    expect(within(triage).getByText('12')).toBeTruthy()
    expect(within(triage).getByText('2').className).toBe('error-text')
    expect(within(triage).getByText('$0.80')).toBeTruthy()
    const grade = within(purposes).getByText('识别处理要求').closest('tr') as HTMLElement
    expect(within(grade).getByText('估')).toBeTruthy()
  })

  it('when the usage is split by role, bot, model and direction, shows each, with the models without a price and the usage of no direction', async () => {
    await renderUsage()

    const roles = card('三方对比')
    expect(within(roles).getByText('Kowalski 后台')).toBeTruthy()
    expect(within(roles).getByText('Kowalski 副手 Bot')).toBeTruthy()
    expect(within(roles).getByText('干活 AI')).toBeTruthy()
    const bots = card('按 Bot')
    expect(within(bots).getByText('Claude')).toBeTruthy()
    expect(within(bots).getByText('Kowalski 后台')).toBeTruthy()
    expect(within(within(bots).getByText('Codex').closest('tr') as HTMLElement).getByText('未定价')).toBeTruthy()
    const models = card('按模型')
    expect(within(models).getByText('claude-opus-5-5').getAttribute('title')).toContain('输入 $4')
    expect(within(within(models).getByText('gpt-5.6-terra').closest('tr') as HTMLElement).getAllByText('未定价').length).toBeGreaterThan(0)
    const directions = card('按方向')
    expect(within(directions).getByText('proj')).toBeTruthy()
    expect(within(directions).getByText('未归属方向')).toBeTruthy()
  })

  it('when the costliest sessions are listed, shows each with its task mark, and opens its messages on a click', async () => {
    const onOpenMessages = await renderUsage()

    const top = card('Top 烧钱会话')
    expect(within(top).getByText('托管任务')).toBeTruthy()
    expect(within(top).getByText(sessionId)).toBeTruthy()
    fireEvent.click(within(top).getByText('消息'))

    expect(onOpenMessages).toHaveBeenCalledWith({ sessionId, title: '修美区延迟' })
  })

  it('when several days are charted, draws a slim column per day on round ticks, stacks the roles of a day that used something and puts its cost on top', async () => {
    await renderUsage()

    expect(ticks()).toEqual(['$0', '$4', '$8', '$12', '$16'])
    const [quiet, busy] = columns()
    expect(columns()).toHaveLength(2)
    expect(quiet.querySelectorAll('.bar-segment')).toHaveLength(0)
    expect(busy.querySelectorAll('.bar-segment')).toHaveLength(3)
    expect(busy.getAttribute('aria-label')).toBe('2026-12-15：费用 $12.50')
    expect(barValues()).toEqual(['$12.5'])
    expect((chart().querySelector('.column-chart') as HTMLElement).style.getPropertyValue('--bar-max')).toBe('34px')
    expect(legendOf('干活 AI')).toContain('$11.25')
  })

  it('when the user switches the chart between cost and tokens, redraws the ticks, the values and the legend in that measure without asking again', async () => {
    await renderUsage()
    expect(within(chart()).getByRole('tab', { name: '费用' }).getAttribute('aria-selected')).toBe('true')

    fireEvent.click(within(chart()).getByRole('tab', { name: 'Token' }))

    expect(within(chart()).getByRole('tab', { name: 'Token' }).getAttribute('aria-selected')).toBe('true')
    expect(ticks()).toEqual(['0', '1M', '2M', '3M', '4M'])
    expect(barValues()).toEqual(['4M'])
    expect(columns()[1].getAttribute('aria-label')).toBe('2026-12-15：Token 4.00M')
    expect(legendOf('干活 AI')).toContain('3.70M')

    fireEvent.click(within(chart()).getByRole('tab', { name: '费用' }))

    expect(ticks()).toEqual(['$0', '$4', '$8', '$12', '$16'])
    expect(server.windows).toEqual(['7d'])
  })

  it('when nothing in the window has a price, starts the chart on tokens, and says so when the user picks cost', async () => {
    server.daily['7d'] = [usedDay('2026-12-15', { priced: false }), usedDay('2026-12-16', { scale: 2, priced: false })]
    await renderUsage()

    expect(within(chart()).getByRole('tab', { name: 'Token' }).getAttribute('aria-selected')).toBe('true')
    expect(ticks()).toEqual(['0', '2M', '4M', '6M', '8M'])

    fireEvent.click(within(chart()).getByRole('tab', { name: '费用' }))

    expect(columns()).toHaveLength(0)
    expect(within(chart()).getByText(/没有单价，算不出费用/)).toBeTruthy()
  })

  it('when the user hovers or focuses a day, shows its cost and tokens and each role\'s share, and hides them on leaving', async () => {
    await renderUsage()
    const [quiet, busy] = columns()

    fireEvent.mouseEnter(busy)

    const tooltip = screen.getByRole('tooltip')
    expect(busy.className).toContain('active')
    expect(within(tooltip).getByText('2026-12-15')).toBeTruthy()
    expect(within(tooltip).getByText('$12.50')).toBeTruthy()
    expect(within(tooltip).getByText('4.00M')).toBeTruthy()
    const workers = within(tooltip).getByText('干活 AI').closest('tr') as HTMLElement
    expect(within(workers).getByText('$11.25')).toBeTruthy()
    expect(within(workers).getByText('3.70M')).toBeTruthy()
    expect(within(workers).getByText('90.0%')).toBeTruthy()
    expect(within(tooltip).getByText('Kowalski 副手 Bot')).toBeTruthy()

    fireEvent.mouseEnter(quiet)

    expect(within(screen.getByRole('tooltip')).getByText('当日无消耗')).toBeTruthy()

    fireEvent.mouseLeave(chart().querySelector('.chart-plot') as HTMLElement)

    expect(screen.queryByRole('tooltip')).toBeNull()

    fireEvent.focus(busy)

    expect(within(screen.getByRole('tooltip')).getByText('2026-12-15')).toBeTruthy()

    fireEvent.blur(busy)

    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('when a month of days is charted, draws thin bars, labels only the peak and the hovered day, and spaces out the dates to the last day', async () => {
    server.daily['30d'] = daysUpTo(30).map((day, index) => usedDay(day, { scale: index === 10 ? 4 : 1 }))
    await renderUsage()

    await pickWindow('近 30 天', '30d')

    await waitFor(() => expect(columns()).toHaveLength(30))
    expect((chart().querySelector('.column-chart') as HTMLElement).style.getPropertyValue('--bar-max')).toBe('14px')
    expect(barValues()).toEqual(['$50'])

    fireEvent.mouseEnter(columns()[3])

    expect(barValues()).toEqual(['$12.5', '$50'])
    const dates = Array.from(chart().querySelectorAll('.chart-axis span'), (date) => date.textContent).filter(Boolean)
    expect(dates.length).toBeLessThanOrEqual(8)
    expect(dates.at(-1)).toBe('12-16')
  })

  it('when the window has a single day, shows the roles\' shares of it as one bar with each role\'s cost, tokens and share, not a lone column', async () => {
    server.daily.today = [usedDay('2026-12-16')]
    await renderUsage()

    await pickWindow('今日', 'today')

    const breakdown = await within(chart()).findByRole('img', { name: /2026-12-16 各角色费用占比/ })
    expect(breakdown.getAttribute('aria-label')).toContain('干活 AI 90.0%')
    expect(breakdown.children).toHaveLength(3)
    expect(columns()).toHaveLength(0)
    const workers = within(chart()).getByText('干活 AI').closest('li') as HTMLElement
    expect(within(workers).getByText('$11.25')).toBeTruthy()
    expect(within(workers).getByText('Token 3.70M · 占 90.0%')).toBeTruthy()

    fireEvent.click(within(chart()).getByRole('tab', { name: 'Token' }))

    expect(within(workers).getByText('3.70M')).toBeTruthy()
    expect(within(workers).getByText('费用 $11.25 · 占 92.5%')).toBeTruthy()
  })

  it('when the single day used nothing, says so instead of drawing an empty bar', async () => {
    server.daily.today = [emptyDay('2026-12-16')]
    await renderUsage()

    await pickWindow('今日', 'today')

    expect(await within(chart()).findByText('今日暂无新增消耗')).toBeTruthy()
    expect(within(chart()).queryByRole('img')).toBeNull()
  })

  it('when nothing was used, says so, shows no budget bar without a budget, and still explains what is counted', async () => {
    server.empty = true
    render(<UsageView version={0} onOpenMessages={vi.fn()} />)

    await waitFor(() => expect(screen.getByText('这段时间还没有用量')).toBeTruthy())
    expect(screen.queryByRole('progressbar')).toBeNull()
    expect(screen.getByText(/未设月度额度/)).toBeTruthy()
    expect(screen.queryByText('Top 烧钱会话')).toBeNull()
    expect(screen.getByText(/已接入节点（kow node）上 botmux 跑的会话/)).toBeTruthy()
  })

  it('when the report fails, shows why and still explains what is counted', async () => {
    server.status = 500
    render(<UsageView version={0} onOpenMessages={vi.fn()} />)

    await waitFor(() => expect(screen.getByText(/model_pricing\.json: model price needs a prefix/)).toBeTruthy())
    expect(screen.getByText(/统计口径：本机及已接入节点/)).toBeTruthy()
  })
})
