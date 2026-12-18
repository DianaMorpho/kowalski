import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Health, RemoteNode } from '../api'
import HealthView from './HealthView'

function health(nodes?: RemoteNode[], nodesError?: string): Health {
  return {
    home: '/home/user/.kowalski',
    pid: 4242,
    startedAt: '2026-12-15T08:00:00Z',
    uptimeSeconds: 3600,
    decisionRound: null,
    notesRound: null,
    notesIntervalSeconds: 3600,
    llm: { cli: 'claude', apiKeySet: false },
    notesDir: '/home/user/.kowalski/notes',
    obsidianVault: 'notes',
    botmux: { reachable: true, sessions: 3, unreachableBotAppIds: [] },
    nodes,
    nodesError,
  }
}

const devbox: RemoteNode = {
  nodeId: 'devbox',
  hostname: 'devbox-01',
  botmuxVersion: '3.59.19',
  online: true,
  lastSeenAt: '2026-12-15T09:59:50Z',
  sessionCount: 4,
  botNames: ['Codex', 'Cursor'],
}

let answer: Health

async function findNodesCard(): Promise<HTMLElement> {
  return waitFor(() => {
    const card = document.querySelector('.nodes-card')
    if (!card) throw new Error('no nodes card yet')
    return card as HTMLElement
  })
}

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify(answer), { status: 200, headers: { 'Content-Type': 'application/json' } })),
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('HealthView nodes', () => {
  it('when kow nodes report to this kow run, shows each with whether it is online, its host, last report, sessions, bots and last error', async () => {
    answer = health([devbox, { ...devbox, nodeId: 'gpu', hostname: 'gpu-02', online: false, sessionCount: 0, botNames: [], lastError: 'database is locked' }])

    render(<HealthView version={0} />)

    const card = await findNodesCard()
    expect(within(card).getByText('接入节点')).toBeTruthy()
    const [first, second] = Array.from(card.querySelectorAll('li.node')) as HTMLElement[]
    expect(within(first).getByText('devbox')).toBeTruthy()
    expect(within(first).getByText('在线')).toBeTruthy()
    expect(within(first).getByText('devbox-01')).toBeTruthy()
    expect(within(first).getByText('4')).toBeTruthy()
    expect(within(first).getByText('Codex, Cursor')).toBeTruthy()
    expect(within(first).getByText('3.59.19')).toBeTruthy()
    expect(within(second).getByText('离线')).toBeTruthy()
    expect(within(second).getByText('database is locked')).toBeTruthy()
  })

  it('when no node reports, shows no node card', async () => {
    answer = health([])

    render(<HealthView version={0} />)

    await waitFor(() => expect(screen.getByText('kow run')).toBeTruthy())
    expect(document.querySelector('.nodes-card')).toBeNull()
  })

  it('when the nodes can not be listed, says why', async () => {
    answer = health([], 'list nodes: database is locked')

    render(<HealthView version={0} />)

    const card = await findNodesCard()
    expect(within(card).getByText('list nodes: database is locked')).toBeTruthy()
  })
})
