import { useCallback, useEffect, useState } from 'react'
import { api, ApiError, type Direction, type ManagedTask, type NoteComment, type Notes, type NotesUpdate } from '../api'
import AnnotatedMarkdown, { type Activation, type AnchorKind, type Draft } from '../components/AnnotatedMarkdown'
import CommentsPanel from '../components/CommentsPanel'
import DiffView from '../components/DiffView'
import type { MessageRef } from '../components/Markdown'
import type { DrawerTarget } from '../components/MessageDrawer'
import StartSessionDialog from '../components/StartSessionDialog'
import { formatAgo, formatTime, shortPath, taskStatusLabels } from '../format'
import { navigate } from '../router'

interface Props {
  direction?: string
  version: number
  // tasksVersion changes when a task Kowalski handed to a bot changed, which reloads only the direction's tasks.
  tasksVersion?: number
  onOpenMessages: (target: DrawerTarget) => void
}

type Mode = 'notes' | 'history'

const noComments: NoteComment[] = []

function sameKinds(a: Map<number, AnchorKind>, b: Map<number, AnchorKind>): boolean {
  return a.size === b.size && [...a].every(([id, kind]) => b.get(id) === kind)
}

export default function NotesView({ direction, version, tasksVersion = 0, onOpenMessages }: Props) {
  const [directions, setDirections] = useState<Direction[] | null>(null)
  const [error, setError] = useState('')
  const [adding, setAdding] = useState(false)

  const loadDirections = useCallback(() => {
    api
      .directions()
      .then((list) => {
        setDirections(list)
        setError('')
      })
      .catch((err: Error) => setError(err.message))
  }, [])

  useEffect(loadDirections, [loadDirections, version])

  useEffect(() => {
    if (!direction && directions && directions.length > 0) {
      window.history.replaceState(null, '', `/notes/${encodeURIComponent(directions[0].name)}`)
      window.dispatchEvent(new PopStateEvent('popstate'))
    }
  }, [direction, directions])

  return (
    <div className="split">
      <aside className="sidebar">
        <div className="side-head">
          <div className="side-title">方向</div>
          <button className="btn small" onClick={() => setAdding(!adding)}>
            {adding ? '取消' : '+ 新建'}
          </button>
        </div>
        {adding && (
          <DirectionForm
            submitLabel="创建"
            onSubmit={async (name, description) => {
              await api.addDirection(name, description)
              setAdding(false)
              loadDirections()
              navigate({ view: 'notes', direction: name })
            }}
          />
        )}
        {error && <div className="notice error">{error}</div>}
        <nav className="side-list tall">
          {directions?.map((item) => (
            <button
              key={item.name}
              className={item.name === direction ? 'active' : ''}
              onClick={() => navigate({ view: 'notes', direction: item.name })}
            >
              <span className="side-item">
                <span className="ellipsis">{item.name}</span>
                {item.description && <span className="muted small ellipsis">{item.description}</span>}
              </span>
              <span className="count" title="会话数">
                {item.sessionIds.length}
              </span>
            </button>
          ))}
          {directions?.length === 0 && <div className="muted pad small">还没有方向，点「+ 新建」创建一个。</div>}
        </nav>
      </aside>
      <section className="main notes-main">
        {direction ? (
          <DirectionNotes
            key={direction}
            name={direction}
            info={directions?.find((item) => item.name === direction)}
            version={version}
            tasksVersion={tasksVersion}
            onChanged={loadDirections}
            onOpenMessages={onOpenMessages}
          />
        ) : (
          <div className="empty">
            <div className="empty-title">选择一个方向</div>
          </div>
        )}
      </section>
    </div>
  )
}

function syncErrorText(err: unknown): string {
  if (err instanceof ApiError && err.status === 409) {
    return '这篇笔记正在同步中（另一轮还没结束），新批注会在下一次同步时处理'
  }
  return `同步失败：${err instanceof Error ? err.message : String(err)}`
}

function syncResultText(update: NotesUpdate): string {
  if (!update.written) return '没有新消息，也没有待处理的批注，笔记不变'
  const replied = update.repliedComments > 0 ? `，回复了 ${update.repliedComments} 条批注` : ''
  if (update.items === 0) return `没有新消息，已处理批注${replied}`
  return `已合入 ${update.items} 条新消息${replied}`
}

function DirectionForm({
  initialName = '',
  initialDescription = '',
  submitLabel,
  onSubmit,
}: {
  initialName?: string
  initialDescription?: string
  submitLabel: string
  onSubmit: (name: string, description: string) => Promise<void>
}) {
  const [name, setName] = useState(initialName)
  const [description, setDescription] = useState(initialDescription)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  return (
    <form
      className="form"
      onSubmit={async (event) => {
        event.preventDefault()
        setSaving(true)
        try {
          await onSubmit(name.trim(), description)
        } catch (err) {
          setError((err as Error).message)
        } finally {
          setSaving(false)
        }
      }}
    >
      <input className="input" placeholder="方向名" value={name} onChange={(event) => setName(event.target.value)} autoFocus />
      <textarea className="input" rows={3} placeholder="描述：这个方向在做什么" value={description} onChange={(event) => setDescription(event.target.value)} />
      {error && <div className="notice error">{error}</div>}
      <button className="btn primary" type="submit" disabled={saving || !name.trim()}>
        {submitLabel}
      </button>
    </form>
  )
}

// DirectionTasks lists the open tasks Kowalski handed to bots in this direction, each with a link to its thread.
function DirectionTasks({ direction, version, tasksVersion }: { direction: string; version: number; tasksVersion: number }) {
  const [tasks, setTasks] = useState<ManagedTask[]>([])

  useEffect(() => {
    let cancelled = false
    // A kow without tasks answers 404; the notes show as before.
    api.tasks('', direction).then(
      (list) => !cancelled && setTasks(list),
      () => !cancelled && setTasks([]),
    )
    return () => {
      cancelled = true
    }
  }, [direction, version, tasksVersion])

  if (tasks.length === 0) return null

  return (
    <div className="card notes-tasks">
      <div className="notes-tasks-title">
        托管任务 <span className="count">{tasks.length}</span>
      </div>
      {tasks.map((task) => (
        <div key={task.taskId} className="notes-task">
          <span className={`badge task-${task.status}`}>{taskStatusLabels[task.status] ?? task.status}</span>
          <span className="ellipsis" title={task.goal}>
            #{task.taskId} {task.title}
          </span>
          <span className="muted small">{task.workerBot.name}</span>
          {task.threadLink && (
            <a className="btn small ghost" href={task.threadLink} target="_blank" rel="noreferrer noopener">
              打开话题 ↗
            </a>
          )}
        </div>
      ))}
    </div>
  )
}

interface DirectionNotesProps {
  name: string
  info?: Direction
  version: number
  tasksVersion: number
  onChanged: () => void
  onOpenMessages: (target: DrawerTarget) => void
}

function DirectionNotes({ name, info, version, tasksVersion, onChanged, onOpenMessages }: DirectionNotesProps) {
  const [notes, setNotes] = useState<Notes | null>(null)
  const [error, setError] = useState('')
  const [mode, setMode] = useState<Mode>('notes')
  const [showComments, setShowComments] = useState(true)
  const [editing, setEditing] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [syncResult, setSyncResult] = useState('')
  const [commit, setCommit] = useState('')
  const [diff, setDiff] = useState('')
  const [starting, setStarting] = useState(false)
  const [started, setStarted] = useState('')
  const [draft, setDraft] = useState<Draft | null>(null)
  const [active, setActive] = useState<Activation | null>(null)
  const [anchorKinds, setAnchorKinds] = useState<Map<number, AnchorKind>>(() => new Map())

  const load = useCallback(() => {
    api
      .notes(name)
      .then((data) => {
        setNotes(data)
        setError('')
      })
      .catch((err: Error) => setError(err.message))
  }, [name])

  useEffect(load, [load, version])

  useEffect(() => {
    if (!commit) return
    setDiff('')
    api
      .notesDiff(name, commit)
      .then((data) => setDiff(data.diff))
      .catch((err: Error) => setDiff(`读取失败：${err.message}`))
  }, [name, commit])

  const sync = async () => {
    setSyncing(true)
    setSyncResult('')
    try {
      const update = await api.syncNotes(name)
      setSyncResult(syncResultText(update))
      load()
    } catch (err) {
      setSyncResult(syncErrorText(err))
    } finally {
      setSyncing(false)
    }
  }

  const openRef = useCallback(
    (ref: MessageRef) => onOpenMessages({ sessionId: ref.sessionId, messageId: ref.messageId }),
    [onOpenMessages],
  )
  const onAnchors = useCallback((kinds: Map<number, AnchorKind>) => setAnchorKinds((current) => (sameKinds(current, kinds) ? current : kinds)), [])
  const openComments = notes?.openComments ?? noComments

  // clicking anywhere but a highlight, a comment or the 💬 批注 button lets go of the picked comment
  useEffect(() => {
    if (!active) return
    const onMouseDown = (event: MouseEvent) => {
      if ((event.target as Element | null)?.closest?.('mark.comment-highlight, .comment, .selection-popover')) return
      setActive(null)
    }
    document.addEventListener('mousedown', onMouseDown)
    return () => document.removeEventListener('mousedown', onMouseDown)
  }, [active])

  return (
    <div className="notes-layout">
      <div className="notes-content">
        <header className="notes-header">
          <div className="notes-heading">
            <h1>{name}</h1>
            {info?.description && <p className="muted">{info.description}</p>}
            <div className="meta-row muted small">
              {notes?.updatedAt && <span title={formatTime(notes.updatedAt)}>更新于 {formatAgo(notes.updatedAt)}</span>}
              {notes?.coveredUntil && <span>覆盖到 {formatTime(notes.coveredUntil)}</span>}
              {info && <span>{info.sessionIds.length} 个会话</span>}
              {notes?.path && (
                <span className="mono ellipsis" title={notes.path}>
                  {shortPath(notes.path)}
                </span>
              )}
            </div>
          </div>
          <div className="notes-actions">
            <button className="btn primary" onClick={() => setStarting(true)} title="起一个本地 headless AI 会话，自动归属这个方向">
              + 拉起新会话
            </button>
            {notes?.obsidianUrl && (
              <a className="btn" href={notes.obsidianUrl}>
                Open in Obsidian
              </a>
            )}
            <button className="btn" onClick={sync} disabled={syncing}>
              {syncing ? '同步中…' : '立即同步'}
            </button>
            <div className="segmented">
              <button className={mode === 'notes' ? 'active' : ''} onClick={() => setMode('notes')}>
                笔记
              </button>
              <button className={mode === 'history' ? 'active' : ''} onClick={() => setMode('history')}>
                历史 & Diff
              </button>
            </div>
            <button className={`btn ${showComments ? 'active' : ''}`} onClick={() => setShowComments(!showComments)}>
              批注 {notes?.openComments.length ? <span className="count">{notes.openComments.length}</span> : null}
            </button>
            <button className="btn ghost" onClick={() => setEditing(!editing)}>
              {editing ? '取消编辑' : '编辑方向'}
            </button>
          </div>
        </header>
        <DirectionTasks direction={name} version={version} tasksVersion={tasksVersion} />
        {editing && (
          <div className="card pad">
            <DirectionForm
              initialName={name}
              initialDescription={info?.description ?? ''}
              submitLabel="保存"
              onSubmit={async (newName, description) => {
                await api.changeDirection(name, { name: newName, description })
                setEditing(false)
                onChanged()
                if (newName !== name) navigate({ view: 'notes', direction: newName })
              }}
            />
          </div>
        )}
        {syncResult && <div className="notice">{syncResult}</div>}
        {started && <div className="notice success">{started}</div>}
        {starting && (
          <StartSessionDialog
            direction={name}
            onClose={() => setStarting(false)}
            onStarted={(session) => {
              setStarting(false)
              setStarted(`已拉起会话「${session.title}」（${session.sessionId}），已归属到这个方向；它的回复会在下一轮同步后进入决策队列和笔记。`)
              onChanged()
            }}
          />
        )}
        {error && <div className="notice error">{error}</div>}
        {notes?.extraFrontmatter && (
          <pre className="frontmatter" title="你加在 frontmatter 里的属性">
            {notes.extraFrontmatter}
          </pre>
        )}
        {mode === 'notes' && notes && (
          <div className="card notes-body">
            {notes.written ? (
              <AnnotatedMarkdown
                markdown={notes.markdown}
                comments={openComments}
                draft={draft}
                active={active}
                onMessageRef={openRef}
                onQuote={(quoted) => {
                  setDraft(quoted)
                  setActive(null)
                  setShowComments(true)
                }}
                onActivate={(activation) => {
                  setActive(activation)
                  setShowComments(true)
                }}
                onAnchors={onAnchors}
              />
            ) : (
              <div className="empty">
                <div className="empty-title">Kowalski 还没写这篇笔记</div>
                <div className="muted">方向里的会话有新消息后，下一轮笔记会写出来；也可以点「立即同步」。</div>
              </div>
            )}
          </div>
        )}
        {mode === 'history' && notes && (
          <div className="history">
            {notes.historyError && <div className="notice warn">读不到 git 历史：{notes.historyError}</div>}
            <div className="commits card">
              {notes.history.length === 0 && <div className="muted pad">还没有提交。</div>}
              {notes.history.map((item) => (
                <button key={item.hash} className={`commit ${commit === item.hash ? 'active' : ''}`} onClick={() => setCommit(item.hash)}>
                  <span className="mono">{item.hash.slice(0, 8)}</span>
                  <span className="ellipsis">{item.subject}</span>
                  <span className={`badge ${item.byKowalski ? 'accent' : 'gray'}`}>{item.byKowalski ? 'Kowalski' : item.author || '手动'}</span>
                  <span className="muted small">{formatTime(item.at)}</span>
                </button>
              ))}
            </div>
            {commit && (diff ? <DiffView diff={diff} /> : <div className="muted pad">加载 diff…</div>)}
          </div>
        )}
      </div>
      {showComments && (
        <CommentsPanel
          direction={name}
          version={version}
          openComments={openComments}
          anchorKinds={anchorKinds}
          draft={draft}
          active={active}
          syncing={syncing}
          onDraftDone={() => setDraft(null)}
          onChanged={load}
          onSync={sync}
          onActivate={setActive}
          onMessageRef={openRef}
        />
      )}
    </div>
  )
}
