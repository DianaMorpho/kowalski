import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ManagedTask, NoteComment } from '../api'
import NotesView from './NotesView'

vi.mock('../components/Mermaid', () => ({
  default: ({ chart }: { chart: string }) => (
    <div className="mermaid">
      <svg>
        <text>{chart}</text>
      </svg>
    </div>
  ),
}))

const markdown = [
  '# proj',
  '',
  '## 值守',
  '',
  '告警 A 要删，见 [m1](kowalski://message/s1/m1) 原文',
  '',
  '告警 B 要留',
  '',
  '```mermaid',
  'graph TD; 告警-->要删',
  '```',
  '',
  '- 第一项 **加粗** 说明',
  '- 第二项',
].join('\n')

interface Call {
  method: string
  path: string
  body?: unknown
}

function managedTask(fields: Partial<ManagedTask>): ManagedTask {
  return {
    taskId: 1,
    direction: 'proj',
    title: '补单测',
    goal: '给 sync 补单测',
    status: 'waiting_user',
    workerBot: { appId: 'cli_claude', name: 'Claude' },
    chatId: 'oc_work',
    threadRootId: 'om_root',
    threadLink: 'https://chat.example.com/thread/1',
    autoRoundCount: 0,
    createdAt: '2026-12-14T08:00:00Z',
    updatedAt: '2026-12-14T08:00:00Z',
    ...fields,
  }
}

// FakeServer answers the dashboard API from memory, as kow run would.
class FakeServer {
  comments: NoteComment[] = []
  calls: Call[] = []
  syncStatus = 200
  tasksStatus = 200
  tasks: ManagedTask[] = []
  private nextId = 1

  add(comment: Partial<NoteComment>): NoteComment {
    const stored: NoteComment = { id: this.nextId++, source: 'dashboard', body: '', status: 'open', createdAt: new Date().toISOString(), ...comment }
    this.comments.push(stored)
    return stored
  }

  handle = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://127.0.0.1')
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    this.calls.push({ method, path: url.pathname, body })
    const route = `${method} ${url.pathname}`
    const id = Number(/\/api\/comments\/(\d+)/.exec(url.pathname)?.[1])
    const comment = this.comments.find((item) => item.id === id)
    const open = this.comments.filter((item) => item.status === 'open')
    switch (true) {
      case route === 'GET /api/directions':
        return json([{ name: 'proj', description: '', sessionIds: [], createdAt: '', updatedAt: '' }])
      case route === 'GET /api/directions/proj/notes':
        return json({ direction: 'proj', written: true, markdown, openComments: open, history: [] })
      case route === 'GET /api/directions/proj/comments':
        return json(url.searchParams.get('all') === 'true' ? this.comments : open)
      case route === 'POST /api/directions/proj/comments':
        return json(this.add({ quote: body.quote, quotePrefix: body.quotePrefix, quoteSuffix: body.quoteSuffix, body: body.body }), 201)
      case route === 'GET /api/tasks':
        if (this.tasksStatus !== 200) return json({ error: 'no such API' }, this.tasksStatus)
        return json(this.tasks.filter((task) => task.direction === url.searchParams.get('direction') && task.status !== 'closed'))
      case route === 'POST /api/directions/proj/notes/sync':
        if (this.syncStatus !== 200) return json({ error: 'the notes of this direction are being written' }, this.syncStatus)
        return json({ direction: 'proj', items: 0, written: true, repliedComments: 0 })
      case !comment:
        return json({ error: 'not found' }, 404)
      case comment!.status !== 'open':
        return json({ error: 'comment is resolved' }, 409)
      case method === 'PATCH':
        comment!.body = body.body
        return json(comment)
      case method === 'DELETE':
        this.comments = this.comments.filter((item) => item !== comment)
        return new Response(null, { status: 204 })
      case url.pathname.endsWith('/resolve'):
        Object.assign(comment!, { status: 'resolved', reply: body.reply })
        return json(comment)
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
let onOpenMessages: ReturnType<typeof vi.fn>

async function renderNotes() {
  onOpenMessages = vi.fn()
  render(<NotesView direction="proj" version={0} onOpenMessages={onOpenMessages} />)
  await waitFor(() => expect(document.querySelector('.annotated p')).not.toBeNull())
}

function notesRoot(): HTMLElement {
  return document.querySelector('.annotated') as HTMLElement
}

function paragraph(text: string): HTMLElement {
  return Array.from(notesRoot().querySelectorAll('p')).find((p) => p.textContent?.includes(text)) as HTMLElement
}

function marksFor(id: number): HTMLElement[] {
  return Array.from(notesRoot().querySelectorAll<HTMLElement>('mark.comment-highlight')).filter((mark) =>
    (mark.dataset.commentKeys ?? '').split(' ').includes(String(id)),
  )
}

function card(id: number): HTMLElement {
  return document.querySelector(`.comments [data-comment-id="${id}"]`) as HTMLElement
}

// selectWords selects words of one text node, as a drag does, and lets go of the mouse.
async function selectWords(node: Node, start: number, end: number) {
  const range = document.createRange()
  range.setStart(node, start)
  range.setEnd(node, end)
  const selection = window.getSelection()!
  selection.removeAllRanges()
  selection.addRange(range)
  fireEvent.mouseUp(notesRoot())
  return screen.findByRole('button', { name: '💬 批注' })
}

beforeEach(() => {
  server = new FakeServer()
  vi.stubGlobal('fetch', vi.fn(server.handle))
  vi.spyOn(window, 'prompt').mockImplementation(() => {
    throw new Error('window.prompt is not allowed')
  })
  vi.spyOn(window, 'confirm').mockImplementation(() => {
    throw new Error('window.confirm is not allowed')
  })
  Element.prototype.scrollIntoView = vi.fn()
})

afterEach(() => {
  cleanup()
  window.getSelection()?.removeAllRanges()
  expect(window.prompt).not.toHaveBeenCalled()
  expect(window.confirm).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('NotesView inline comments', () => {
  it('when the notes have open comments, highlights the words each quotes, the repeated ones by their context, and tags the rest', async () => {
    const second = server.add({ quote: '告警', quotePrefix: '要删，见 m1 原文', quoteSuffix: 'B 要留', body: '第二条告警' })
    const crossing = server.add({ quote: '第一项 加粗', body: '跨标签' })
    const section = server.add({ source: 'obsidian', quote: '值守', body: '小节批注' })
    const gone = server.add({ quote: '早就删掉的话', body: '原文没了' })
    const whole = server.add({ body: '整篇批注' })

    await renderNotes()

    await waitFor(() => expect(marksFor(second.id)).toHaveLength(1))
    expect(marksFor(second.id)[0].closest('p')).toBe(paragraph('告警 B 要留'))
    expect(marksFor(crossing.id).map((mark) => mark.textContent).join('')).toBe('第一项 加粗')
    expect(notesRoot().querySelector('.mermaid mark')).toBeNull()
    expect(within(card(section.id)).getByText('小节引用')).toBeTruthy()
    expect(within(card(gone.id)).getByText('原文已变更')).toBeTruthy()
    expect(within(card(whole.id)).getByText('整篇')).toBeTruthy()
    expect(marksFor(section.id)).toHaveLength(0)
    expect(marksFor(gone.id)).toHaveLength(0)
  })

  it('when words are selected and 💬 批注 is clicked, previews them, and ⌘+Enter adds the comment with its context', async () => {
    await renderNotes()
    const text = paragraph('告警 A 要删').firstChild!

    fireEvent.click(await selectWords(text, 5, 7))

    const composer = await screen.findByPlaceholderText('告诉 Kowalski 这里怎么改')
    expect(document.querySelector('.composer .comment-quote')?.textContent).toBe('要删')
    expect(Array.from(notesRoot().querySelectorAll('mark.draft')).map((mark) => mark.textContent)).toEqual(['要删'])
    expect(screen.queryByRole('button', { name: '💬 批注' })).toBeNull()

    fireEvent.change(composer, { target: { value: '这条删掉' } })
    fireEvent.keyDown(composer, { key: 'Enter', metaKey: true })

    await waitFor(() => expect(server.comments).toHaveLength(1))
    expect(server.last('POST', '/api/directions/proj/comments')?.body).toEqual({
      quote: '要删',
      quotePrefix: 'proj 值守 告警 A',
      quoteSuffix: '，见 m1 原文 告警 B 要留 第一项 加粗 说明 第二项',
      body: '这条删掉',
    })
    await waitFor(() => expect(marksFor(server.comments[0].id).map((mark) => mark.textContent)).toEqual(['要删']))
    expect(notesRoot().querySelector('mark.draft')).toBeNull()
    expect(screen.queryByPlaceholderText('告诉 Kowalski 这里怎么改')).toBeNull()
  })

  it('when the draft is cancelled with Esc, adds nothing and clears the preview', async () => {
    await renderNotes()
    fireEvent.click(await selectWords(paragraph('告警 B 要留').firstChild!, 0, 2))
    const composer = await screen.findByPlaceholderText('告诉 Kowalski 这里怎么改')

    fireEvent.keyDown(composer, { key: 'Escape' })

    await waitFor(() => expect(screen.queryByPlaceholderText('告诉 Kowalski 这里怎么改')).toBeNull())
    expect(notesRoot().querySelector('mark.draft')).toBeNull()
    expect(server.last('POST', '/api/directions/proj/comments')).toBeUndefined()
  })

  it('when a highlight is clicked, picks its card; when a card is clicked, picks and scrolls to its words; a click elsewhere lets go', async () => {
    const first = server.add({ quote: '告警 A', body: '一' })
    const second = server.add({ quote: '要留', body: '二' })
    await renderNotes()
    await waitFor(() => expect(marksFor(second.id)).toHaveLength(1))

    fireEvent.click(marksFor(first.id)[0])

    await waitFor(() => expect(card(first.id).classList.contains('active')).toBe(true))
    expect(marksFor(first.id)[0].classList.contains('active')).toBe(true)

    fireEvent.click(within(card(second.id)).getByText('二'))

    await waitFor(() => expect(marksFor(second.id)[0].classList.contains('active')).toBe(true))
    expect(marksFor(first.id)[0].classList.contains('active')).toBe(false)
    expect(marksFor(second.id)[0].scrollIntoView).toHaveBeenCalledWith({ behavior: 'smooth', block: 'center' })

    fireEvent.mouseDown(document.querySelector('.notes-header')!)

    await waitFor(() => expect(card(second.id).classList.contains('active')).toBe(false))
    expect(notesRoot().querySelector('mark.active')).toBeNull()
  })

  it('when comments overlap, clicking the shared words goes through them in turn', async () => {
    const first = server.add({ quote: '告警 A 要删', body: '一' })
    const second = server.add({ quote: 'A 要删，见', body: '二' })
    await renderNotes()
    await waitFor(() => expect(notesRoot().querySelector('mark.stacked')).not.toBeNull())
    const shared = () => notesRoot().querySelector('mark.stacked') as HTMLElement

    fireEvent.click(shared())
    await waitFor(() => expect(card(first.id).classList.contains('active')).toBe(true))
    fireEvent.click(shared())

    await waitFor(() => expect(card(second.id).classList.contains('active')).toBe(true))
    expect(card(first.id).classList.contains('active')).toBe(false)
  })

  it('when a message link inside a highlight is clicked, opens the message and picks no comment', async () => {
    const linked = server.add({ quote: '见 m1', body: '链接' })
    await renderNotes()
    await waitFor(() => expect(marksFor(linked.id).length).toBeGreaterThan(0))

    fireEvent.click(notesRoot().querySelector('a.message-ref')!)

    expect(onOpenMessages).toHaveBeenCalledWith({ sessionId: 's1', messageId: 'm1' })
    expect(card(linked.id).classList.contains('active')).toBe(false)
  })

  it('when the page renders again with a new message handler while words are highlighted, keeps the highlights and opens messages with the new handler', async () => {
    const linked = server.add({ quote: 'm1 原文', body: '链接和后面的字' })
    const { rerender } = render(<NotesView direction="proj" version={0} onOpenMessages={vi.fn()} />)
    await waitFor(() => expect(marksFor(linked.id).length).toBeGreaterThan(1))
    const handler = vi.fn()

    rerender(<NotesView direction="proj" version={1} onOpenMessages={handler} />)
    await waitFor(() => expect(server.calls.filter((call) => call.path === '/api/directions/proj/notes')).toHaveLength(2))
    fireEvent.click(notesRoot().querySelector('a.message-ref')!)

    expect(marksFor(linked.id).map((mark) => mark.textContent).join('')).toBe('m1 原文')
    expect(handler).toHaveBeenCalledWith({ sessionId: 's1', messageId: 'm1' })
  })

  it('when an open comment is edited in place, saves the new words', async () => {
    const comment = server.add({ quote: '要留', body: '旧的' })
    await renderNotes()

    fireEvent.click(within(card(comment.id)).getByRole('button', { name: '编辑' }))
    const editor = within(card(comment.id)).getByDisplayValue('旧的')
    fireEvent.change(editor, { target: { value: '新的' } })
    fireEvent.keyDown(editor, { key: 'Enter', ctrlKey: true })

    await waitFor(() => expect(within(card(comment.id)).getByText('新的')).toBeTruthy())
    expect(server.last('PATCH', `/api/comments/${comment.id}`)?.body).toEqual({ body: '新的' })
  })

  it('when an open comment is deleted, asks in place first and deletes only on the second click', async () => {
    const comment = server.add({ quote: '要留', body: '写错了' })
    await renderNotes()
    await waitFor(() => expect(marksFor(comment.id)).toHaveLength(1))

    fireEvent.click(within(card(comment.id)).getByRole('button', { name: '删除' }))
    expect(within(card(comment.id)).getByText(/删除这条批注？/)).toBeTruthy()
    expect(server.last('DELETE', `/api/comments/${comment.id}`)).toBeUndefined()
    fireEvent.click(within(card(comment.id)).getByRole('button', { name: '删除' }))

    await waitFor(() => expect(card(comment.id)).toBeNull())
    expect(marksFor(comment.id)).toHaveLength(0)
  })

  it('when an open comment is resolved, takes an optional reply in place', async () => {
    const comment = server.add({ quote: '要留', body: '要改吗' })
    await renderNotes()

    fireEvent.click(within(card(comment.id)).getByRole('button', { name: '标记已解决' }))
    fireEvent.change(within(card(comment.id)).getByPlaceholderText(/回复（可选）/), { target: { value: '不用改' } })
    fireEvent.click(within(card(comment.id)).getByRole('button', { name: '确认解决' }))

    await waitFor(() => expect(card(comment.id)).toBeNull())
    expect(server.last('POST', `/api/comments/${comment.id}/resolve`)?.body).toEqual({ reply: '不用改' })
  })

  it('when a comment on the whole notes is added and synced while another sync runs, keeps the comment and says it waits for the next sync', async () => {
    server.syncStatus = 409
    await renderNotes()

    fireEvent.click(screen.getByRole('button', { name: '+ 整篇批注' }))
    fireEvent.change(screen.getByPlaceholderText(/对整篇笔记的批注/), { target: { value: '以后只写结论' } })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: '添加并立即同步' }))
    })

    await screen.findByText(/正在同步中（另一轮还没结束）/)
    expect(server.comments.map((comment) => [comment.quote, comment.body])).toEqual([[undefined, '以后只写结论']])
    expect(server.last('POST', '/api/directions/proj/notes/sync')).toBeDefined()
    expect(screen.getByRole('button', { name: '+ 整篇批注' })).toBeTruthy()
  })

  it('when the comment panel is closed and words are commented on, opens the panel with the draft', async () => {
    await renderNotes()
    fireEvent.click(screen.getByRole('button', { name: /^批注/ }))
    expect(document.querySelector('.comments')).toBeNull()

    fireEvent.click(await selectWords(paragraph('告警 B 要留').firstChild!, 0, 2))

    expect(await screen.findByPlaceholderText('告诉 Kowalski 这里怎么改')).toBeTruthy()
    expect(document.querySelector('.composer .comment-quote')?.textContent).toBe('告警')
  })
})

describe('NotesView managed tasks', () => {
  it('when the direction has open managed tasks, lists each with its status, bot and thread link above the notes', async () => {
    server.tasks = [
      managedTask({}),
      managedTask({ taskId: 2, title: '查告警', status: 'active', workerBot: { appId: 'cli_codex', name: 'Codex' }, threadLink: undefined }),
      managedTask({ taskId: 3, title: '别的方向的任务', direction: 'other' }),
      managedTask({ taskId: 4, title: '关掉的任务', status: 'closed' }),
    ]
    await renderNotes()

    const strip = await waitFor(() => document.querySelector('.notes-tasks') as HTMLElement)
    expect(strip.querySelector('.notes-tasks-title')?.textContent).toBe('托管任务 2')
    const rows = Array.from(strip.querySelectorAll<HTMLElement>('.notes-task'))
    expect(rows.map((row) => row.textContent)).toEqual(['等你回复#1 补单测Claude打开话题 ↗', '进行中#2 查告警Codex'])
    expect(within(rows[0]).getByText('等你回复').className).toBe('badge task-waiting_user')
    const link = within(rows[0]).getByText('打开话题 ↗')
    expect(link.getAttribute('href')).toBe('https://chat.example.com/thread/1')
    expect(link.getAttribute('target')).toBe('_blank')
    expect(strip.compareDocumentPosition(document.querySelector('.notes-body')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('when kow serves no tasks, shows no task strip and the notes as before', async () => {
    server.tasksStatus = 404
    await renderNotes()

    await waitFor(() => expect(server.last('GET', '/api/tasks')).toBeDefined())
    expect(document.querySelector('.notes-tasks')).toBeNull()
    expect(document.querySelector('.notice.error')).toBeNull()
    expect(paragraph('告警 B 要留')).toBeTruthy()
  })
})
