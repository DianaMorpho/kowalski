import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DailyWorklog, Worklog, WorklogSyncResult } from '../api'
import WorklogView from './WorklogView'

const minute = 60_000
const hour = 60 * minute
const sessionId = '11111111-2222-3333-4444-555555555555'

function day(date: string, userMs: number, agentMs: number): DailyWorklog {
  return { date, userDurationMs: userMs, agentDurationMs: agentMs, leverageRatio: userMs ? agentMs / userMs : 0, interactions: 3, activeSessions: 2, activeDirections: 1 }
}

// worklogOf is a worklog in which the user spent 2h and the agents 9h, over the days given.
function worklogOf(window: string, daily: DailyWorklog[]): Worklog {
  return {
    window,
    from: daily[0]?.date ?? '',
    to: daily[daily.length - 1]?.date ?? '2026-12-16',
    syncConfigured: true,
    externalSourceConfigured: true,
    warnings: ['worklog source command failed: exit status 1'],
    totals: {
      userDurationMs: 2 * hour,
      agentDurationMs: 9 * hour,
      totalDurationMs: 11 * hour,
      leverageRatio: 4.5,
      interactions: 12,
      activeSessions: 3,
      activeDirections: 2,
      externalSessions: 1,
      estimatedSessions: 2,
      totalTokens: 4_000_000,
      estimatedCostUsd: 12.5,
    },
    impact: {
      leverage: { ratio: 4.5, userDurationMs: 2 * hour, agentDurationMs: 9 * hour, activeDirections: 2, activeSessions: 3 },
      noiseFilter: { totalGraded: 40, filteredInfo: 30, surfacedItems: 10, filterRate: 0.75 },
      deputy: { totalInterceptions: 9, autoAnswered: 4, pushedBack: 3, completedQuietly: 2, escalated: 1, ignored: 5, historicalFallbackUsed: true },
      decision: {
        totalItems: 10,
        handledItems: 8,
        summarizedItems: 6,
        urgentItems: 1,
        nonUrgentItems: 9,
        quietDmRate: 0.9,
        medianReplyDelayMs: 4 * minute,
        answered: 7,
        awayOver30mMedianDelayMs: 25 * minute,
        awayOver30mAnswered: 2,
      },
      memoryAndCache: { notesUpdates: 5, resolvedComments: 3, totalRoutes: 4, reusedRoutes: 2, reopenedRoutes: 1, routeReuseRate: 0.75, promptCacheHitRate: 0.86 },
    },
    daily,
    byDirection: [
      {
        directionId: 7,
        directionName: 'proj',
        externalRef: 'https://tracker.example/PROJ-1',
        userDurationMs: 90 * minute,
        agentDurationMs: 6 * hour,
        leverageRatio: 4,
        interactions: 9,
        sessionCount: 1,
        totalTokens: 3_000_000,
        estimatedCostUsd: 10,
        items: [
          {
            sessionId,
            taskId: 42,
            title: '修延迟',
            externalRef: 'PROJ-42',
            status: 'active',
            botName: 'Claude',
            nodeId: 'build-host',
            effortSource: 'external',
            userDurationMs: 90 * minute,
            agentDurationMs: 6 * hour,
            interactions: 9,
            totalTokens: 3_000_000,
            estimatedCostUsd: 10,
            latestSummary: '已经找到根因',
          },
        ],
      },
      {
        directionId: 0,
        directionName: '未归类',
        externalRef: '',
        userDurationMs: 30 * minute,
        agentDurationMs: 3 * hour,
        leverageRatio: 6,
        interactions: 3,
        sessionCount: 1,
        totalTokens: 1_000_000,
        estimatedCostUsd: 2.5,
        items: [
          {
            sessionId: 'aaaaaaaa-0000-0000-0000-000000000000',
            taskId: 0,
            title: '随手问',
            externalRef: '',
            status: '',
            botName: 'Codex',
            nodeId: '',
            effortSource: 'estimated',
            userDurationMs: 30 * minute,
            agentDurationMs: 3 * hour,
            interactions: 3,
            totalTokens: 1_000_000,
            estimatedCostUsd: 2.5,
            latestSummary: '',
          },
        ],
      },
    ],
  }
}

function emptyWorklog(): Worklog {
  return {
    window: 'today',
    from: '2026-12-16',
    to: '2026-12-16',
    syncConfigured: false,
    externalSourceConfigured: false,
    warnings: [],
    totals: {
      userDurationMs: 0,
      agentDurationMs: 0,
      totalDurationMs: 0,
      leverageRatio: 0,
      interactions: 0,
      activeSessions: 0,
      activeDirections: 0,
      externalSessions: 0,
      estimatedSessions: 0,
      totalTokens: 0,
      estimatedCostUsd: 0,
    },
    impact: {
      leverage: { ratio: 0, userDurationMs: 0, agentDurationMs: 0, activeDirections: 0, activeSessions: 0 },
      noiseFilter: { totalGraded: 0, filteredInfo: 0, surfacedItems: 0, filterRate: 0 },
      deputy: { totalInterceptions: 0, autoAnswered: 0, pushedBack: 0, completedQuietly: 0, escalated: 0, ignored: 0, historicalFallbackUsed: false },
      decision: {
        totalItems: 0,
        handledItems: 0,
        summarizedItems: 0,
        urgentItems: 0,
        nonUrgentItems: 0,
        quietDmRate: 0,
        medianReplyDelayMs: 0,
        answered: 0,
        awayOver30mMedianDelayMs: 0,
        awayOver30mAnswered: 0,
      },
      memoryAndCache: { notesUpdates: 0, resolvedComments: 0, totalRoutes: 0, reusedRoutes: 0, reopenedRoutes: 0, routeReuseRate: 0, promptCacheHitRate: 0 },
    },
    daily: [day('2026-12-16', 0, 0)],
    byDirection: [],
  }
}

interface Call {
  method: string
  path: string
  body?: Record<string, unknown>
}

// FakeServer answers the worklog API from memory, as kow run would.
class FakeServer {
  calls: Call[] = []
  empty = false

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1')
    const method = init?.method ?? 'GET'
    const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : undefined
    this.calls.push({ method, path: `${url.pathname}${url.search}`, body })
    if (url.pathname === '/api/worklog' && method === 'GET') {
      const window = url.searchParams.get('window') ?? ''
      if (this.empty) return json(emptyWorklog())
      if (window === 'today') return json(worklogOf(window, [day('2026-12-16', 2 * hour, 9 * hour)]))
      return json(worklogOf(window, [day('2026-12-14', 0, 0), day('2026-12-15', hour, 5 * hour), day('2026-12-16', hour, 4 * hour)]))
    }
    if (url.pathname === '/api/worklog/sync' && method === 'POST') {
      const result: WorklogSyncResult = body?.apply
        ? { ok: true, mode: 'apply', summary: '已同步 1 条', items: [{ direction: 'proj', externalRef: 'PROJ-1', action: 'update', detail: '登记 7.5h', status: 'synced', error: '' }] }
        : { ok: true, mode: 'preview', summary: '将同步 1 条', items: [{ direction: 'proj', externalRef: 'PROJ-1', action: 'update', detail: '登记 7.5h', status: 'planned', error: '' }] }
      return json(result)
    }
    if (url.pathname.startsWith('/api/directions/') && method === 'PATCH') return json({ name: 'proj', description: '', sessionIds: [], externalRef: body?.externalRef })
    if (url.pathname.startsWith('/api/tasks/') && method === 'PATCH') {
      if (body?.externalRef === 'bad ref://x') return json({ error: 'external ref must be one line' }, 400)
      return json({ taskId: 42, externalRef: body?.externalRef })
    }
    return json({ error: 'no such API' }, 404)
  }

  worklogWindows(): string[] {
    return this.calls.filter((call) => call.path.startsWith('/api/worklog?')).map((call) => new URLSearchParams(call.path.split('?')[1]).get('window') ?? '')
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

async function renderWorklog(onOpenMessages = vi.fn()) {
  render(<WorklogView version={0} onOpenMessages={onOpenMessages} />)
  await waitFor(() => expect(screen.getByText('人机杠杆比')).toBeTruthy())
  return onOpenMessages
}

function kpi(label: string): HTMLElement {
  return screen.getByText(label).closest('section') as HTMLElement
}

function chart(): HTMLElement {
  return screen.getByText('每日人机工时趋势').closest('section') as HTMLElement
}

function table(): HTMLElement {
  return screen.getByText('按方向工作量与外部关联').closest('section') as HTMLElement
}

describe('WorklogView', () => {
  it('when the page opens, asks for today and shows the five mission impact cards', async () => {
    await renderWorklog()

    expect(server.worklogWindows()).toEqual(['today'])
    expect(screen.getByRole('tab', { name: '今日' }).getAttribute('aria-selected')).toBe('true')
    expect(kpi('人机杠杆比').textContent).toContain('4.5×')
    expect(kpi('人机杠杆比').textContent).toContain('你投入 2.0h · AI 跑了 9.0h · 并行 2 方向 / 3 会话')
    expect(kpi('信道降噪率').textContent).toContain('75.0%')
    expect(kpi('信道降噪率').textContent).toContain('过滤 30 / 40 条 AI 消息不入队列')
    expect(kpi('副手前置拦截').textContent).toContain('9 次')
    expect(kpi('副手前置拦截').textContent).toContain('代答 4 · 打回 3 · 静默完结 2')
    expect(within(kpi('副手前置拦截')).getByText('含历史推算')).toBeTruthy()
    expect(kpi('决策提速与免打扰').textContent).toContain('4m')
    expect(kpi('决策提速与免打扰').textContent).toContain('免打扰 90.0%')
    expect(kpi('决策提速与免打扰').textContent).toContain('长离开中位 25m · 摘要覆盖 6 条')
    expect(kpi('记忆与缓存复用').textContent).toContain('86.0%')
    expect(kpi('记忆与缓存复用').textContent).toContain('复用 75.0%')
    expect(kpi('记忆与缓存复用').textContent).toContain('笔记更新 5 次 · 批注吸收 3 条')
  })

  it('when the source of exact effort is set and a warning came back, marks the page and shows the warning', async () => {
    await renderWorklog()

    expect(screen.getByText('已接入外部精确工时')).toBeTruthy()
    expect(screen.getByText('worklog source command failed: exit status 1')).toBeTruthy()
  })

  it('when the window is today, shows the day as the user\'s and the agents\' shares, not a lone column', async () => {
    await renderWorklog()

    const share = within(chart()).getByRole('img', { name: /2026-12-16 人机工时占比/ })
    expect(share.getAttribute('aria-label')).toContain('你投入 18.2%')
    expect(within(chart()).queryByRole('list', { name: '每日人机工时趋势' })).toBeNull()
  })

  it('when the user picks 7 days, asks for it and draws a column per day', async () => {
    await renderWorklog()

    fireEvent.click(screen.getByRole('tab', { name: '7 天' }))
    await waitFor(() => expect(within(chart()).getByRole('list', { name: '每日人机工时趋势' })).toBeTruthy())

    expect(server.worklogWindows()).toEqual(['today', '7d'])
    expect(within(within(chart()).getByRole('list', { name: '每日人机工时趋势' })).getAllByRole('listitem')).toHaveLength(3)
    expect(screen.getByText('2026-12-14 至 2026-12-16')).toBeTruthy()
  })

  it('when nothing was recorded, says so, shows — for the ratios without a base, and offers no sync', async () => {
    server.empty = true
    await renderWorklog()

    expect(screen.getByText('这段时间还没有记录到工时')).toBeTruthy()
    expect(within(kpi('人机杠杆比')).getByText('—')).toBeTruthy()
    expect(kpi('信道降噪率').querySelector('.kpi-value')?.textContent).toBe('—')
    expect(kpi('决策提速与免打扰').textContent).toContain('免打扰 —')
    expect(kpi('记忆与缓存复用').textContent).toContain('复用 —')
    expect(screen.queryByText('同步到外部看板')).toBeNull()
    expect(screen.queryByText('已接入外部精确工时')).toBeNull()
    expect(screen.queryByText('每日人机工时趋势')).toBeNull()
  })

  it('when a direction is expanded, lists its sessions with their badges, and opens a session\'s messages on a click', async () => {
    const onOpenMessages = await renderWorklog()

    expect(within(table()).queryByText('修延迟')).toBeNull()
    const link = within(table()).getByRole('link', { name: 'https://tracker.example/PROJ-1' })
    expect(link.getAttribute('href')).toBe('https://tracker.example/PROJ-1')
    fireEvent.click(within(table()).getByRole('button', { name: '展开「proj」的会话' }))

    const row = within(table()).getByText('修延迟').closest('tr') as HTMLElement
    expect(within(row).getByText('精确')).toBeTruthy()
    expect(within(row).getByText('build-host')).toBeTruthy()
    expect(within(row).getByText('Claude')).toBeTruthy()
    expect(within(row).getByText('PROJ-42')).toBeTruthy()
    expect(within(row).getByText('已经找到根因')).toBeTruthy()
    fireEvent.click(within(row).getByText('修延迟'))
    expect(onOpenMessages).toHaveBeenCalledWith({ sessionId, title: '修延迟' })

    fireEvent.click(within(table()).getByRole('button', { name: '展开「未归类」的会话' }))
    const loose = within(table()).getByText('随手问').closest('tr') as HTMLElement
    expect(within(loose).getByText('估算')).toBeTruthy()
    expect(within(loose).getByText('非托管任务')).toBeTruthy()
  })

  it('when the user edits a direction\'s and a task\'s external ref, saves each and reads the worklog again; a bad ref shows the error', async () => {
    await renderWorklog()

    fireEvent.click(within(table()).getByRole('button', { name: '编辑「proj」的外部关联' }))
    fireEvent.change(within(table()).getByRole('textbox', { name: '「proj」的外部关联' }), { target: { value: 'PROJ-9' } })
    fireEvent.click(within(table()).getByRole('button', { name: '保存' }))
    await waitFor(() => expect(server.calls.some((call) => call.method === 'PATCH' && call.path === '/api/directions/proj')).toBe(true))
    expect(server.calls.find((call) => call.method === 'PATCH')?.body).toEqual({ externalRef: 'PROJ-9' })
    await waitFor(() => expect(server.worklogWindows()).toEqual(['today', 'today']))

    fireEvent.click(within(table()).getByRole('button', { name: '展开「proj」的会话' }))
    fireEvent.click(within(table()).getByRole('button', { name: '编辑「修延迟」的外部关联' }))
    fireEvent.change(within(table()).getByRole('textbox', { name: '「修延迟」的外部关联' }), { target: { value: 'bad ref://x' } })
    fireEvent.click(within(table()).getByRole('button', { name: '保存' }))
    await waitFor(() => expect(within(table()).getByText('external ref must be one line')).toBeTruthy())
    expect(server.calls.filter((call) => call.method === 'PATCH').map((call) => call.path)).toEqual(['/api/directions/proj', '/api/tasks/42'])
  })

  it('when the user syncs, previews what the sync command would change, then applies it on confirm', async () => {
    await renderWorklog()

    fireEvent.click(screen.getByRole('button', { name: '同步到外部看板' }))
    const dialog = await screen.findByRole('dialog', { name: '同步到外部看板' })
    await waitFor(() => expect(within(dialog).getByText('将同步 1 条')).toBeTruthy())
    expect(within(dialog).getByText('planned')).toBeTruthy()
    expect(within(dialog).getByText('登记 7.5h')).toBeTruthy()
    expect(server.calls.filter((call) => call.path === '/api/worklog/sync').map((call) => call.body)).toEqual([{ window: 'today', apply: false }])

    fireEvent.click(within(dialog).getByRole('button', { name: '确认同步' }))
    await waitFor(() => expect(within(dialog).getByText('已同步 1 条')).toBeTruthy())
    expect(within(dialog).getByText('synced')).toBeTruthy()
    expect(server.calls.filter((call) => call.path === '/api/worklog/sync').map((call) => call.body)).toEqual([
      { window: 'today', apply: false },
      { window: 'today', apply: true },
    ])

    fireEvent.click(within(dialog).getByRole('button', { name: '完成' }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
