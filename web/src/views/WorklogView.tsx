import { Fragment, useCallback, useEffect, useState, type ReactNode } from 'react'
import {
  api,
  type DirectionWorklog,
  type EffortSource,
  type MissionImpact,
  type SessionWorklog,
  type Worklog,
  type WorklogSyncResult,
  type WorklogWindow,
} from '../api'
import type { DrawerTarget } from '../components/MessageDrawer'
import { formatDelay, formatEffort, formatHours, formatLeverage, formatPercent, formatTokens, formatUSD, taskStatusLabels } from '../format'
import DailyWorklogChart from './DailyWorklogChart'

interface Props {
  version: number
  onOpenMessages: (target: DrawerTarget) => void
}

const windows: { value: WorklogWindow; label: string }[] = [
  { value: 'today', label: '今日' },
  { value: '7d', label: '7 天' },
  { value: 'month', label: '本月' },
  { value: 'all', label: '全部' },
]

const sourceBadges: Record<EffortSource, { label: string; className: string; hint: string }> = {
  estimated: { label: '估算', className: '', hint: '按消息间隔估算' },
  external: { label: '精确', className: 'green', hint: '外部工时源记录的精确工时' },
  mixed: { label: '部分精确', className: 'accent', hint: '部分日期有外部精确工时，其余按消息估算' },
}

export default function WorklogView({ version, onOpenMessages }: Props) {
  const [selected, setSelected] = useState<WorklogWindow>('today')
  const [worklog, setWorklog] = useState<Worklog | null>(null)
  const [error, setError] = useState('')
  const [reloads, setReloads] = useState(0)
  const [syncing, setSyncing] = useState(false)

  useEffect(() => {
    let current = true
    api
      .worklog({ window: selected })
      .then((data) => {
        if (!current) return
        setWorklog(data)
        setError('')
      })
      .catch((err: Error) => current && setError(err.message))
    return () => {
      current = false
    }
  }, [selected, version, reloads])

  const reload = useCallback(() => setReloads((count) => count + 1), [])

  return (
    <div className="page usage worklog">
      <div className="toolbar">
        <div className="segmented" role="tablist" aria-label="时间窗口">
          {windows.map((item) => (
            <button key={item.value} role="tab" aria-selected={selected === item.value} className={selected === item.value ? 'active' : ''} onClick={() => setSelected(item.value)}>
              {item.label}
            </button>
          ))}
        </div>
        {worklog?.externalSourceConfigured && (
          <span className="badge green" title="配置了 worklog_source_cmd：有外部记录的会话按精确工时计，其余按消息估算">
            已接入外部精确工时
          </span>
        )}
        <span className="spacer" />
        {worklog && <span className="muted small">{rangeText(worklog)}</span>}
        {worklog?.syncConfigured && (
          <button className="btn small" onClick={() => setSyncing(true)}>
            同步到外部看板
          </button>
        )}
      </div>
      {error && <div className="notice error">{error}</div>}
      {!worklog && !error && <div className="muted pad">加载中…</div>}
      {worklog && <WorklogReport worklog={worklog} onOpenMessages={onOpenMessages} onChanged={reload} />}
      <ScopeNote />
      {syncing && <SyncDialog window={selected} onClose={() => setSyncing(false)} />}
    </div>
  )
}

function rangeText(worklog: Worklog): string {
  if (!worklog.from) return `截至 ${worklog.to}`
  return worklog.from === worklog.to ? worklog.to : `${worklog.from} 至 ${worklog.to}`
}

function WorklogReport({ worklog, onOpenMessages, onChanged }: { worklog: Worklog; onOpenMessages: (target: DrawerTarget) => void; onChanged: () => void }) {
  const totals = worklog.totals
  const daily = worklog.daily ?? []
  const directions = worklog.byDirection ?? []
  const warnings = worklog.warnings ?? []
  const empty = totals.totalDurationMs === 0 && directions.length === 0
  return (
    <>
      {warnings.length > 0 && (
        <div className="notice warn small worklog-warnings">
          {warnings.map((warning) => (
            <div key={warning}>{warning}</div>
          ))}
        </div>
      )}
      {worklog.impact && <ImpactCards impact={worklog.impact} totalTokens={totals.totalTokens} />}
      {empty ? (
        <div className="card empty">
          <div className="empty-title">这段时间还没有记录到工时</div>
          <div className="muted">kow run 每轮同步会话消息；会话有往来后，这里按天统计你投入和 AI 执行的时长。</div>
        </div>
      ) : (
        <>
          <DailyWorklogChart days={daily} />
          <DirectionTable directions={directions} onOpenMessages={onOpenMessages} onChanged={onChanged} />
        </>
      )}
    </>
  )
}

function ImpactCards({ impact, totalTokens }: { impact: MissionImpact; totalTokens: number }) {
  const { leverage, noiseFilter, deputy, decision, memoryAndCache: memory } = impact
  return (
    <>
      <h2 className="section-title">产品使命收益</h2>
      <div className="kpis worklog-kpis">
        <Kpi label="人机杠杆比" value={leverage.userDurationMs > 0 ? formatLeverage(leverage.ratio) : '—'}>
          你投入 {formatHours(leverage.userDurationMs)} · AI 跑了 {formatHours(leverage.agentDurationMs)} · 并行 {leverage.activeDirections} 方向 / {leverage.activeSessions} 会话
        </Kpi>
        <Kpi label="信道降噪率" value={noiseFilter.totalGraded > 0 ? formatPercent(noiseFilter.filterRate) : '—'}>
          过滤 {noiseFilter.filteredInfo} / {noiseFilter.totalGraded} 条 AI 消息不入队列
        </Kpi>
        <Kpi label="副手前置拦截" value={`${deputy.totalInterceptions} 次`}>
          代答 {deputy.autoAnswered} · 打回 {deputy.pushedBack} · 静默完结 {deputy.completedQuietly}
          {deputy.historicalFallbackUsed && (
            <span className="badge" title="开始记录分诊之前的代答和打回，按 Kowalski 发出的消息标记补算">
              含历史推算
            </span>
          )}
        </Kpi>
        <Kpi
          label="决策提速与免打扰"
          value={decision.medianReplyDelayMs > 0 || (decision.answered ?? 0) > 0 ? formatDelay(decision.medianReplyDelayMs) : '—'}
          aside={`免打扰 ${decision.totalItems > 0 ? formatPercent(decision.quietDmRate) : '—'}`}
        >
          长离开中位 {decision.awayOver30mAnswered > 0 ? formatDelay(decision.awayOver30mMedianDelayMs) : '—'} · 摘要覆盖 {decision.summarizedItems} 条
        </Kpi>
        <Kpi
          label="记忆与缓存复用"
          value={totalTokens > 0 ? formatPercent(memory.promptCacheHitRate) : '—'}
          aside={`复用 ${memory.totalRoutes > 0 ? formatPercent(memory.routeReuseRate) : '—'}`}
        >
          笔记更新 {memory.notesUpdates} 次 · 批注吸收 {memory.resolvedComments} 条
        </Kpi>
      </div>
    </>
  )
}

function Kpi({ label, value, aside, children }: { label: string; value: string; aside?: string; children?: ReactNode }) {
  return (
    <section className="card kpi">
      <div className="kpi-label">{label}</div>
      <div className="kpi-value">
        {value}
        {aside && <span className="kpi-aside">{aside}</span>}
      </div>
      <div className="kpi-sub muted small">{children}</div>
    </section>
  )
}

function DirectionTable({
  directions,
  onOpenMessages,
  onChanged,
}: {
  directions: DirectionWorklog[]
  onOpenMessages: (target: DrawerTarget) => void
  onChanged: () => void
}) {
  const [expanded, setExpanded] = useState<Set<number>>(new Set())
  const toggle = (directionId: number) =>
    setExpanded((current) => {
      const next = new Set(current)
      if (next.has(directionId)) next.delete(directionId)
      else next.add(directionId)
      return next
    })
  return (
    <section className="card usage-top">
      <h2 className="card-title">按方向工作量与外部关联</h2>
      <div className="table-scroll">
        <table className="table worklog-table">
          <thead>
            <tr>
              <th>方向</th>
              <th>外部关联</th>
              <th className="num">你投入</th>
              <th className="num">AI 执行</th>
              <th className="num">杠杆</th>
              <th className="num">会话</th>
              <th className="num">Token / 费用</th>
            </tr>
          </thead>
          <tbody>
            {directions.map((direction) => {
              const open = expanded.has(direction.directionId)
              return (
                <Fragment key={direction.directionId}>
                  <tr className="worklog-direction">
                    <td>
                      <button
                        className="btn small ghost expander"
                        aria-expanded={open}
                        aria-label={`${open ? '收起' : '展开'}「${direction.directionName}」的会话`}
                        onClick={() => toggle(direction.directionId)}
                      >
                        {open ? '▾' : '▸'}
                      </button>
                      {direction.directionId === 0 ? <span className="muted">{direction.directionName}</span> : direction.directionName}
                    </td>
                    <td>
                      {direction.directionId === 0 ? (
                        <span className="muted">—</span>
                      ) : (
                        <RefEditor
                          value={direction.externalRef}
                          label={`「${direction.directionName}」的外部关联`}
                          onSave={async (ref) => {
                            await api.changeDirection(direction.directionName, { externalRef: ref })
                            onChanged()
                          }}
                        />
                      )}
                    </td>
                    <td className="num">{formatEffort(direction.userDurationMs)}</td>
                    <td className="num">{formatEffort(direction.agentDurationMs)}</td>
                    <td className="num">{direction.userDurationMs > 0 ? formatLeverage(direction.leverageRatio) : '—'}</td>
                    <td className="num">{direction.sessionCount}</td>
                    <td className="num">
                      {formatTokens(direction.totalTokens)} / {formatUSD(direction.estimatedCostUsd)}
                    </td>
                  </tr>
                  {open && direction.items.map((item) => <SessionRow key={item.sessionId} item={item} onOpenMessages={onOpenMessages} onChanged={onChanged} />)}
                </Fragment>
              )
            })}
          </tbody>
        </table>
      </div>
    </section>
  )
}

function SessionRow({ item, onOpenMessages, onChanged }: { item: SessionWorklog; onOpenMessages: (target: DrawerTarget) => void; onChanged: () => void }) {
  const source = sourceBadges[item.effortSource] ?? sourceBadges.estimated
  const open = () => onOpenMessages({ sessionId: item.sessionId, title: item.title })
  return (
    <tr className="worklog-session">
      <td className="cell-title">
        <div className="ellipsis" title={item.title}>
          <button className="linklike" onClick={open}>
            {item.title || '（无标题）'}
          </button>
        </div>
        <div className="worklog-badges">
          {item.botName && <span className="badge">{item.botName}</span>}
          {item.nodeId && <span className="badge node-badge">{item.nodeId}</span>}
          <span className={`badge ${source.className}`} title={source.hint}>
            {source.label}
          </span>
          {item.status && <span className={`badge task-${item.status}`}>{taskStatusLabels[item.status] ?? item.status}</span>}
        </div>
        {item.latestSummary && (
          <div className="muted small ellipsis" title={item.latestSummary}>
            {item.latestSummary}
          </div>
        )}
      </td>
      <td>
        {item.taskId > 0 ? (
          <RefEditor
            value={item.externalRef}
            label={`「${item.title}」的外部关联`}
            onSave={async (ref) => {
              await api.setTaskRef(item.taskId, ref)
              onChanged()
            }}
          />
        ) : (
          <span className="muted small">非托管任务</span>
        )}
      </td>
      <td className="num">{formatEffort(item.userDurationMs)}</td>
      <td className="num">{formatEffort(item.agentDurationMs)}</td>
      <td className="num">{item.userDurationMs > 0 ? formatLeverage(item.agentDurationMs / item.userDurationMs) : '—'}</td>
      <td className="num">
        <button className="btn small ghost" onClick={open}>
          消息
        </button>
      </td>
      <td className="num">
        {formatTokens(item.totalTokens)} / {formatUSD(item.estimatedCostUsd)}
      </td>
    </tr>
  )
}

// RefEditor shows an external ref, a link when it is one, and edits it in place; an empty ref clears it.
function RefEditor({ value, label, onSave }: { value: string; label: string; onSave: (ref: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(value)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const start = () => {
    setDraft(value)
    setError('')
    setEditing(true)
  }
  const save = async () => {
    setSaving(true)
    setError('')
    try {
      await onSave(draft.trim())
      setEditing(false)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setSaving(false)
    }
  }

  if (!editing) {
    return (
      <span className="ref-cell">
        {value ? isLink(value) ? <a href={value} target="_blank" rel="noreferrer" className="mono small">{value}</a> : <span className="mono small">{value}</span> : <span className="muted small">—</span>}
        <button className="btn small ghost" onClick={start} aria-label={`编辑${label}`}>
          {value ? '改' : '关联'}
        </button>
      </span>
    )
  }
  return (
    <form
      className="ref-editor"
      onSubmit={(event) => {
        event.preventDefault()
        save()
      }}
    >
      <input
        className="input narrow mono"
        aria-label={label}
        placeholder="PROJ-123 或 https://…"
        value={draft}
        autoFocus
        onChange={(event) => setDraft(event.target.value)}
        onKeyDown={(event) => event.key === 'Escape' && setEditing(false)}
      />
      <button className="btn small primary" type="submit" disabled={saving}>
        {saving ? '保存中…' : '保存'}
      </button>
      <button className="btn small ghost" type="button" onClick={() => setEditing(false)} disabled={saving}>
        取消
      </button>
      {error && <span className="error-text small">{error}</span>}
    </form>
  )
}

function isLink(ref: string): boolean {
  return ref.startsWith('http://') || ref.startsWith('https://')
}

// SyncDialog shows what the worklog sync command would change, then has it change that on confirm.
function SyncDialog({ window, onClose }: { window: WorklogWindow; onClose: () => void }) {
  const [result, setResult] = useState<WorklogSyncResult | null>(null)
  const [busy, setBusy] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let current = true
    api
      .worklogSync({ window }, false)
      .then((data) => current && setResult(data))
      .catch((err: Error) => current && setError(err.message))
      .finally(() => current && setBusy(false))
    return () => {
      current = false
    }
  }, [window])

  const apply = async () => {
    setBusy(true)
    setError('')
    try {
      setResult(await api.worklogSync({ window }, true))
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const applied = result?.mode === 'apply'
  const items = result?.items ?? []
  return (
    <>
      <div className="drawer-backdrop" onClick={() => !busy && onClose()} />
      <div className="dialog card sync-dialog" role="dialog" aria-label="同步到外部看板">
        <header className="dialog-header">
          <div>
            <div className="drawer-title">{applied ? '同步结果' : '同步到外部看板（预览）'}</div>
            <div className="muted small">由 worklog_sync_cmd 执行；预览只列出将要做的改动，确认后才真正写入。</div>
          </div>
          <button className="btn ghost" onClick={onClose} disabled={busy} aria-label="关闭">
            ✕
          </button>
        </header>
        <div className="dialog-body">
          {busy && !result && <div className="muted">正在生成预览…</div>}
          {error && <div className="notice error">{error}</div>}
          {result && (
            <>
              {result.summary && <div className={`notice${result.ok ? '' : ' warn'}`}>{result.summary}</div>}
              {items.length === 0 ? (
                <div className="muted">没有需要同步的条目</div>
              ) : (
                <div className="table-scroll">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>方向</th>
                        <th>外部关联</th>
                        <th>动作</th>
                        <th>说明</th>
                        <th>状态</th>
                      </tr>
                    </thead>
                    <tbody>
                      {items.map((item, index) => (
                        <tr key={`${item.direction}-${item.externalRef}-${index}`}>
                          <td>{item.direction}</td>
                          <td className="mono small">{item.externalRef || '—'}</td>
                          <td>{item.action}</td>
                          <td className="small">{item.detail}</td>
                          <td>
                            <span className={`badge ${item.status === 'error' ? 'red' : item.status === 'synced' ? 'green' : ''}`}>{item.status}</span>
                            {item.error && <div className="error-text small">{item.error}</div>}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
          <div className="dialog-actions">
            <span className="spacer" />
            {applied ? (
              <button className="btn primary" onClick={onClose}>
                完成
              </button>
            ) : (
              <>
                <button className="btn ghost" onClick={onClose} disabled={busy}>
                  取消
                </button>
                <button className="btn primary" onClick={apply} disabled={busy || !result}>
                  {busy && result ? '同步中…' : '确认同步'}
                </button>
              </>
            )}
          </div>
        </div>
      </div>
    </>
  )
}

function ScopeNote() {
  return (
    <div className="notice usage-scope muted small">
      统计口径：只算 Kowalski 观测到的会话（本机及已接入的 kow node）。你投入按消息间隔估算：每个会话第一条提示计 5 分钟，之后每条提示计距 AI 上次回复的间隔（最多 10
      分钟），AI 还没回复时追加的提示最多计 2 分钟；Kowalski 代发、定时触发和其他 AI 拉起的会话不计你的时间。AI 执行是从收到消息到最后一次回复的时长，每段最多 30
      分钟。配置 worklog_source_cmd 后，有外部记录的会话按精确工时计。
    </div>
  )
}
