import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { DailyWorklog } from '../api'
import DailyWorklogChart from './DailyWorklogChart'

const minute = 60_000
const hour = 60 * minute

function day(date: string, userMs: number, agentMs: number, extra: Partial<DailyWorklog> = {}): DailyWorklog {
  return {
    date,
    userDurationMs: userMs,
    agentDurationMs: agentMs,
    leverageRatio: userMs > 0 ? agentMs / userMs : 0,
    interactions: 0,
    activeSessions: 0,
    activeDirections: 0,
    ...extra,
  }
}

afterEach(cleanup)

function chart(): HTMLElement {
  return screen.getByText('每日人机工时趋势').closest('section') as HTMLElement
}

function columns(): HTMLElement[] {
  const plot = within(chart()).queryByRole('list', { name: '每日人机工时趋势' })
  return plot ? within(plot).getAllByRole('listitem') : []
}

function ticks(): string[] {
  return Array.from(chart().querySelectorAll('.chart-tick'), (tick) => tick.textContent ?? '')
}

describe('DailyWorklogChart', () => {
  it('when several days are charted, stacks the user\'s and the agents\' time per day on round hour ticks and puts the total on top', () => {
    render(<DailyWorklogChart days={[day('2026-12-14', 0, 0), day('2026-12-15', hour, 5 * hour), day('2026-12-16', 30 * minute, 2 * hour)]} />)

    expect(columns()).toHaveLength(3)
    expect(ticks()).toEqual(['0h', '1.5h', '3h', '4.5h', '6h'])
    expect(Array.from(chart().querySelectorAll('.bar-value'), (value) => value.textContent)).toEqual(['6.0h', '2.5h'])
    const busiest = columns()[1]
    expect(busiest.querySelectorAll('.effort-user')).toHaveLength(1)
    expect(busiest.querySelectorAll('.effort-agent')).toHaveLength(1)
    expect(columns()[0].querySelector('.bar-stack')).toBeNull()
    expect(within(chart()).getByText('你投入').closest('li')?.textContent).toContain('1.5h')
    expect(within(chart()).getByText('AI 执行').closest('li')?.textContent).toContain('7.0h')
  })

  it('when the busiest day stays under two hours, ticks in minutes', () => {
    render(<DailyWorklogChart days={[day('2026-12-15', 10 * minute, 30 * minute), day('2026-12-16', 5 * minute, 15 * minute)]} />)

    expect(ticks()).toEqual(['0m', '10m', '20m', '30m', '40m'])
  })

  it('when the user hovers or focuses a day, shows its durations, leverage and active sessions and directions, and hides them on leaving', () => {
    render(
      <DailyWorklogChart
        days={[day('2026-12-15', hour, 4 * hour, { interactions: 7, activeSessions: 3, activeDirections: 2 }), day('2026-12-16', 0, 0)]}
      />,
    )

    fireEvent.mouseEnter(columns()[0])
    const tooltip = screen.getByRole('tooltip')
    expect(within(tooltip).getByText('2026-12-15')).toBeTruthy()
    expect(within(tooltip).getByText('1.0h')).toBeTruthy()
    expect(within(tooltip).getByText('4.0h')).toBeTruthy()
    expect(within(tooltip).getByText('4.0×')).toBeTruthy()
    expect(within(tooltip).getByText('7 次')).toBeTruthy()
    expect(within(tooltip).getByText('3 / 2')).toBeTruthy()
    expect(tooltip.className).not.toContain('flip')

    fireEvent.focus(columns()[1])
    expect(within(screen.getByRole('tooltip')).getByText('当日无工时')).toBeTruthy()
    expect(screen.getByRole('tooltip').className).toContain('flip')

    fireEvent.mouseLeave(chart().querySelector('.chart-plot') as HTMLElement)
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('when a single day is charted, shows the two shares as one bar with a card for each, not a lone column', () => {
    render(<DailyWorklogChart days={[day('2026-12-16', hour, 3 * hour, { interactions: 4, activeSessions: 2 })]} />)

    expect(columns()).toHaveLength(0)
    const share = within(chart()).getByRole('img', { name: /2026-12-16 人机工时占比/ })
    expect(share.getAttribute('aria-label')).toContain('你投入 25.0%')
    expect(share.getAttribute('aria-label')).toContain('AI 执行 75.0%')
    expect(share.children).toHaveLength(2)
    const cards = chart().querySelectorAll('.breakdown-role')
    expect(cards).toHaveLength(2)
    expect(cards[0].textContent).toContain('交互 4 次')
    expect(cards[1].textContent).toContain('3.0h')
    expect(cards[1].textContent).toContain('杠杆 3.0×')
  })

  it('when no day has effort, says so instead of drawing', () => {
    render(<DailyWorklogChart days={[day('2026-12-15', 0, 0), day('2026-12-16', 0, 0)]} />)
    expect(within(chart()).getByText('这段时间每天都没有记录到工时')).toBeTruthy()

    cleanup()
    render(<DailyWorklogChart days={[day('2026-12-16', 0, 0)]} />)
    expect(within(chart()).getByText('这一天还没有记录到工时')).toBeTruthy()
  })
})
