import { useState, type CSSProperties } from 'react'
import type { DailyWorklog } from '../api'
import { formatEffort, formatLeverage, formatPercent } from '../format'
import { niceScale } from './niceScale'

type Side = 'user' | 'agent'

const sides: { side: Side; label: string; of: (day: DailyWorklog) => number }[] = [
  { side: 'user', label: '你投入', of: (day) => day.userDurationMs },
  { side: 'agent', label: 'AI 执行', of: (day) => day.agentDurationMs },
]

const hourMs = 3_600_000
const minuteMs = 60_000

// Days up to which every column shows its total on top; past it only the peak and the hovered column do.
const labelEveryColumnUpTo = 14

const maxAxisDates = 8

// DailyWorklogChart charts each day's effort: the user's and the agents', stacked in one slim column per day. A single
// day shows as a bar of the two shares with a card for each instead of one lone column.
export default function DailyWorklogChart({ days }: { days: DailyWorklog[] }) {
  const single = days.length === 1
  return (
    <section className="card usage-chart worklog-chart">
      <div className="chart-head">
        <h2 className="chart-title">每日人机工时趋势</h2>
        <span className="spacer" />
        {!single && <Legend days={days} />}
      </div>
      {single ? <DayShare day={days[0]} /> : <ColumnChart days={days} />}
    </section>
  )
}

function Legend({ days }: { days: DailyWorklog[] }) {
  return (
    <ul className="legend">
      {sides.map(({ side, label, of }) => (
        <li key={side}>
          <span className={`role-dot effort-${side}`} />
          {label}
          <span className="legend-value">{formatEffort(days.reduce((sum, day) => sum + of(day), 0))}</span>
        </li>
      ))}
    </ul>
  )
}

// unitOf picks the unit of the ticks: hours once the peak day reaches two, minutes below.
function unitOf(peakMs: number): { size: number; suffix: string } {
  return peakMs >= 2 * hourMs ? { size: hourMs, suffix: 'h' } : { size: minuteMs, suffix: 'm' }
}

function ColumnChart({ days }: { days: DailyWorklog[] }) {
  const [hovered, setHovered] = useState<string>()
  const totals = days.map(dayTotal)
  const peak = Math.max(...totals)
  if (peak <= 0) return <NoEffort days={days} />
  const unit = unitOf(peak)
  const scale = niceScale(peak / unit.size)
  const topMs = scale.top * unit.size
  const peakIndex = totals.indexOf(peak)
  const hoveredIndex = days.findIndex((day) => day.date === hovered)
  const dateEvery = Math.ceil(days.length / maxAxisDates)
  return (
    <div className="column-chart" style={{ '--bar-max': `${barWidth(days.length)}px` } as CSSProperties}>
      <div className="chart-plot" onMouseLeave={() => setHovered(undefined)}>
        {scale.ticks.map((tick) => (
          <div key={tick} className="chart-gridline" style={{ bottom: `${(tick / scale.top) * 100}%` }}>
            <span className="chart-tick">{`${tick}${unit.suffix}`}</span>
          </div>
        ))}
        <div className="chart-columns" role="list" aria-label="每日人机工时趋势">
          {days.map((day, index) => {
            const total = totals[index]
            const labelled = days.length <= labelEveryColumnUpTo || index === peakIndex || index === hoveredIndex
            return (
              <div
                key={day.date}
                role="listitem"
                tabIndex={0}
                aria-label={`${day.date}：你投入 ${formatEffort(day.userDurationMs)}，AI 执行 ${formatEffort(day.agentDurationMs)}`}
                className={`chart-column${index === hoveredIndex ? ' active' : ''}`}
                style={{ '--bar': `${(total / topMs) * 100}%` } as CSSProperties}
                onMouseEnter={() => setHovered(day.date)}
                onFocus={() => setHovered(day.date)}
                onBlur={() => setHovered(undefined)}
              >
                {total > 0 && labelled && <span className="bar-value">{formatEffort(total)}</span>}
                {total > 0 && (
                  <span className="bar-stack">
                    {sides.map(({ side, of }) => {
                      const value = of(day)
                      return value > 0 && <span key={side} className={`bar-segment effort-${side}`} style={{ flexGrow: value }} />
                    })}
                  </span>
                )}
              </div>
            )
          })}
        </div>
        {hoveredIndex >= 0 && <DayTooltip day={days[hoveredIndex]} center={(hoveredIndex + 0.5) / days.length} />}
      </div>
      <div className="chart-axis" aria-hidden="true">
        {days.map((day, index) => (
          <span key={day.date}>{(days.length - 1 - index) % dateEvery === 0 ? day.date.slice(5) : ''}</span>
        ))}
      </div>
    </div>
  )
}

// DayTooltip sits beside the day's column, whose center is `center` of the plot's width, on the side with more room.
function DayTooltip({ day, center }: { day: DailyWorklog; center: number }) {
  const total = dayTotal(day)
  return (
    <div className={`chart-tip${center > 0.5 ? ' flip' : ''}`} role="tooltip" style={{ '--x': `${center * 100}%` } as CSSProperties}>
      <div className="tip-date">{day.date}</div>
      {total === 0 ? (
        <div className="muted">当日无工时</div>
      ) : (
        <>
          <div className="tip-totals">
            <span>
              <strong>{formatEffort(day.userDurationMs)}</strong>你投入
            </span>
            <span>
              <strong>{formatEffort(day.agentDurationMs)}</strong>AI 执行
            </span>
          </div>
          <table className="tip-roles">
            <tbody>
              <tr>
                <td>人机杠杆比</td>
                <td className="num">{day.userDurationMs > 0 ? formatLeverage(day.leverageRatio) : '—'}</td>
              </tr>
              <tr>
                <td>交互</td>
                <td className="num">{day.interactions} 次</td>
              </tr>
              <tr>
                <td>活跃会话 / 方向</td>
                <td className="num">
                  {day.activeSessions} / {day.activeDirections}
                </td>
              </tr>
            </tbody>
          </table>
        </>
      )}
    </div>
  )
}

function DayShare({ day }: { day: DailyWorklog }) {
  const total = dayTotal(day)
  if (total === 0) return <NoEffort days={[day]} />
  const share = (value: number) => formatPercent(value / total)
  return (
    <div className="day-breakdown">
      <div
        className="breakdown-bar"
        role="img"
        aria-label={`${day.date} 人机工时占比：${sides.map(({ label, of }) => `${label} ${share(of(day))}`).join('，')}`}
      >
        {sides.map(({ side, of }) => {
          const value = of(day)
          return value > 0 && <span key={side} className={`effort-${side}`} style={{ flexGrow: value }} />
        })}
      </div>
      <ul className="breakdown-roles">
        <li className="breakdown-role">
          <div className="breakdown-name">
            <span className="role-dot effort-user" />
            你投入
          </div>
          <div className="breakdown-value">{formatEffort(day.userDurationMs)}</div>
          <div className="muted small">
            交互 {day.interactions} 次 · 占 {share(day.userDurationMs)}
          </div>
        </li>
        <li className="breakdown-role">
          <div className="breakdown-name">
            <span className="role-dot effort-agent" />
            AI 执行
          </div>
          <div className="breakdown-value">{formatEffort(day.agentDurationMs)}</div>
          <div className="muted small">
            杠杆 {day.userDurationMs > 0 ? formatLeverage(day.leverageRatio) : '—'} · {day.activeSessions} 个会话 · 占 {share(day.agentDurationMs)}
          </div>
        </li>
      </ul>
    </div>
  )
}

function NoEffort({ days }: { days: DailyWorklog[] }) {
  return <div className="chart-empty">{days.length === 1 ? '这一天还没有记录到工时' : '这段时间每天都没有记录到工时'}</div>
}

function dayTotal(day: DailyWorklog): number {
  return day.userDurationMs + day.agentDurationMs
}

// barWidth caps a column's bar by how many days share the width, so a short window draws slim bars, not blocks.
function barWidth(dayCount: number): number {
  if (dayCount <= 7) return 34
  if (dayCount <= 16) return 24
  return 14
}
