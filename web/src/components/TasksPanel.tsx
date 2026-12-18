import { useState } from 'react'
import { api, type ManagedTask } from '../api'
import { formatAgo, formatTime, taskStatusLabels } from '../format'

interface Props {
  tasks: ManagedTask[]
  onChanged: () => void
}

// TasksPanel lists the open tasks Kowalski handed to bots, each in its own thread of the work chat, with a link to the
// thread and a button that closes the bot's session and the task once the user confirms it in the row.
export default function TasksPanel({ tasks, onChanged }: Props) {
  const [confirming, setConfirming] = useState(0)
  const [closing, setClosing] = useState(0)
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')

  if (tasks.length === 0) return null

  const close = async (task: ManagedTask) => {
    setConfirming(0)
    setClosing(task.taskId)
    setError('')
    try {
      const closed = await api.closeTask(task.taskId, '在看板上回收关闭')
      setMessage(`已关闭托管任务 #${closed.taskId}${closed.sessionClosed ? '，会话已回收' : ''}${closed.closedItems > 0 ? `，关闭了 ${closed.closedItems} 个待处理事项` : ''}`)
      if (closed.error) setError(closed.error)
      onChanged()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setClosing(0)
    }
  }

  return (
    <div className="card table-scroll tasks-panel">
      <div className="tasks-title">托管任务 <span className="count">{tasks.length}</span></div>
      {message && <div className="notice">{message}</div>}
      {error && <div className="notice error">{error}</div>}
      <table className="table">
        <thead>
          <tr>
            <th>状态</th>
            <th>任务</th>
            <th>方向</th>
            <th>干活 Bot</th>
            <th>更新</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {tasks.map((task) => (
            <tr key={task.taskId}>
              <td>
                <span className={`badge task-${task.status}`}>{taskStatusLabels[task.status] ?? task.status}</span>
              </td>
              <td className="cell-title">
                <div className="ellipsis" title={task.goal}>
                  #{task.taskId} {task.title}
                </div>
                <div className="mono muted small">{task.sessionId || '会话还没出现'}</div>
              </td>
              <td>{task.direction || '—'}</td>
              <td>{task.workerBot.name}</td>
              <td className="small" title={formatTime(task.updatedAt)}>
                {formatAgo(task.updatedAt)}
              </td>
              <td className="row-actions">
                {task.threadLink && (
                  <a className="btn small ghost" href={task.threadLink} target="_blank" rel="noreferrer noopener">
                    打开话题 ↗
                  </a>
                )}
                {confirming === task.taskId ? (
                  <>
                    <button
                      className="btn small danger"
                      title={`关掉 ${task.workerBot.name} 在话题里的会话，并关闭它待处理的决策项`}
                      onClick={() => close(task)}
                    >
                      确认回收
                    </button>
                    <button className="btn small ghost" onClick={() => setConfirming(0)}>
                      取消
                    </button>
                  </>
                ) : (
                  <button className="btn small ghost" disabled={closing === task.taskId} onClick={() => setConfirming(task.taskId)}>
                    回收关闭
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
