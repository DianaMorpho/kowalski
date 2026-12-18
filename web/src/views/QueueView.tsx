import { useEffect, useMemo, useRef, useState } from 'react'
import { api, type Direction, type Group, type ItemStatus, type Queue, type QueueItem, type ReplyMode, type StatusFilter } from '../api'
import Markdown from '../components/Markdown'
import type { DrawerTarget } from '../components/MessageDrawer'
import { formatDuration, formatTime, groupLabels, groups, shortPath, stateLabels } from '../format'
import { navigate } from '../router'

type DirectionFilter = { kind: 'all' } | { kind: 'unassigned' } | { kind: 'name'; name: string }

interface Props {
  version: number
  onOpenMessages: (target: DrawerTarget) => void
  // onChanged tells the app the queue changed, so the urgent banner and the counts follow at once.
  onChanged: () => void
}

const statusTabs: { value: StatusFilter; label: string }[] = [
  { value: 'pending', label: '待处理' },
  { value: 'done', label: '已处理' },
  { value: 'all', label: '全部' },
]

const itemKey = (item: QueueItem) => `${item.sessionId}/${item.messageId}`

function useDebounced<T>(value: T, millis: number): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), millis)
    return () => window.clearTimeout(timer)
  }, [value, millis])
  return debounced
}

export default function QueueView({ version, onOpenMessages, onChanged }: Props) {
  const [status, setStatus] = useState<StatusFilter>('pending')
  const [directionFilter, setDirectionFilter] = useState<DirectionFilter>({ kind: 'all' })
  const [search, setSearch] = useState('')
  const query = useDebounced(search.trim(), 250)
  const [shownGroup, setShownGroup] = useState<Group | 'all'>('all')
  const [queue, setQueue] = useState<Queue | null>(null)
  const [directions, setDirections] = useState<Direction[]>([])
  const [error, setError] = useState('')
  const [delivered, setDelivered] = useState('')
  const [busy, setBusy] = useState<Set<string>>(new Set())

  useEffect(() => {
    api.directions().then(setDirections).catch(() => {})
  }, [version])

  useEffect(() => {
    let cancelled = false
    api
      .queue({
        status,
        direction: directionFilter.kind === 'name' ? directionFilter.name : undefined,
        unassigned: directionFilter.kind === 'unassigned',
        q: query,
      })
      .then((data) => {
        if (!cancelled) {
          setQueue(data)
          setError('')
        }
      })
      .catch((err: Error) => !cancelled && setError(err.message))
    return () => {
      cancelled = true
    }
  }, [status, directionFilter, query, version])

  const grouped = useMemo(() => {
    const map = new Map<Group, QueueItem[]>(groups.map((group) => [group, []]))
    for (const item of queue?.items ?? []) map.get(item.group)?.push(item)
    return map
  }, [queue])

  const setItemStatus = async (item: QueueItem, next: ItemStatus) => {
    const key = itemKey(item)
    setBusy((current) => new Set(current).add(key))
    try {
      await api.setStatus(item, next)
      onChanged()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy((current) => {
        const copy = new Set(current)
        copy.delete(key)
        return copy
      })
    }
  }

  const onReplied = (notice: string) => {
    setDelivered(notice)
    onChanged()
  }

  const total = queue?.items.length ?? 0
  const allCount = Object.values(queue?.directionCounts ?? {}).reduce((sum, n) => sum + n, 0) + (queue?.unassignedCount ?? 0)
  const isActive = (filter: DirectionFilter) =>
    filter.kind === directionFilter.kind && (filter.kind !== 'name' || (directionFilter.kind === 'name' && filter.name === directionFilter.name))

  return (
    <div className="split">
      <aside className="sidebar">
        <input className="input" placeholder="搜索标题、消息、会话…" value={search} onChange={(event) => setSearch(event.target.value)} />
        <div className="segmented">
          {statusTabs.map((tab) => (
            <button key={tab.value} className={status === tab.value ? 'active' : ''} onClick={() => setStatus(tab.value)}>
              {tab.label}
            </button>
          ))}
        </div>
        <div className="side-title">方向</div>
        <nav className="side-list">
          <button className={isActive({ kind: 'all' }) ? 'active' : ''} onClick={() => setDirectionFilter({ kind: 'all' })}>
            <span>全部方向</span>
            <span className="count">{allCount}</span>
          </button>
          {directions.map((direction) => (
            <button
              key={direction.name}
              className={isActive({ kind: 'name', name: direction.name }) ? 'active' : ''}
              onClick={() => setDirectionFilter({ kind: 'name', name: direction.name })}
              title={direction.description}
            >
              <span className="ellipsis">{direction.name}</span>
              <span className="count">{queue?.directionCounts[direction.name] ?? 0}</span>
            </button>
          ))}
          <button className={isActive({ kind: 'unassigned' }) ? 'active' : ''} onClick={() => setDirectionFilter({ kind: 'unassigned' })}>
            <span className="muted">未归类</span>
            <span className="count">{queue?.unassignedCount ?? 0}</span>
          </button>
        </nav>
      </aside>

      <section className="main">
        <div className="toolbar">
          <div className="chips">
            <button className={`chip ${shownGroup === 'all' ? 'active' : ''}`} onClick={() => setShownGroup('all')}>
              全部 <span className="count">{total}</span>
            </button>
            {groups.map((group) => (
              <button
                key={group}
                className={`chip group-${group} ${shownGroup === group ? 'active' : ''}`}
                onClick={() => setShownGroup(shownGroup === group ? 'all' : group)}
              >
                {groupLabels[group]} <span className="count">{queue?.groupCounts[group] ?? 0}</span>
              </button>
            ))}
          </div>
        </div>
        {queue?.sessionsError && <div className="notice warn">botmux 暂时读不到会话，卡片缺少 CLI 和工作目录：{queue.sessionsError}</div>}
        {error && <div className="notice error">{error}</div>}
        {delivered && (
          <div className="notice success">
            {delivered}
            <button className="btn ghost small" onClick={() => setDelivered('')} aria-label="关闭提示">
              ✕
            </button>
          </div>
        )}
        {!queue && !error && <div className="muted pad">加载中…</div>}
        {queue && total === 0 && (
          <div className="empty">
            <div className="empty-title">{status === 'pending' ? '没有待处理的事项' : '没有符合条件的事项'}</div>
            <div className="muted">会话需要你决策、审阅、操作或跟踪时，事项会出现在这里。</div>
          </div>
        )}
        {groups
          .filter((group) => (shownGroup === 'all' || shownGroup === group) && (grouped.get(group)?.length ?? 0) > 0)
          .map((group) => (
            <div key={group} className="group">
              <div className={`group-header group-${group}`}>
                <span className="group-dot" />
                {groupLabels[group]}
                <span className="count">{grouped.get(group)?.length}</span>
              </div>
              {grouped.get(group)?.map((item) => (
                <QueueCard
                  key={itemKey(item)}
                  item={item}
                  busy={busy.has(itemKey(item))}
                  onStatus={(next) => setItemStatus(item, next)}
                  onReplied={onReplied}
                  onOpenMessages={onOpenMessages}
                />
              ))}
            </div>
          ))}
      </section>
    </div>
  )
}

interface CardProps {
  item: QueueItem
  busy: boolean
  onStatus: (status: ItemStatus) => void
  onReplied: (notice: string) => void
  onOpenMessages: (target: DrawerTarget) => void
}

interface ReplyTexts {
  start: string
  placeholder: string
  send: string
  sending: string
  failed: string
  delivered: (title: string) => string
}

const replyTexts: Record<ReplyMode, ReplyTexts | null> = {
  headless: {
    start: '直接回复 AI',
    placeholder: '写给 AI 的回复，会作为它的下一轮输入。⌘/Ctrl + Enter 发送',
    send: '发送给 AI',
    sending: '投递中…',
    failed: '没有投递出去，事项仍在待办',
    delivered: (title) => `已投递给会话「${title}」，事项已移出待办。AI 的下一条回复会出现在会话消息里。`,
  },
  managed_thread: {
    start: '经 Kowalski 回复',
    placeholder: '写给干活 AI 的回复，经 Kowalski 发到飞书 Thread 并唤醒它。⌘/Ctrl + Enter 发送',
    send: '经 Kowalski 回复',
    sending: '发送中…',
    failed: '没有发出去，事项仍在待办',
    delivered: (title) => `已经 Kowalski 回复到飞书 Thread「${title}」，事项已移出待办。干活 AI 的下一条回复会出现在会话消息里。`,
  },
  open_only: null,
}

const removeHint = '只把事项从看板上移走，不会给 AI 发任何消息。适合已在别处处理完、或已过期的事项。'
const ignoreHint = '这件事不需要处理：关掉它，同样不会给 AI 发消息。'

function QueueCard({ item, busy, onStatus, onReplied, onOpenMessages }: CardProps) {
  const [expanded, setExpanded] = useState(false)
  const [replying, setReplying] = useState(false)
  const summary = item.summary
  const pending = item.status === 'pending'
  const reply = pending ? replyTexts[item.replyMode] : null
  // A link the message link command found opens the message itself; otherwise the session's link opens its chat.
  const link = item.messageLink || item.session.link
  const linkLabel = item.messageLink ? '打开原消息 ↗' : '打开原会话 ↗'
  return (
    <article className={`card item ${item.urgent ? 'urgent' : ''} ${pending ? '' : 'done'}`}>
      <div className="item-head">
        <div className="item-badges">
          {item.urgent && <span className="badge red">紧急</span>}
          <span className={`badge group-${item.needs}`}>{groupLabels[item.needs]}</span>
          {item.status === 'handled' && <span className="badge green">已处理</span>}
          {item.status === 'closed' && <span className="badge gray">已关闭</span>}
        </div>
        <h3 className="item-title">{item.headline}</h3>
        <span className="item-wait" title={formatTime(item.messageAt)}>
          {pending ? '已等 ' : '等了 '}
          {formatDuration(item.waitingSeconds)}
        </span>
      </div>

      {summary && (summary.ask || summary.options.length > 0 || summary.recommendation) && (
        <div className="item-summary">
          {summary.stuck && (
            <div>
              <span className="label">卡点</span>
              {summary.stuck}
            </div>
          )}
          {summary.ask && (
            <div>
              <span className="label">问题</span>
              {summary.ask}
            </div>
          )}
          {summary.options.length > 0 && (
            <ul className="options">
              {summary.options.map((option) => (
                <li key={option.key} className={option.key === summary.recommendation ? 'recommended' : ''}>
                  <span className="option-key">{option.key}</span>
                  {option.text}
                </li>
              ))}
            </ul>
          )}
          {summary.recommendation && (
            <div>
              <span className="label">建议</span>
              {summary.recommendation}
              {summary.recommendationReason && <span className="muted">（{summary.recommendationReason}）</span>}
            </div>
          )}
        </div>
      )}

      <div className="item-meta">
        {item.direction ? (
          <button className="tag" onClick={() => navigate({ view: 'notes', direction: item.direction })}>
            {item.direction}
          </button>
        ) : (
          <span className="tag muted">未归类</span>
        )}
        {item.session.cli && <span className="mono">{item.session.cli}</span>}
        <span className="ellipsis" title={item.session.title}>
          {item.session.title || item.sessionId}
        </span>
        {item.session.workingDirectory && (
          <span className="mono muted ellipsis" title={item.session.workingDirectory}>
            {shortPath(item.session.workingDirectory)}
          </span>
        )}
        <span className={`state state-${item.session.state}`}>{stateLabels[item.session.state]}</span>
      </div>

      {expanded && (
        <div className="item-message">
          <Markdown text={item.message || '（消息没有文字）'} compact />
        </div>
      )}

      <div className="item-actions">
        <button className="btn ghost" onClick={() => setExpanded(!expanded)}>
          {expanded ? '收起原文' : '展开原文'}
        </button>
        <button className="btn ghost" onClick={() => onOpenMessages({ sessionId: item.sessionId, messageId: item.messageId, title: item.session.title })}>
          上下文
        </button>
        {item.obsidianUrl && (
          <a className="btn ghost" href={item.obsidianUrl}>
            Open in Obsidian
          </a>
        )}
        {!pending && link && (
          <a className="btn ghost" href={link} target="_blank" rel="noreferrer noopener">
            {linkLabel}
          </a>
        )}
        <span className="spacer" />
        {pending ? (
          <>
            <button className="btn" disabled={busy} onClick={() => onStatus('closed')} title={ignoreHint}>
              忽略
            </button>
            <button className="btn" disabled={busy} onClick={() => onStatus('handled')} title={removeHint}>
              仅移出队列（不回会话）
            </button>
          </>
        ) : (
          <button className="btn" disabled={busy} onClick={() => onStatus('pending')}>
            恢复待办
          </button>
        )}
      </div>

      {pending && (
        <div className={`reply-row reply-${item.replyMode}`}>
          {link && (
            <a className={`btn ${reply ? '' : 'primary'}`} href={link} target="_blank" rel="noreferrer noopener">
              {linkLabel}
            </a>
          )}
          {reply ? (
            !replying && (
              <button className="btn primary" onClick={() => setReplying(true)} title={item.replyHint}>
                {reply.start}
              </button>
            )
          ) : (
            <span className="reply-hint" title={item.replyHint}>
              当前会话需在原聊天窗口回复：{item.replyHint}
            </span>
          )}
        </div>
      )}
      {reply && replying && (
        <ReplyBox
          item={item}
          texts={reply}
          onCancel={() => setReplying(false)}
          onReplied={() => onReplied(reply.delivered(item.session.title || item.sessionId))}
        />
      )}
    </article>
  )
}

interface ReplyBoxProps {
  item: QueueItem
  texts: ReplyTexts
  onCancel: () => void
  onReplied: () => void
}

// ReplyBox sends the user's reply to a headless session as its next turn, or through Kowalski into the thread of the
// session's managed task; the item leaves the queue only once the reply went out.
function ReplyBox({ item, texts, onCancel, onReplied }: ReplyBoxProps) {
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const inputRef = useRef<HTMLTextAreaElement>(null)

  useEffect(() => inputRef.current?.focus(), [])

  const send = async () => {
    if (!text.trim() || sending) return
    setSending(true)
    setError('')
    try {
      await api.reply(item, text)
      onReplied()
    } catch (err) {
      setError(`${texts.failed}：${(err as Error).message}`)
      setSending(false)
    }
  }

  return (
    <div className="reply-box">
      <textarea
        ref={inputRef}
        className="input"
        rows={3}
        placeholder={texts.placeholder}
        value={text}
        disabled={sending}
        onChange={(event) => setText(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
            event.preventDefault()
            send()
          }
        }}
      />
      {error && <div className="notice error">{error}</div>}
      <div className="reply-actions">
        <span className="muted small">{item.replyHint}</span>
        <span className="spacer" />
        <button className="btn ghost" onClick={onCancel} disabled={sending}>
          取消
        </button>
        <button className="btn primary" onClick={send} disabled={sending || !text.trim()}>
          {sending ? texts.sending : texts.send}
        </button>
      </div>
    </div>
  )
}
