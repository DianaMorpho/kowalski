import { useEffect, useState, type ReactNode } from 'react'
import { api, type LLMPurpose, type Usage, type UsageRole, type UsageTotals, type UsageWindow } from '../api'
import type { DrawerTarget } from '../components/MessageDrawer'
import { formatDuration, formatPercent, formatTime, formatTokens, formatUSD, usageRoleLabels } from '../format'
import DailyUsageChart from './DailyUsageChart'

interface Props {
  version: number
  onOpenMessages: (target: DrawerTarget) => void
}

const windows: { value: UsageWindow; label: string }[] = [
  { value: 'today', label: '今日' },
  { value: '7d', label: '近 7 天' },
  { value: 'month', label: '本月' },
  { value: '30d', label: '近 30 天' },
  { value: 'all', label: '全部' },
]

const roleHints: Record<UsageRole, string> = {
  daemon: 'Kowalski 自己调 LLM：分诊、笔记、摘要、识别处理要求、归类、派发、接力',
  kowalski_bot: 'Kowalski 副手 Bot 的会话',
  worker: '其他 Bot 的会话：干活的 AI',
}

export const purposeLabels: Record<LLMPurpose, string> = {
  triage: '托管任务分诊',
  notes: '方向笔记',
  summary: '决策摘要',
  grade: '识别处理要求',
  classify: '会话归类',
  route: '任务派发',
  handoff: '会话接力',
}

export default function UsageView({ version, onOpenMessages }: Props) {
  const [selected, setSelected] = useState<UsageWindow>('7d')
  const [usage, setUsage] = useState<Usage | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let current = true
    api
      .usage(selected)
      .then((data) => {
        if (!current) return
        setUsage(data)
        setError('')
      })
      .catch((err: Error) => current && setError(err.message))
    return () => {
      current = false
    }
  }, [selected, version])

  return (
    <div className="page usage">
      <div className="toolbar">
        <div className="segmented" role="tablist" aria-label="时间窗口">
          {windows.map((item) => (
            <button key={item.value} role="tab" aria-selected={selected === item.value} className={selected === item.value ? 'active' : ''} onClick={() => setSelected(item.value)}>
              {item.label}
            </button>
          ))}
        </div>
        <span className="spacer" />
        {usage && (
          <span className="muted small">
            {usage.firstDay === usage.lastDay ? usage.lastDay : `${usage.firstDay} 至 ${usage.lastDay}`}
          </span>
        )}
      </div>
      {error && <div className="notice error">{error}</div>}
      {!usage && !error && <div className="muted pad">加载中…</div>}
      {usage && <UsageReport usage={usage} onOpenMessages={onOpenMessages} />}
      <ScopeNote />
    </div>
  )
}

function UsageReport({ usage, onOpenMessages }: { usage: Usage; onOpenMessages: (target: DrawerTarget) => void }) {
  const summary = usage.summary
  const empty = summary.tokens.total === 0
  return (
    <>
      <div className="kpis">
        <Kpi label="估算费用" value={formatUSD(summary.costUsd)}>
          <BudgetBar usage={usage} />
        </Kpi>
        <Kpi label="总 Token" value={formatTokens(summary.tokens.total)}>
          <span title="不走缓存的输入 · 缓存读 · 缓存写 · 输出">
            输入 {formatTokens(summary.tokens.input)} · 缓存读 {formatTokens(summary.tokens.cacheRead)} · 缓存写 {formatTokens(summary.tokens.cacheCreate)} · 输出{' '}
            {formatTokens(summary.tokens.output)}
          </span>
        </Kpi>
        <Kpi label="缓存命中率" value={formatPercent(summary.cacheHitRate)}>
          缓存读 / 全部输入
        </Kpi>
        <Kpi label="Kowalski 自身开销" value={formatPercent(summary.kowalskiShare)}>
          {formatUSD(summary.kowalskiCostUsd)} · {formatTokens(summary.kowalskiTokens)} token（后台 + 副手 Bot）
        </Kpi>
      </div>
      {summary.unpricedModels.length > 0 && (
        <div className="notice warn">
          这些模型没有单价，{formatTokens(summary.unpricedTokens)} token 没算进费用：
          <span className="mono">{summary.unpricedModels.map((model) => modelName(model)).join('、')}</span>。在 Kowalski home 的 model_pricing.json 里补上单价。
        </div>
      )}
      {summary.unnamedModelClis.length > 0 && (
        <div className="notice warn">
          <span className="mono">{summary.unnamedModelClis.join('、')}</span> 的用量没报模型名，没法定价（agy 从不报）。Kowalski 自己的调用要定价，在
          config.json 设 llm_model（如 gemini-4-neon-high），之后的调用按它计价。
        </div>
      )}
      {summary.estimatedTokens > 0 && (
        <div className="notice">含估算：Kowalski 后台有 {formatTokens(summary.estimatedTokens)} token 是 LLM 没报用量、按字数估的。</div>
      )}
      {usage.window === 'all' && summary.baselineTokens > 0 && (
        <div className="notice">
          「全部」含开启统计前会话已用的 {formatTokens(summary.baselineTokens)} token（首次观测到时的累计基线），这部分不计入任何一天。
        </div>
      )}
      {empty ? (
        <div className="card empty">
          <div className="empty-title">这段时间还没有用量</div>
          <div className="muted">kow run 每轮同步会话时记录 token；开启统计后的新增用量才会出现在这里。</div>
        </div>
      ) : (
        <>
          <DailyUsageChart days={usage.daily} />
          <div className="usage-grid">
            <section className="card">
              <h2 className="card-title">三方对比</h2>
              <div className="table-scroll">
                <table className="table">
                  <thead>
                    <tr>
                      <th>角色</th>
                      <th className="num">会话</th>
                      <th className="num">Token</th>
                      <th className="num">缓存命中</th>
                      <th className="num">费用</th>
                      <th className="num">占比</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.byRole.map((row) => (
                      <tr key={row.role}>
                        <td title={roleHints[row.role]}>
                          <span className={`role-dot role-${row.role}`} />
                          {usageRoleLabels[row.role]}
                        </td>
                        <td className="num">{row.role === 'daemon' ? '—' : row.sessions}</td>
                        <td className="num">{formatTokens(row.tokens.total)}</td>
                        <td className="num">{formatPercent(row.cacheHitRate)}</td>
                        <td className="num">{formatUSD(row.costUsd)}</td>
                        <td className="num">{formatPercent(share(row, summary))}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
            <section className="card">
              <h2 className="card-title">Kowalski 后台按用途</h2>
              <div className="table-scroll">
                <table className="table">
                  <thead>
                    <tr>
                      <th>用途</th>
                      <th className="num">调用</th>
                      <th className="num">失败</th>
                      <th className="num">耗时</th>
                      <th className="num">Token</th>
                      <th className="num">费用</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.byDaemonPurpose.map((row) => (
                      <tr key={row.purpose}>
                        <td>
                          {purposeLabels[row.purpose]} <span className="muted mono small">{row.purpose}</span>
                        </td>
                        <td className="num">{row.calls}</td>
                        <td className="num">{row.failedCalls > 0 ? <span className="error-text">{row.failedCalls}</span> : 0}</td>
                        <td className="num">{row.durationMs > 0 ? formatDuration(row.durationMs / 1000) : '—'}</td>
                        <td className="num">
                          {formatTokens(row.tokens.total)}
                          {row.estimatedTokens > 0 && (
                            <span className="badge" title="LLM 没报用量，按字数估算">
                              估
                            </span>
                          )}
                        </td>
                        <td className="num">{formatUSD(row.costUsd)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
            <section className="card">
              <h2 className="card-title">按 Bot</h2>
              <div className="table-scroll">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Bot</th>
                      <th className="num">会话</th>
                      <th className="num">Token</th>
                      <th className="num">缓存命中</th>
                      <th className="num">费用</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.byBot.map((row) => (
                      <tr key={`${row.role}-${row.botAppId ?? ''}`}>
                        <td>
                          <span className={`role-dot role-${row.role}`} />
                          {row.role === 'daemon' ? usageRoleLabels.daemon : row.botName || row.botAppId || '—'}
                        </td>
                        <td className="num">{row.role === 'daemon' ? '—' : row.sessions}</td>
                        <td className="num">{formatTokens(row.tokens.total)}</td>
                        <td className="num">{formatPercent(row.cacheHitRate)}</td>
                        <td className="num">{costCell(row)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
            <section className="card">
              <h2 className="card-title">按模型</h2>
              <div className="table-scroll">
                <table className="table">
                  <thead>
                    <tr>
                      <th>模型</th>
                      <th className="num">Token</th>
                      <th className="num">缓存命中</th>
                      <th className="num">费用</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.byModel.map((row) => (
                      <tr key={`${row.model}|${row.cli ?? ''}`}>
                        <td className="mono small" title={row.price ? priceText(row.price) : '没有单价'}>
                          {modelName(row.model, row.cli)}
                          {!row.price && row.unpricedTokens > 0 && <span className="badge red">未定价</span>}
                          {row.estimatedTokens > 0 && <span className="badge">含估算</span>}
                        </td>
                        <td className="num">{formatTokens(row.tokens.total)}</td>
                        <td className="num">{formatPercent(row.cacheHitRate)}</td>
                        <td className="num">{costCell(row)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
            <section className="card">
              <h2 className="card-title">按方向</h2>
              <div className="table-scroll">
                <table className="table">
                  <thead>
                    <tr>
                      <th>方向</th>
                      <th className="num">Token</th>
                      <th className="num">费用</th>
                    </tr>
                  </thead>
                  <tbody>
                    {usage.byDirection.map((row) => (
                      <tr key={row.directionId}>
                        <td>{row.directionId === 0 ? <span className="muted">未归属方向</span> : row.name}</td>
                        <td className="num">{formatTokens(row.tokens.total)}</td>
                        <td className="num">{costCell(row)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          </div>
          <section className="card usage-top">
            <h2 className="card-title">Top 烧钱会话</h2>
            <div className="table-scroll">
              <table className="table">
                <thead>
                  <tr>
                    <th>会话</th>
                    <th>Bot</th>
                    <th>方向</th>
                    <th>模型</th>
                    <th className="num">Token</th>
                    <th className="num">缓存命中</th>
                    <th className="num">费用</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {usage.topSessions.map((row) => (
                    <tr key={row.sessionId}>
                      <td className="cell-title">
                        <div className="ellipsis" title={row.title}>
                          {row.isManagedTask && <span className="badge accent">托管任务</span>}
                          {row.isKowalskiBot && <span className="badge">副手</span>} {row.title || '（无标题）'}
                        </div>
                        <div className="mono muted small">{row.sessionId}</div>
                      </td>
                      <td>{row.botName || row.botAppId || '—'}</td>
                      <td>{row.direction || <span className="muted">未归属</span>}</td>
                      <td className="mono small">{row.models.map((model) => modelName(model, row.cli)).join(', ')}</td>
                      <td className="num">{formatTokens(row.tokens.total)}</td>
                      <td className="num">{formatPercent(row.cacheHitRate)}</td>
                      <td className="num">{costCell(row)}</td>
                      <td className="row-actions">
                        <button className="btn small ghost" onClick={() => onOpenMessages({ sessionId: row.sessionId, title: row.title })}>
                          消息
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </>
      )}
      {summary.countingSince && <div className="muted small usage-since">自 {formatTime(summary.countingSince)} 起开始统计</div>}
    </>
  )
}

function Kpi({ label, value, children }: { label: string; value: string; children?: ReactNode }) {
  return (
    <section className="card kpi">
      <div className="kpi-label">{label}</div>
      <div className="kpi-value">{value}</div>
      <div className="kpi-sub muted small">{children}</div>
    </section>
  )
}

// BudgetBar measures this month's cost against the monthly budget, whatever the window; it warns from 80% and turns red
// at the budget.
function BudgetBar({ usage }: { usage: Usage }) {
  const summary = usage.summary
  if (summary.monthlyBudgetUsd <= 0) return <span>未设月度额度（config.json 的 monthly_budget_usd）</span>
  const ratio = summary.budgetRatio
  const level = ratio >= 1 ? 'over' : ratio >= 0.8 ? 'near' : 'ok'
  return (
    <div className="budget">
      <div className={`budget-bar budget-${level}`} role="progressbar" aria-valuenow={Math.round(ratio * 100)} aria-valuemin={0} aria-valuemax={100}>
        <span style={{ width: `${Math.min(ratio, 1) * 100}%` }} />
      </div>
      <span>
        本月 {formatUSD(summary.monthCostUsd)} / 额度 {formatUSD(summary.monthlyBudgetUsd)}（{formatPercent(ratio)}）
      </span>
    </div>
  )
}

function ScopeNote() {
  return (
    <div className="notice usage-scope muted small">
      统计口径：本机及已接入节点（kow node）上 botmux 跑的会话（kow run 首次观测之后的新增用量）+ Kowalski 后台自己的 LLM 调用；没接入的机器上
      Bot 的消耗不算。费用按单价估算：模型单价在 Kowalski home 的 model_pricing.json 里调整（内置 Claude 官方价，缓存写按 1 小时缓存价），月度额度是 config.json 的
      monthly_budget_usd。
    </div>
  )
}

function share(row: UsageTotals, summary: UsageTotals): number {
  if (summary.costUsd > 0) return row.costUsd / summary.costUsd
  return summary.tokens.total > 0 ? row.tokens.total / summary.tokens.total : 0
}

function costCell(row: UsageTotals) {
  if (row.costUsd === 0 && row.unpricedTokens > 0) return <span className="muted">未定价</span>
  return formatUSD(row.costUsd)
}

// modelName names the model of a row, or the CLI of usage that named no model.
function modelName(model: string, cli?: string): string {
  if (model) return model
  return cli ? `${cli}（未指定模型）` : '（未知模型）'
}

function priceText(price: { prefix: string; inputPerM: number; outputPerM: number; cacheReadPerM: number; cacheCreatePerM: number }): string {
  return `${price.prefix}*：输入 $${price.inputPerM} / 输出 $${price.outputPerM} / 缓存读 $${price.cacheReadPerM} / 缓存写 $${price.cacheCreatePerM}（每百万 token）`
}
