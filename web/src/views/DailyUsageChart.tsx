import { useState, type CSSProperties } from 'react'
import type { UsageDay, UsageDayRole, UsageRole } from '../api'
import { formatPercent, formatTokens, formatTokensShort, formatUSD, formatUSDShort, usageRoleLabels } from '../format'
import { niceScale } from './niceScale'

type Measure = 'cost' | 'tokens'

interface MeasureSpec {
  label: string
  of: (usage: UsageDayRole) => number
  format: (value: number) => string
  formatShort: (value: number) => string
}

const measures: Record<Measure, MeasureSpec> = {
  cost: { label: '费用', of: (usage) => usage.costUsd, format: formatUSD, formatShort: formatUSDShort },
  tokens: { label: 'Token', of: (usage) => usage.tokens, format: formatTokens, formatShort: formatTokensShort },
}

const measureOrder: Measure[] = ['cost', 'tokens']

const dayRoles: { key: Exclude<keyof UsageDay, 'day'>; role: UsageRole }[] = [
  { key: 'daemon', role: 'daemon' },
  { key: 'kowalskiBot', role: 'kowalski_bot' },
  { key: 'worker', role: 'worker' },
]

// Days up to which every column shows its value on top; past it only the peak and the hovered column do.
const labelEveryColumnUpTo = 14

const maxAxisDates = 8

// DailyUsageChart charts each day's usage by role, by estimated cost or by tokens: cost first, unless nothing in the
// window has a price. A single day shows as a bar of the roles' shares instead of one lone column.
export default function DailyUsageChart({ days }: { days: UsageDay[] }) {
  const [picked, setPicked] = useState<Measure>()
  const shown = picked ?? (days.some((day) => dayTotal(day, 'cost') > 0) ? 'cost' : 'tokens')
  const single = days.length === 1
  return (
    <section className="card usage-chart">
      <div className="chart-head">
        <h2 className="chart-title">每日消耗趋势</h2>
        <div className="segmented small" role="tablist" aria-label="度量">
          {measureOrder.map((measure) => (
            <button key={measure} role="tab" aria-selected={shown === measure} className={shown === measure ? 'active' : ''} onClick={() => setPicked(measure)}>
              {measures[measure].label}
            </button>
          ))}
        </div>
        <span className="spacer" />
        {!single && <Legend days={days} measure={shown} />}
      </div>
      {single ? <DayBreakdown day={days[0]} measure={shown} /> : <ColumnChart days={days} measure={shown} />}
    </section>
  )
}

function Legend({ days, measure }: { days: UsageDay[]; measure: Measure }) {
  const spec = measures[measure]
  return (
    <ul className="legend">
      {dayRoles.map(({ key, role }) => (
        <li key={role}>
          <span className={`role-dot role-${role}`} />
          {usageRoleLabels[role]}
          <span className="legend-value">{spec.format(days.reduce((sum, day) => sum + spec.of(day[key]), 0))}</span>
        </li>
      ))}
    </ul>
  )
}

function ColumnChart({ days, measure }: { days: UsageDay[]; measure: Measure }) {
  const [hovered, setHovered] = useState<string>()
  const spec = measures[measure]
  const totals = days.map((day) => dayTotal(day, measure))
  const peak = Math.max(...totals)
  if (peak <= 0) return <NothingToChart days={days} />
  const scale = niceScale(peak)
  const peakIndex = totals.indexOf(peak)
  const hoveredIndex = days.findIndex((day) => day.day === hovered)
  const dateEvery = Math.ceil(days.length / maxAxisDates)
  return (
    <div className="column-chart" style={{ '--bar-max': `${barWidth(days.length)}px` } as CSSProperties}>
      <div className="chart-plot" onMouseLeave={() => setHovered(undefined)}>
        {scale.ticks.map((tick) => (
          <div key={tick} className="chart-gridline" style={{ bottom: `${(tick / scale.top) * 100}%` }}>
            <span className="chart-tick">{spec.formatShort(tick)}</span>
          </div>
        ))}
        <div className="chart-columns" role="list" aria-label="每日消耗趋势">
          {days.map((day, index) => {
            const total = totals[index]
            const labelled = days.length <= labelEveryColumnUpTo || index === peakIndex || index === hoveredIndex
            return (
              <div
                key={day.day}
                role="listitem"
                tabIndex={0}
                aria-label={`${day.day}：${spec.label} ${spec.format(total)}`}
                className={`chart-column${index === hoveredIndex ? ' active' : ''}`}
                style={{ '--bar': `${(total / scale.top) * 100}%` } as CSSProperties}
                onMouseEnter={() => setHovered(day.day)}
                onFocus={() => setHovered(day.day)}
                onBlur={() => setHovered(undefined)}
              >
                {total > 0 && labelled && <span className="bar-value">{spec.formatShort(total)}</span>}
                {total > 0 && (
                  <span className="bar-stack">
                    {dayRoles.map(({ key, role }) => {
                      const value = spec.of(day[key])
                      return value > 0 && <span key={role} className={`bar-segment role-${role}`} style={{ flexGrow: value }} />
                    })}
                  </span>
                )}
              </div>
            )
          })}
        </div>
        {hoveredIndex >= 0 && <DayTooltip day={days[hoveredIndex]} measure={measure} center={(hoveredIndex + 0.5) / days.length} />}
      </div>
      <div className="chart-axis" aria-hidden="true">
        {days.map((day, index) => (
          <span key={day.day}>{(days.length - 1 - index) % dateEvery === 0 ? day.day.slice(5) : ''}</span>
        ))}
      </div>
    </div>
  )
}

// DayTooltip sits beside the day's column, whose center is `center` of the plot's width, on the side with more room, and
// lists the day in both measures whichever one the chart shows.
function DayTooltip({ day, measure, center }: { day: UsageDay; measure: Measure; center: number }) {
  const spec = measures[measure]
  const total = dayTotal(day, measure)
  const tokens = dayTotal(day, 'tokens')
  return (
    <div className={`chart-tip${center > 0.5 ? ' flip' : ''}`} role="tooltip" style={{ '--x': `${center * 100}%` } as CSSProperties}>
      <div className="tip-date">{day.day}</div>
      {tokens === 0 ? (
        <div className="muted">当日无消耗</div>
      ) : (
        <>
          <div className="tip-totals">
            <span>
              <strong>{formatUSD(dayTotal(day, 'cost'))}</strong>估算费用
            </span>
            <span>
              <strong>{formatTokens(tokens)}</strong>总 Token
            </span>
          </div>
          <table className="tip-roles">
            <tbody>
              {dayRoles.map(({ key, role }) => (
                <tr key={role}>
                  <td>
                    <span className={`tip-key role-${role}`} />
                    {usageRoleLabels[role]}
                  </td>
                  <td className="num">{formatUSD(day[key].costUsd)}</td>
                  <td className="num">{formatTokens(day[key].tokens)}</td>
                  <td className="num muted">{total > 0 ? formatPercent(spec.of(day[key]) / total) : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  )
}

function DayBreakdown({ day, measure }: { day: UsageDay; measure: Measure }) {
  const spec = measures[measure]
  const other = measures[measure === 'cost' ? 'tokens' : 'cost']
  const total = dayTotal(day, measure)
  if (total === 0) return <NothingToChart days={[day]} />
  const share = (usage: UsageDayRole) => formatPercent(spec.of(usage) / total)
  return (
    <div className="day-breakdown">
      <div
        className="breakdown-bar"
        role="img"
        aria-label={`${day.day} 各角色${spec.label}占比：${dayRoles.map(({ key, role }) => `${usageRoleLabels[role]} ${share(day[key])}`).join('，')}`}
      >
        {dayRoles.map(({ key, role }) => {
          const value = spec.of(day[key])
          return value > 0 && <span key={role} className={`role-${role}`} style={{ flexGrow: value }} />
        })}
      </div>
      <ul className="breakdown-roles">
        {dayRoles.map(({ key, role }) => (
          <li key={role} className="breakdown-role">
            <div className="breakdown-name">
              <span className={`role-dot role-${role}`} />
              {usageRoleLabels[role]}
            </div>
            <div className="breakdown-value">{spec.format(spec.of(day[key]))}</div>
            <div className="muted small">
              {other.label} {other.format(other.of(day[key]))} · 占 {share(day[key])}
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}

// NothingToChart says why there is nothing to draw: no usage at all, or usage that has no price when the chart shows
// cost.
function NothingToChart({ days }: { days: UsageDay[] }) {
  if (days.some((day) => dayTotal(day, 'tokens') > 0)) return <div className="chart-empty">这些用量都没有单价，算不出费用；切到「Token」看用量</div>
  return <div className="chart-empty">{days.length === 1 ? '今日暂无新增消耗' : '这段时间每天都没有新增消耗'}</div>
}

function dayTotal(day: UsageDay, measure: Measure): number {
  const { of } = measures[measure]
  return dayRoles.reduce((sum, { key }) => sum + of(day[key]), 0)
}

// barWidth caps a column's bar by how many days share the width, so a short window draws slim bars, not blocks.
function barWidth(dayCount: number): number {
  if (dayCount <= 7) return 34
  if (dayCount <= 16) return 24
  return 14
}
