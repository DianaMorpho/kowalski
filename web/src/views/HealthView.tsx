import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, api, type BackendStatus, type Health, type RemoteNode, type RoundStatus } from '../api'
import { formatAgo, formatDuration, formatTime, shortPath } from '../format'

const stepLabels: Record<string, string> = {
  sync: '消息拉取',
  grade: '识别处理要求',
  'update-decision-items': '事项更新',
  'send-urgent-decisions': '紧急提醒',
  'summarize-decisions': '决策摘要',
  'auto-classify': '自动归类',
  'update-notes': '信息同步',
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

export default function HealthView({ version, onBackendChanged }: { version: number; onBackendChanged?: () => void }) {
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState('')
  const [backend, setBackend] = useState<BackendStatus | null>(null)
  const [backendError, setBackendError] = useState('')
  const [switchingTo, setSwitchingTo] = useState<string | null>(null)
  const [switchNotice, setSwitchNotice] = useState('')
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const loadAll = useCallback(() => {
    api
      .health()
      .then((data) => {
        if (!mounted.current) return
        setHealth(data)
        setError('')
      })
      .catch((err: Error) => {
        if (!mounted.current) return
        setError(err.message)
      })
    api
      .backend()
      .then((data) => {
        if (!mounted.current) return
        if (data && Array.isArray(data.profiles)) {
          setBackend(data)
          setBackendError('')
        }
      })
      .catch((err: unknown) => {
        if (!mounted.current) return
        if (err instanceof ApiError && err.status === 404) {
          setBackend(null)
          setBackendError('')
          return
        }
        setBackendError(err instanceof Error ? err.message : String(err))
      })
  }, [])

  useEffect(() => {
    loadAll()
  }, [version, loadAll])

  const handleSwitch = useCallback(
    async (profileId: string) => {
      if (switchingTo) return
      const target = backend?.profiles.find((p) => p.id === profileId)
      const label = target?.label ?? profileId
      const oldPid = health?.pid
      setSwitchingTo(profileId)
      setBackendError('')
      setSwitchNotice(`正在切换到「${label}」…`)
      try {
        const result = await api.switchBackend(profileId)
        if (!mounted.current) return
        if (!result.ok) {
          setBackendError(result.message || '切换失败')
          setSwitchNotice('')
          setSwitchingTo(null)
          return
        }
        if (result.restarting) {
          setSwitchNotice(result.message || `已切换到「${label}」，等待 Kowalski 重启…`)
          await sleep(600)
          for (let attempt = 0; attempt < 25; attempt++) {
            if (!mounted.current) return
            try {
              const [nextHealth, nextBackend] = await Promise.all([api.health(), api.backend()])
              if (!mounted.current) return
              if (nextHealth.pid !== oldPid || nextBackend.active === profileId) {
                setHealth(nextHealth)
                setBackend(nextBackend)
                setSwitchNotice(`已切换到「${label}」并完成重启。`)
                setSwitchingTo(null)
                onBackendChanged?.()
                return
              }
            } catch {
              // kow run is mid-restart; keep polling briefly
            }
            await sleep(600)
          }
          if (!mounted.current) return
          setSwitchNotice(`切换命令已执行，请稍后刷新确认「${label}」状态。`)
          loadAll()
          onBackendChanged?.()
        } else {
          setSwitchNotice(result.message || `已切换到「${label}」。`)
          loadAll()
          onBackendChanged?.()
        }
      } catch (err: unknown) {
        if (!mounted.current) return
        setBackendError(err instanceof Error ? err.message : String(err))
        setSwitchNotice('')
      } finally {
        if (mounted.current) setSwitchingTo(null)
      }
    },
    [backend, health?.pid, loadAll, onBackendChanged, switchingTo],
  )

  if (error) return <div className="page"><div className="notice error">{error}</div></div>
  if (!health) return <div className="page muted pad">加载中…</div>

  const activeProfile = backend?.profiles.find((p) => p.id === backend.active)

  return (
    <div className="page">
      <div className="grid">
        <section className="card pad">
          <h2>kow run</h2>
          <dl className="facts">
            <dt>状态</dt>
            <dd>
              <span className="state state-working">运行中</span>
            </dd>
            <dt>PID</dt>
            <dd className="mono">{health.pid}</dd>
            <dt>启动于</dt>
            <dd>
              {formatTime(health.startedAt)} <span className="muted">（已运行 {formatDuration(health.uptimeSeconds)}）</span>
            </dd>
            <dt>Kowalski home</dt>
            <dd className="mono">{shortPath(health.home)}</dd>
          </dl>
        </section>
        <section className="card pad">
          <h2>botmux</h2>
          <dl className="facts">
            <dt>状态</dt>
            <dd>{health.botmux.reachable ? <span className="state state-working">可达</span> : <span className="state state-needs_you">不可达</span>}</dd>
            <dt>会话数</dt>
            <dd>{health.botmux.sessions}</dd>
            {health.botmux.unreachableBotAppIds.length > 0 && (
              <>
                <dt>无响应的 bot</dt>
                <dd className="mono">{health.botmux.unreachableBotAppIds.join(', ')}</dd>
              </>
            )}
            {health.botmux.error && (
              <>
                <dt>错误</dt>
                <dd className="error-text">{health.botmux.error}</dd>
              </>
            )}
          </dl>
        </section>
        {((health.nodes?.length ?? 0) > 0 || health.nodesError) && <NodesCard nodes={health.nodes ?? []} error={health.nodesError} />}
        <RoundCard title="快循环（决策队列）" round={health.decisionRound} empty="还没有跑完一轮" />
        <RoundCard title="慢循环（自动归类 + 信息同步）" round={health.notesRound} empty={`每 ${formatDuration(health.notesIntervalSeconds)}一轮，启动后还没跑过`} />
        <section className="card pad llm-card">
          <h2>
            LLM
            {backend && (
              <span className="badge accent" style={{ marginLeft: 8 }}>
                {activeProfile?.label ?? backend.active}
              </span>
            )}
          </h2>
          <dl className="facts">
            <dt>Provider</dt>
            <dd className="mono">{health.llm.cli}</dd>
            <dt>模型</dt>
            <dd className="mono">{health.llm.model || '（CLI 默认）'}</dd>
            {backend?.daemon && (
              <>
                <dt>Daemon</dt>
                <dd className="mono">{backend.daemon}</dd>
              </>
            )}
            {backend?.deputy && (
              <>
                <dt>Deputy Bot</dt>
                <dd className="mono">{backend.deputy}</dd>
              </>
            )}
            {health.llm.baseUrl && (
              <>
                <dt>Endpoint</dt>
                <dd className="mono">{health.llm.baseUrl}</dd>
              </>
            )}
            {health.llm.apiKeyEnv && (
              <>
                <dt>API key 变量</dt>
                <dd>
                  <span className="mono">{health.llm.apiKeyEnv}</span>{' '}
                  {health.llm.apiKeySet ? <span className="badge green">已设置</span> : <span className="badge red">未设置</span>}
                </dd>
              </>
            )}
          </dl>
          {backend && backend.profiles.length > 0 && (
            <div className="backend-switcher">
              <div className="backend-switcher-title">一键切换后端</div>
              <div className="backend-options">
                {backend.profiles.map((profile) => {
                  const isActive = profile.id === backend.active
                  const isBusy = switchingTo !== null
                  return (
                    <div key={profile.id} className={`backend-option ${isActive ? 'is-active' : ''}`}>
                      <div className="backend-option-info">
                        <div className="backend-option-label">
                          {profile.label}
                          {isActive && <span className="badge green">当前</span>}
                        </div>
                        {profile.description && <div className="muted small">{profile.description}</div>}
                      </div>
                      <button
                        className={`btn small ${isActive ? 'ghost' : 'primary'}`}
                        disabled={isActive || isBusy}
                        onClick={() => handleSwitch(profile.id)}
                      >
                        {switchingTo === profile.id ? '切换中…' : isActive ? '使用中' : '切换到此'}
                      </button>
                    </div>
                  )
                })}
              </div>
              {switchNotice && <div className="backend-notice small">{switchNotice}</div>}
              {backendError && <div className="error-text small">{backendError}</div>}
              {backend.note && <div className="muted small">{backend.note}</div>}
            </div>
          )}
          {!backend && backendError && <div className="error-text small" style={{ marginTop: 8 }}>{backendError}</div>}
        </section>
        <section className="card pad">
          <h2>方向笔记</h2>
          <dl className="facts">
            <dt>notes_dir</dt>
            <dd className="mono">{shortPath(health.notesDir)}</dd>
            <dt>obsidian_vault</dt>
            <dd className="mono">{health.obsidianVault}</dd>
            <dt>信息同步间隔</dt>
            <dd>{formatDuration(health.notesIntervalSeconds)}</dd>
          </dl>
        </section>
      </div>
    </div>
  )
}

function NodesCard({ nodes, error }: { nodes: RemoteNode[]; error?: string }) {
  return (
    <section className="card pad nodes-card">
      <h2>接入节点</h2>
      {error && <div className="error-text small">{error}</div>}
      <ul className="nodes">
        {nodes.map((node) => (
          <li key={node.nodeId} className="node">
            <div>
              <span className="mono node-name">{node.nodeId}</span>{' '}
              {node.online ? <span className="state state-working">在线</span> : <span className="state state-needs_you">离线</span>}
            </div>
            <dl className="facts">
              <dt>主机</dt>
              <dd className="mono">{node.hostname || '—'}</dd>
              <dt>最后心跳</dt>
              <dd>
                {formatTime(node.lastSeenAt)} <span className="muted">（{formatAgo(node.lastSeenAt)}）</span>
              </dd>
              <dt>会话数</dt>
              <dd>{node.sessionCount}</dd>
              <dt>Bot</dt>
              <dd>{node.botNames.length > 0 ? node.botNames.join(', ') : <span className="muted">—</span>}</dd>
              {node.botmuxVersion && (
                <>
                  <dt>botmux</dt>
                  <dd className="mono">{node.botmuxVersion}</dd>
                </>
              )}
              {node.lastError && (
                <>
                  <dt>上报错误</dt>
                  <dd className="error-text">{node.lastError}</dd>
                </>
              )}
            </dl>
          </li>
        ))}
      </ul>
    </section>
  )
}

function RoundCard({ title, round, empty }: { title: string; round: RoundStatus | null; empty: string }) {
  return (
    <section className="card pad">
      <h2>
        {title} {round && (round.failed ? <span className="badge red">有失败</span> : <span className="badge green">正常</span>)}
      </h2>
      {!round ? (
        <div className="muted">{empty}</div>
      ) : (
        <>
          <div className="muted small">
            {formatTime(round.startedAt)}（{formatAgo(round.startedAt)}）· 耗时 {(round.durationMs / 1000).toFixed(1)} 秒
          </div>
          <ul className="steps">
            {round.steps.map((step) => (
              <li key={step.step} className={step.ok ? 'ok' : step.skipped ? 'skipped' : 'failed'}>
                <span className="step-mark">{step.ok ? '✓' : step.skipped ? '–' : '✕'}</span>
                <span>{stepLabels[step.step] ?? step.step}</span>
                <span className="muted mono small">{step.step}</span>
                {step.error && <div className="error-text small">{step.error}</div>}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  )
}
