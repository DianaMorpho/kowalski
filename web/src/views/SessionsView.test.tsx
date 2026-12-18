import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ManagedTask } from '../api'
import SessionsView from './SessionsView'

interface Call {
  method: string
  path: string
  body?: unknown
}

const sessionId = '11111111-2222-3333-4444-555555555555'

// FakeServer answers the dashboard API from memory, as kow run would.
class FakeServer {
  calls: Call[] = []
  tasksStatus = 200
  tasks: ManagedTask[] = [
    {
      taskId: 1,
      direction: 'proj',
      title: '补单测',
      goal: '给 sync 补单测',
      status: 'waiting_user',
      workerBot: { appId: 'cli_claude', name: 'Claude' },
      chatId: 'oc_work',
      threadRootId: 'om_root',
      threadLink: 'https://chat.example.com/thread/1',
      sessionId,
      autoRoundCount: 0,
      createdAt: '2026-12-14T08:00:00Z',
      updatedAt: '2026-12-14T08:00:00Z',
    },
  ]

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1')
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    this.calls.push({ method, path: url.pathname, body })
    switch (`${method} ${url.pathname}`) {
      case 'GET /api/sessions':
        return json({
          sessions: [
            { id: sessionId, title: '补单测会话', state: 'working', direction: 'proj', pendingItems: 0, urgentItems: 0 },
            { id: 'other', title: '别的会话', state: 'idle', direction: '', pendingItems: 0, urgentItems: 0 },
            { id: 'remote', title: 'devbox 上的会话', state: 'idle', direction: '', pendingItems: 0, urgentItems: 0, nodeId: 'devbox' },
          ],
          unreachableBotAppIds: [],
        })
      case 'GET /api/directions':
        return json([{ name: 'proj', description: '', sessionIds: [sessionId], createdAt: '', updatedAt: '' }])
      case 'GET /api/tasks':
        if (this.tasksStatus !== 200) return json({ error: 'no such API' }, this.tasksStatus)
        return json(this.tasks.filter((task) => task.status !== 'closed'))
      case 'POST /api/tasks/1/close':
        this.tasks[0].status = 'closed'
        return json({ ...this.tasks[0], alreadyClosed: false, sessionClosed: true, closedItems: 1 })
    }
    return json({ error: 'no such API' }, 404)
  }
}

function json(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), { status, headers: { 'Content-Type': 'application/json' } })
}

let server: FakeServer

beforeEach(() => {
  server = new FakeServer()
  vi.stubGlobal('fetch', vi.fn(server.handle))
  vi.spyOn(window, 'confirm').mockImplementation(() => {
    throw new Error('window.confirm is not allowed')
  })
})

afterEach(() => {
  cleanup()
  expect(window.confirm).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function renderSessions() {
  render(<SessionsView version={0} onOpenMessages={vi.fn()} />)
  await waitFor(() => expect(screen.getByText('补单测会话')).toBeTruthy())
}

describe('SessionsView tasks', () => {
  it('when Kowalski handed tasks to bots, lists each open task with its status, bot and thread link, and marks its session', async () => {
    await renderSessions()

    const panel = await waitFor(() => document.querySelector('.tasks-panel') as HTMLElement)
    expect(within(panel).getByText('#1 补单测')).toBeTruthy()
    expect(within(panel).getByText('等你回复')).toBeTruthy()
    expect(within(panel).getByText('Claude')).toBeTruthy()
    expect(within(panel).getByText('打开话题 ↗').getAttribute('href')).toBe('https://chat.example.com/thread/1')
    expect(screen.getByText('托管 #1')).toBeTruthy()
  })

  it('when the user closes a task, asks to confirm in the row, then closes it and lists it no more', async () => {
    await renderSessions()
    const panel = await waitFor(() => document.querySelector('.tasks-panel') as HTMLElement)

    fireEvent.click(within(panel).getByText('回收关闭'))
    expect(server.calls.some((call) => call.method === 'POST')).toBe(false)
    fireEvent.click(within(panel).getByText('确认回收'))

    await waitFor(() => expect(document.querySelector('.tasks-panel')).toBeNull())
    const close = server.calls.find((call) => call.method === 'POST' && call.path === '/api/tasks/1/close')
    expect(close?.body).toEqual({ reason: '在看板上回收关闭' })
    expect(screen.queryByText('托管 #1')).toBeNull()
  })

  it('when the user cancels closing, closes nothing', async () => {
    await renderSessions()
    const panel = await waitFor(() => document.querySelector('.tasks-panel') as HTMLElement)

    fireEvent.click(within(panel).getByText('回收关闭'))
    fireEvent.click(within(panel).getByText('取消'))

    expect(within(panel).getByText('回收关闭')).toBeTruthy()
    expect(server.calls.some((call) => call.method === 'POST')).toBe(false)
  })

  it('when kow serves no tasks, shows the sessions as before', async () => {
    server.tasksStatus = 404
    await renderSessions()

    expect(screen.getByText('别的会话')).toBeTruthy()
    expect(document.querySelector('.tasks-panel')).toBeNull()
    expect(document.querySelector('.notice.error')).toBeNull()
  })
})

describe('SessionsView nodes', () => {
  it('when a session runs on a kow node, marks it with the node and leaves the sessions of this machine unmarked', async () => {
    await renderSessions()

    const remoteRow = screen.getByText('devbox 上的会话').closest('tr') as HTMLElement
    const badge = within(remoteRow).getByText('devbox')
    expect(badge.className).toContain('node-badge')
    expect(badge.getAttribute('title')).toContain('kow node')
    const localRow = screen.getByText('别的会话').closest('tr') as HTMLElement
    expect(localRow.querySelector('.node-badge')).toBeNull()
  })
})
