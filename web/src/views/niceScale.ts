// The round sizes a step can take within a power of ten. With four steps, the smallest that reaches the peak leaves at
// most a third of the chart above it.
const roundSteps = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]

const steps = 4

export interface Scale {
  top: number
  ticks: number[]
}

// niceScale splits 0 to the peak into four equal steps of a round size, returning the ticks from 0 to the top one.
export function niceScale(peak: number): Scale {
  const rough = peak > 0 ? peak / steps : 1
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = (roundSteps.find((size) => size >= rough / power - 1e-9) ?? 10) * power
  const ticks = Array.from({ length: steps + 1 }, (_, index) => withoutFloatTail(index * step))
  return { top: ticks[steps], ticks }
}

function withoutFloatTail(value: number): number {
  return Number(value.toPrecision(12))
}
