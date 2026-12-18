import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { QueueItem } from '../api'
import QueueView from './QueueView'

interface Call {
  method: string
  path: string
  body?: unknown
}

const managedHint = '经 Kowalski 转发到工作群 Thread，并唤醒干活 AI'
const managedPlaceholder = '写给干活 AI 的回复，经 Kowalski 发到飞书 Thread 并唤醒它。⌘/Ctrl + Enter 发送'

function queueItem(fields: Partial<QueueItem>): QueueItem {
  return {
    sessionId: 's1',
    messageId: 'm1',
    needs: 'decide',
    group: 'decide',
    status: 'pending',
    urgent: false,
    headline: '要不要补单测',
    summary: null,
    message: '要补吗？',
    messageAt: '2026-12-14T08:00:00Z',
    waitingSeconds: 60,
    direction: 'proj',
    session: { title: '补单测', state: 'needs_you', link: 'https://chat.example.com/thread/1' },
    replyMode: 'managed_thread',
    replyHint: managedHint,
    taskId: 1,
    ...fields,
  }
}

// FakeServer answers the dashboard API from memory, as kow run would.
class FakeServer {
  calls: Call[] = []
  replyStatus = 200
  items: QueueItem[] = [queueItem({})]

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1')
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    this.calls.push({ method, path: url.pathname, body })
    const route = `${method} ${url.pathname}`
    const replied = /^POST \/api\/queue\/([^/]+)\/([^/]+)\/reply$/.exec(route)
    switch (true) {
      case route === 'GET /api/directions':
        return json([{ name: 'proj', description: '', sessionIds: ['s1'], createdAt: '', updatedAt: '' }])
      case route === 'GET /api/queue': {
        const items = this.items.filter((item) => item.status === 'pending')
        return json({
          items,
          groupCounts: { urgent: 0, decide: items.length, review: 0, operate: 0, track: 0 },
          directionCounts: { proj: items.length },
          unassignedCount: 0,
        })
      }
      case replied !== null: {
        if (this.replyStatus !== 200) return json({ error: '飞书拒绝了这条消息' }, this.replyStatus)
        const item = this.items.find((one) => one.sessionId === replied![1] && one.messageId === replied![2])
        if (!item) return json({ error: 'not found' }, 404)
        item.status = 'handled'
        return json({
          sessionId: item.sessionId,
          messageId: item.messageId,
          status: 'handled',
          updatedAt: '2026-12-14T08:01:00Z',
          triggerId: '',
          taskId: item.taskId,
          threadMessageId: item.taskId ? 'om_reply' : undefined,
        })
      }
    }
    return json({ error: 'no such API' }, 404)
  }

  last(method: string, path: string): Call | undefined {
    return this.calls.filter((call) => call.method === method && call.path === path).at(-1)
  }
}

function json(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), { status, headers: { 'Content-Type': 'application/json' } })
}

let server: FakeServer
let onChanged: ReturnType<typeof vi.fn>

beforeEach(() => {
  server = new FakeServer()
  vi.stubGlobal('fetch', vi.fn(server.handle))
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function renderQueue() {
  onChanged = vi.fn()
  render(<QueueView version={0} onOpenMessages={vi.fn()} onChanged={onChanged} />)
  await waitFor(() => expect(screen.getAllByRole('heading').length).toBe(server.items.length))
}

function card(headline: string): HTMLElement {
  return screen.getByRole('heading', { name: headline }).closest('article') as HTMLElement
}

async function writeManagedReply(text: string): Promise<HTMLElement> {
  fireEvent.click(within(card('要不要补单测')).getByRole('button', { name: '经 Kowalski 回复' }))
  const box = within(card('要不要补单测')).getByPlaceholderText(managedPlaceholder)
  fireEvent.change(box, { target: { value: text } })
  return box
}

describe('QueueView replies', () => {
  it('when an item waits on a managed task, offers to reply through Kowalski and keeps the link to its thread', async () => {
    await renderQueue()

    const item = card('要不要补单测')
    expect(within(item).getByText('打开原会话 ↗').getAttribute('href')).toBe('https://chat.example.com/thread/1')
    expect(within(item).getByRole('button', { name: '经 Kowalski 回复' }).getAttribute('title')).toBe(managedHint)
    expect(within(item).queryByText('直接回复 AI')).toBeNull()
    expect(within(item).queryByText(/当前会话需在原聊天窗口回复/)).toBeNull()

    fireEvent.click(within(item).getByRole('button', { name: '经 Kowalski 回复' }))

    expect(within(item).getByPlaceholderText(managedPlaceholder)).toBeTruthy()
    expect(within(item).getByText(managedHint)).toBeTruthy()
    expect(within(item).getByText('打开原会话 ↗')).toBeTruthy()
  })

  it('when a reply to a managed task is sent with ⌘/Ctrl + Enter, posts it for Kowalski to forward and says it went to the thread', async () => {
    await renderQueue()
    const box = await writeManagedReply('补，先补 sync')

    fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true })

    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(server.last('POST', '/api/queue/s1/m1/reply')?.body).toEqual({ text: '补，先补 sync' })
    expect(document.querySelector('.notice.success')?.textContent).toContain(
      '已经 Kowalski 回复到飞书 Thread「补单测」，事项已移出待办。干活 AI 的下一条回复会出现在会话消息里。',
    )
  })

  it('when a reply to a managed task is sent with the button, posts it the same way', async () => {
    await renderQueue()
    await writeManagedReply('不补')

    const send = within(card('要不要补单测')).getByRole('button', { name: '经 Kowalski 回复' })
    fireEvent.click(send)

    expect(send.textContent).toBe('发送中…')
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(server.last('POST', '/api/queue/s1/m1/reply')?.body).toEqual({ text: '不补' })
    expect(document.querySelector('.notice.success')?.textContent).toContain('已经 Kowalski 回复到飞书 Thread「补单测」')
  })

  it('when the reply to a managed task does not go out, says so and keeps the text for another try', async () => {
    server.replyStatus = 502
    await renderQueue()
    const box = await writeManagedReply('补，先补 sync')

    fireEvent.keyDown(box, { key: 'Enter', metaKey: true })

    await within(card('要不要补单测')).findByText('没有发出去，事项仍在待办：飞书拒绝了这条消息')
    expect((box as HTMLTextAreaElement).value).toBe('补，先补 sync')
    expect(within(card('要不要补单测')).getByRole('button', { name: '经 Kowalski 回复' }).hasAttribute('disabled')).toBe(false)
    expect(onChanged).not.toHaveBeenCalled()
    expect(document.querySelector('.notice.success')).toBeNull()
  })

  it('when an item waits on a headless session, replies to the AI directly as before', async () => {
    server.items = [queueItem({ replyMode: 'headless', replyHint: '作为下一轮输入直接发给 AI', taskId: undefined })]
    await renderQueue()
    const item = card('要不要补单测')

    fireEvent.click(within(item).getByRole('button', { name: '直接回复 AI' }))
    fireEvent.change(within(item).getByPlaceholderText('写给 AI 的回复，会作为它的下一轮输入。⌘/Ctrl + Enter 发送'), {
      target: { value: '补' },
    })
    fireEvent.click(within(item).getByRole('button', { name: '发送给 AI' }))

    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(server.last('POST', '/api/queue/s1/m1/reply')?.body).toEqual({ text: '补' })
    expect(document.querySelector('.notice.success')?.textContent).toContain(
      '已投递给会话「补单测」，事项已移出待办。AI 的下一条回复会出现在会话消息里。',
    )
  })

  it('when the message link command found the message\'s link, opens the message, and an item without one falls back to its session\'s link', async () => {
    server.items = [
      queueItem({ headline: '定位到消息', messageLink: 'https://chat.example.com/message/m1' }),
      queueItem({ messageId: 'm2', headline: '只有会话链接' }),
    ]
    await renderQueue()

    const linked = card('定位到消息')
    expect(within(linked).getByText('打开原消息 ↗').getAttribute('href')).toBe('https://chat.example.com/message/m1')
    expect(within(linked).queryByText('打开原会话 ↗')).toBeNull()
    const unlinked = card('只有会话链接')
    expect(within(unlinked).getByText('打开原会话 ↗').getAttribute('href')).toBe('https://chat.example.com/thread/1')
    expect(within(unlinked).queryByText('打开原消息 ↗')).toBeNull()
  })

  it('when an item can only be answered in its chat, points to the chat and offers no reply box', async () => {
    server.items = [queueItem({ replyMode: 'open_only', replyHint: '这个会话不是 headless 的', taskId: undefined })]
    await renderQueue()
    const item = card('要不要补单测')

    expect(within(item).getByText('当前会话需在原聊天窗口回复：这个会话不是 headless 的')).toBeTruthy()
    expect(within(item).getByText('打开原会话 ↗').className).toContain('primary')
    expect(within(item).queryByRole('button', { name: /回复/ })).toBeNull()
    expect(item.querySelector('textarea')).toBeNull()
  })
})
