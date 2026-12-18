import { describe, expect, it } from 'vitest'
import { niceScale } from './niceScale'

describe('niceScale', () => {
  it('when the peak is a cost of tens of dollars, steps by a round number of dollars up to the peak', () => {
    expect(niceScale(37)).toEqual({ top: 40, ticks: [0, 10, 20, 30, 40] })
    expect(niceScale(12.5)).toEqual({ top: 16, ticks: [0, 4, 8, 12, 16] })
  })

  it('when the peak is tens of millions of tokens, steps by a round number of millions', () => {
    expect(niceScale(72_000_000)).toEqual({ top: 80_000_000, ticks: [0, 20_000_000, 40_000_000, 60_000_000, 80_000_000] })
  })

  it('when the peak is a round number itself, ends at the peak, not a step above it', () => {
    expect(niceScale(40)).toEqual({ top: 40, ticks: [0, 10, 20, 30, 40] })
    expect(niceScale(4_000_000)).toEqual({ top: 4_000_000, ticks: [0, 1_000_000, 2_000_000, 3_000_000, 4_000_000] })
  })

  it('when the peak is a cost of cents, steps by exact decimals, without floating-point tails', () => {
    expect(niceScale(0.37)).toEqual({ top: 0.4, ticks: [0, 0.1, 0.2, 0.3, 0.4] })
    expect(niceScale(0.0042)).toEqual({ top: 0.006, ticks: [0, 0.0015, 0.003, 0.0045, 0.006] })
  })

  it('when the peak is 0, still steps by 1, so a bar height never divides by 0', () => {
    expect(niceScale(0)).toEqual({ top: 4, ticks: [0, 1, 2, 3, 4] })
  })

  it('when any peak is scaled, the top reaches it and leaves at most a third of the chart empty', () => {
    for (const peak of [0.0042, 0.37, 1, 1.01, 3, 5.5, 12.5, 99, 101, 7_654_321, 72_000_000, 1.2e9]) {
      const { top } = niceScale(peak)
      expect(top).toBeGreaterThanOrEqual(peak)
      expect(peak / top).toBeGreaterThan(0.66)
    }
  })
})
