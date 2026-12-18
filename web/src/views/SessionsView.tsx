import { useEffect, useMemo, useState } from 'react'
import { api, type Direction, type ManagedTask, type Session, type SessionBoard, type SessionState } from '../api'
import type { DrawerTarget } from '../components/MessageDrawer'
import TasksPanel from '../components/TasksPanel'
import { formatAgo, formatTime, shortPath, stateLabels } from '../format'

interface Props {
  version: number
  onOpenMessages: (target: DrawerTarget) => void
}

const stateOrder: SessionState[] = ['needs_you', 'working', 'idle', 'unknown', 'closed']
const unassigned = ''
const agentSubSessionHint = '其他 Agent 在后台用 botmux 拉起的 headless 会话，跟你没有直接关系：Kowalski 不同步它的消息，也不放进决策队列'

export default function SessionsView({ version, onOpenMessages }: Props) {
  const [board, setBoard] = useState<SessionBoard | null>(null)
  const [directions, setDirections] = useState<Direction[]>([])
  const [error, setError] = useState('')
  const [search, setSearch] = useState('')
  const [state, setState] = useState<SessionState | 'all'>('all')
  const [hideClosed, setHideClosed] = useState(true)
  const [reload, setReload] = useState(0)
  const [moving, setMoving] = useState('')
  const [tasks, setTasks] = useState<ManagedTask[]>([])

  useEffect(() => {
    Promise.all([api.sessions(), api.directions()])
      .then(([sessions, list]) => {
        setBoard(sessions)
        setDirections(list)
        setError('')
      })
      .catch((err: Error) => setError(err.message))
    // A kow without tasks answers 404; the sessions show as before.
    api.tasks().then(setTasks, () => setTasks([]))
  }, [version, reload])

  const taskMap = useMemo(() => new Map(tasks.filter((task) => task.sessionId).map((task) => [task.sessionId!, task])), [tasks])

  const counts = useMemo(() => {
    const map: Record<string, number> = {}
    for (const session of board?.sessions ?? []) map[session.state] = (map[session.state] ?? 0) + 1
    return map
  }, [board])

  const shown = useMemo(() => {
    const text = search.trim().toLowerCase()
    return (board?.sessions ?? []).filter((session) => {
      if (state !== 'all' && session.state !== state) return false
      if (state === 'all' && hideClosed && session.state === 'closed') return false
      if (!text) return true
      return [session.title, session.id, session.workingDirectory, session.direction, session.cli]
        .filter(Boolean)
        .some((field) => field!.toLowerCase().includes(text))
    })
  }, [board, search, state, hideClosed])

  const move = async (session: Session, to: string) => {
    setMoving(session.id)
    try {
      if (to === unassigned) {
        await api.unassign(session.direction, [session.id])
      } else {
        await api.assign(to, [session.id])
      }
      setReload((n) => n + 1)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setMoving('')
    }
  }

  return (
    <div className="page">
      <div className="toolbar">
        <input className="input narrow" placeholder="搜索标题、目录、方向…" value={search} onChange={(event) => setSearch(event.target.value)} />
        <div className="chips">
          <button className={`chip ${state === 'all' ? 'active' : ''}`} onClick={() => setState('all')}>
            全部 <span className="count">{board?.sessions.length ?? 0}</span>
          </button>
          {stateOrder.map((value) => (
            <button key={value} className={`chip state-chip state-${value} ${state === value ? 'active' : ''}`} onClick={() => setState(state === value ? 'all' : value)}>
              <span className={`dot state-${value}`} />
              {stateLabels[value]} <span className="count">{counts[value] ?? 0}</span>
            </button>
          ))}
        </div>
        <label className="check">
          <input type="checkbox" checked={hideClosed} onChange={(event) => setHideClosed(event.target.checked)} disabled={state !== 'all'} />
          隐藏已关闭
        </label>
      </div>
      {board?.sessionsError && <div className="notice warn">botmux 暂时读不到会话，下面是 Kowalski 已知的会话，状态未知：{board.sessionsError}</div>}
      {board && board.unreachableBotAppIds.length > 0 && <div className="notice warn">这些 bot 的 botmux 没有响应：{board.unreachableBotAppIds.join('、')}</div>}
      {error && <div className="notice error">{error}</div>}
      <TasksPanel tasks={tasks} onChanged={() => setReload((n) => n + 1)} />
      <div className="card table-scroll">
        <table className="table">
          <thead>
            <tr>
              <th>状态</th>
              <th>会话</th>
              <th>CLI</th>
              <th>工作目录</th>
              <th>最近活跃</th>
              <th>方向</th>
              <th className="num">待处理</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {shown.map((session) => (
              <tr key={session.id}>
                <td>
                  <span className={`state state-${session.state}`}>{stateLabels[session.state]}</span>
                </td>
                <td className="cell-title">
                  <div className="ellipsis" title={session.title}>
                    {session.nodeId && (
                      <span className="badge node-badge" title={`跑在接入节点 ${session.nodeId} 上，由那台机器的 kow node 上报`}>
                        {session.nodeId}
                      </span>
                    )}
                    {session.agentSubSession && (
                      <span className="badge" title={agentSubSessionHint}>
                        Agent 子会话
                      </span>
                    )}
                    {taskMap.has(session.id) && (
                      <span className="badge accent" title={`Kowalski 托管任务：${taskMap.get(session.id)!.title}`}>
                        托管 #{taskMap.get(session.id)!.taskId}
                      </span>
                    )}{' '}
                    {session.title || '（无标题）'}
                  </div>
                  <div className="mono muted small">{session.id}</div>
                </td>
                <td className="mono small">{session.cli || '—'}</td>
                <td className="mono small muted ellipsis cell-dir" title={session.workingDirectory}>
                  {shortPath(session.workingDirectory) || '—'}
                </td>
                <td className="small" title={formatTime(session.lastActivityAt)}>
                  {formatAgo(session.lastActivityAt)}
                </td>
                <td>
                  <select className="select" value={session.direction} disabled={moving === session.id} onChange={(event) => move(session, event.target.value)}>
                    <option value={unassigned}>未归类</option>
                    {directions.map((direction) => (
                      <option key={direction.name} value={direction.name}>
                        {direction.name}
                      </option>
                    ))}
                  </select>
                </td>
                <td className="num">
                  {session.pendingItems > 0 ? <span className={`badge ${session.urgentItems > 0 ? 'red' : 'accent'}`}>{session.pendingItems}</span> : <span className="muted">0</span>}
                </td>
                <td className="row-actions">
                  <button className="btn small ghost" onClick={() => onOpenMessages({ sessionId: session.id, title: session.title })}>
                    消息
                  </button>
                  {session.link && (
                    <a className="btn small ghost" href={session.link} target="_blank" rel="noreferrer noopener">
                      打开 ↗
                    </a>
                  )}
                </td>
              </tr>
            ))}
            {board && shown.length === 0 && (
              <tr>
                <td colSpan={8} className="muted pad">
                  没有符合条件的会话
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  )
}
