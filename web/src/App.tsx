import { useCallback, useEffect, useRef, useState } from 'react'
import { api, setUnauthorizedHandler, type BackendStatus, type QueueItem } from './api'
import MessageDrawer, { type DrawerTarget } from './components/MessageDrawer'
import { notifyLabels, showUrgentNotification, useDesktopNotify } from './desktopNotify'
import { useEventStream, type DashboardEvent, type StreamState } from './events'
import { navigate, useRoute, type Route } from './router'
import { useTheme } from './theme'
import HealthView from './views/HealthView'
import NotesView from './views/NotesView'
import QueueView from './views/QueueView'
import SessionsView from './views/SessionsView'
import UsageView from './views/UsageView'
import WorklogView from './views/WorklogView'

interface Versions {
  queue: number
  notes: number
  sessions: number
  health: number
  tasks: number
  usage: number
  worklog: number
}

const tabs: { view: Route['view']; label: string }[] = [
  { view: 'queue', label: '决策队列' },
  { view: 'notes', label: '方向笔记' },
  { view: 'sessions', label: '托管会话' },
  { view: 'usage', label: '用量与成本' },
  { view: 'worklog', label: '工时与效能' },
  { view: 'health', label: '系统健康' },
]

const streamLabels: Record<StreamState, string> = {
  open: '实时已连接',
  connecting: '连接中…',
  offline: '实时已断开',
}

// notifyUrgent shows a desktop notification with the newest urgent item; clicking it opens the decision queue.
function notifyUrgent(count: number) {
  api
    .queue({ status: 'pending' })
    .then((queue) => {
      const urgent = queue.items.filter((item) => item.urgent)
      if (urgent.length === 0) return
      showUrgentNotification(Math.max(count, urgent.length), urgent[0].headline, () => navigate({ view: 'queue' }))
    })
    .catch(() => {})
}

export default function App() {
  const route = useRoute()
  const [theme, toggleTheme] = useTheme()
  const [notifyState, toggleNotify] = useDesktopNotify()
  const notifyOn = useRef(false)
  notifyOn.current = notifyState === 'on'
  const [loggedOut, setLoggedOut] = useState(false)
  const [versions, setVersions] = useState<Versions>({ queue: 0, notes: 0, sessions: 0, health: 0, tasks: 0, usage: 0, worklog: 0 })
  const [pending, setPending] = useState(0)
  const [urgent, setUrgent] = useState<QueueItem[]>([])
  const [drawer, setDrawer] = useState<DrawerTarget | null>(null)
  const [bannerHidden, setBannerHidden] = useState(false)
  const [backend, setBackend] = useState<BackendStatus | null>(null)

  useEffect(() => setUnauthorizedHandler(() => setLoggedOut(true)), [])

  const bump = useCallback((...keys: (keyof Versions)[]) => {
    setVersions((current) => {
      const next = { ...current }
      for (const key of keys) next[key]++
      return next
    })
  }, [])

  const onEvent = useCallback(
    (event: DashboardEvent) => {
      switch (event.type) {
        case 'queue.updated':
          bump('queue', 'sessions')
          break
        case 'round.finished':
          bump('queue', 'sessions', 'health', 'usage', 'worklog')
          break
        case 'direction.updated':
          bump('queue', 'notes', 'sessions')
          break
        case 'notes.updated':
          bump('notes')
          break
        case 'tasks.updated':
          bump('tasks', 'sessions')
          break
        case 'urgent.raised':
          setBannerHidden(false)
          bump('queue')
          if (notifyOn.current) notifyUrgent(event.count ?? 0)
          break
      }
    },
    [bump],
  )

  const onClosed = useCallback(() => {
    api.health().catch(() => {})
  }, [])

  const stream = useEventStream(onEvent, onClosed)

  useEffect(() => {
    api
      .queue({ status: 'pending' })
      .then((queue) => {
        setPending(queue.items.length)
        setUrgent(queue.items.filter((item) => item.urgent))
      })
      .catch(() => {})
  }, [versions.queue])

  const refreshBackend = useCallback(() => {
    api
      .backend()
      .then((data) => {
        if (data && Array.isArray(data.profiles)) setBackend(data)
      })
      .catch(() => {})
  }, [])

  useEffect(() => {
    refreshBackend()
  }, [versions.health, refreshBackend])

  const openMessages = useCallback((target: DrawerTarget) => setDrawer(target), [])
  const closeDrawer = useCallback(() => setDrawer(null), [])

  if (loggedOut) {
    return (
      <div className="login">
        <div className="card pad login-card">
          <div className="brand big">
            <span className="logo">K</span> Kowalski
          </div>
          <h2>需要登录</h2>
          <p>在终端运行下面的命令，打开它打印的链接：</p>
          <pre className="code-block">kow dashboard current --open</pre>
          <p className="muted small">链接里的 token 存在 Kowalski home 的 .dashboard-token；运行 kow dashboard rotate 会让所有已登录的浏览器退出。</p>
        </div>
      </div>
    )
  }

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <span className="logo">K</span> Kowalski
        </div>
        <nav className="tabs">
          {tabs.map((tab) => (
            <button key={tab.view} className={route.view === tab.view ? 'active' : ''} onClick={() => navigate({ view: tab.view } as Route)}>
              {tab.label}
              {tab.view === 'queue' && pending > 0 && <span className="count">{pending}</span>}
            </button>
          ))}
        </nav>
        <span className="spacer" />
        {backend && (
          <button
            className="btn ghost small backend-pill"
            onClick={() => navigate({ view: 'health' })}
            title="点击前往系统健康切换 LLM 后端"
          >
            LLM: {backend.profiles.find((p) => p.id === backend.active)?.label ?? backend.active}
          </button>
        )}
        <span className={`stream stream-${stream}`} title="Server-Sent Events">
          <span className="dot" />
          {streamLabels[stream]}
        </span>
        <button
          className={`btn ghost notify-toggle notify-${notifyState}`}
          onClick={toggleNotify}
          disabled={notifyState === 'unsupported'}
          title={notifyLabels[notifyState].title}
          aria-pressed={notifyState === 'on'}
        >
          {notifyLabels[notifyState].icon}
          <span className="small">桌面通知{notifyState === 'on' ? '开' : '关'}</span>
        </button>
        <button className="btn ghost icon" onClick={toggleTheme} title={theme === 'dark' ? '切换到浅色' : '切换到深色'}>
          {theme === 'dark' ? '☀' : '☾'}
        </button>
      </header>
      {urgent.length > 0 && !bannerHidden && (
        <div className="urgent-banner">
          <span className="urgent-mark">!</span>
          <span>
            {urgent.length} 件紧急事项待处理：<strong>{urgent[0].headline}</strong>
            {urgent.length > 1 && <span> 等</span>}
          </span>
          <span className="spacer" />
          <button className="btn small" onClick={() => navigate({ view: 'queue' })}>
            去处理
          </button>
          <button className="btn small ghost" onClick={() => setBannerHidden(true)}>
            稍后
          </button>
        </div>
      )}
      <main className="content">
        {route.view === 'queue' && <QueueView version={versions.queue} onOpenMessages={openMessages} onChanged={() => bump('queue', 'sessions')} />}
        {route.view === 'notes' && <NotesView direction={route.direction} version={versions.notes} tasksVersion={versions.tasks} onOpenMessages={openMessages} />}
        {route.view === 'sessions' && <SessionsView version={versions.sessions} onOpenMessages={openMessages} />}
        {route.view === 'usage' && <UsageView version={versions.usage} onOpenMessages={openMessages} />}
        {route.view === 'worklog' && <WorklogView version={versions.worklog} onOpenMessages={openMessages} />}
        {route.view === 'health' && <HealthView version={versions.health} onBackendChanged={refreshBackend} />}
      </main>
      <MessageDrawer target={drawer} onClose={closeDrawer} />
    </div>
  )
}
