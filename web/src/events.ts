import { useEffect, useRef, useState } from 'react'

export type StreamState = 'connecting' | 'open' | 'offline'

export interface DashboardEvent {
  type: string
  at: string
  direction?: string
  round?: string
  count?: number
}

const eventTypes = ['queue.updated', 'notes.updated', 'direction.updated', 'round.finished', 'urgent.raised', 'tasks.updated']
const reconnectMillis = 5000

// useEventStream keeps one EventSource open to /api/events and hands every event to the listener. The browser
// reconnects on its own after a dropped connection; after a refused one (such as a rotated token) it stays closed, so
// this reconnects after a pause and lets the caller find out whether it is still logged in.
export function useEventStream(listener: (event: DashboardEvent) => void, onClosed: () => void): StreamState {
  const [state, setState] = useState<StreamState>('connecting')
  const listenerRef = useRef(listener)
  const closedRef = useRef(onClosed)
  listenerRef.current = listener
  closedRef.current = onClosed

  useEffect(() => {
    let source: EventSource | null = null
    let timer: number | undefined
    let stopped = false
    const connect = () => {
      setState('connecting')
      source = new EventSource('/api/events')
      source.addEventListener('hello', () => setState('open'))
      for (const type of eventTypes) {
        source.addEventListener(type, (message) => {
          try {
            listenerRef.current(JSON.parse((message as MessageEvent).data))
          } catch {
            listenerRef.current({ type, at: new Date().toISOString() })
          }
        })
      }
      source.onerror = () => {
        if (source?.readyState === EventSource.CLOSED) {
          setState('offline')
          closedRef.current()
          if (!stopped) timer = window.setTimeout(connect, reconnectMillis)
        } else {
          setState('connecting')
        }
      }
    }
    connect()
    return () => {
      stopped = true
      window.clearTimeout(timer)
      source?.close()
    }
  }, [])
  return state
}
