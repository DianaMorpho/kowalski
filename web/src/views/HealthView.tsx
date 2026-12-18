import { useEffect, useState } from 'react'
import { api, type Health, type RemoteNode, type RoundStatus } from '../api'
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

export default function HealthView({ version }: { version: number }) {
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    api
      .health()
      .then((data) => {
        setHealth(data)
        setError('')
      })
      .catch((err: Error) => setError(err.message))
  }, [version])

  if (error) return <div className="page"><div className="notice error">{error}</div></div>
  if (!health) return <div className="page muted pad">加载中…</div>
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
        <section className="card pad">
          <h2>LLM</h2>
          <dl className="facts">
            <dt>Provider</dt>
            <dd className="mono">{health.llm.cli}</dd>
            <dt>模型</dt>
            <dd className="mono">{health.llm.model || '（CLI 默认）'}</dd>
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
          <div className="mono small muted summary-line">{round.summary}</div>
        </>
      )}
    </section>
  )
}
