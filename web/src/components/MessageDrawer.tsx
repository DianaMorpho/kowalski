import { useEffect, useRef, useState } from 'react'
import { api, type SessionMessages } from '../api'
import { formatTime, senderLabels } from '../format'
import Markdown from './Markdown'

export interface DrawerTarget {
  sessionId: string
  messageId?: string
  title?: string
}

interface Props {
  target: DrawerTarget | null
  onClose: () => void
}

// MessageDrawer slides in from the right with the messages of a session: around one message, which it marks and
// scrolls to, or the newest ones.
export default function MessageDrawer({ target, onClose }: Props) {
  const [data, setData] = useState<SessionMessages | null>(null)
  const [error, setError] = useState('')
  const targetRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!target) return
    setData(null)
    setError('')
    api
      .sessionMessages(target.sessionId, target.messageId, target.messageId ? 21 : 40)
      .then(setData)
      .catch((err: Error) => setError(err.message))
  }, [target])

  useEffect(() => {
    targetRef.current?.scrollIntoView({ block: 'center' })
  }, [data])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => event.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  if (!target) return null
  return (
    <>
      <div className="drawer-backdrop" onClick={onClose} />
      <aside className="drawer" role="dialog" aria-label="原始消息">
        <header className="drawer-header">
          <div>
            <div className="drawer-title">{data?.title || target.title || '会话消息'}</div>
            <div className="muted mono small">{target.sessionId}</div>
          </div>
          <button className="btn ghost" onClick={onClose} aria-label="关闭">
            ✕
          </button>
        </header>
        <div className="drawer-body">
          {error && <div className="notice error">{error}</div>}
          {!data && !error && <div className="muted pad">加载中…</div>}
          {data && data.messages.length === 0 && <div className="muted pad">Kowalski 还没读到这个会话的消息。</div>}
          {data?.messages.map((message) => (
            <div
              key={message.id}
              ref={message.isTarget ? targetRef : undefined}
              className={`message sender-${message.sender}${message.isTarget ? ' target' : ''}`}
            >
              <div className="message-meta">
                <span className={`sender sender-${message.sender}`}>{senderLabels[message.sender] ?? message.sender}</span>
                <span className="muted">{formatTime(message.at)}</span>
                {message.isTarget && <span className="badge accent">溯源</span>}
              </div>
              <Markdown text={message.text} compact />
            </div>
          ))}
        </div>
      </aside>
    </>
  )
}
