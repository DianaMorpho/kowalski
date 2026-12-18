import { memo, type ReactNode } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { remarkCallouts } from './callouts'
import Mermaid from './Mermaid'

export interface MessageRef {
  sessionId: string
  messageId: string
}

const messageScheme = 'kowalski://message/'
const safeURL = /^(https?:|mailto:|obsidian:|kowalski:|#|\/)/i

// parseMessageRef reads kowalski://message/<session>/<message>, the link a notes file writes for [mN].
export function parseMessageRef(href: string): MessageRef | null {
  if (!href.startsWith(messageScheme)) return null
  const [sessionId, ...rest] = href.slice(messageScheme.length).split('/')
  if (!sessionId || rest.length === 0) return null
  try {
    return { sessionId: decodeURIComponent(sessionId), messageId: decodeURIComponent(rest.join('/')) }
  } catch {
    return null
  }
}

function urlTransform(url: string): string {
  return safeURL.test(url) || !/^[a-z][a-z0-9+.-]*:/i.test(url) ? url : ''
}

interface Props {
  text: string
  onMessageRef?: (ref: MessageRef) => void
  compact?: boolean
}

function Markdown({ text, onMessageRef, compact }: Props) {
  const components: Components = {
    a({ href = '', children }) {
      const ref = parseMessageRef(href)
      if (ref) {
        return (
          <a
            href={href}
            className="message-ref"
            title="查看原始消息"
            onClick={(event) => {
              event.preventDefault()
              onMessageRef?.(ref)
            }}
          >
            {children}
          </a>
        )
      }
      const external = /^https?:/i.test(href)
      return (
        <a href={href} target={external ? '_blank' : undefined} rel={external ? 'noreferrer noopener' : undefined}>
          {children}
        </a>
      )
    },
    code({ className, children }) {
      const language = /language-(\w+)/.exec(className ?? '')?.[1]
      if (language === 'mermaid' && !compact) {
        return <Mermaid chart={String(children).trim()} />
      }
      return <code className={className}>{children as ReactNode}</code>
    },
    pre({ node, children }) {
      const code = node?.children[0]
      const classes = code?.type === 'element' ? code.properties?.className : undefined
      if (!compact && Array.isArray(classes) && classes.includes('language-mermaid')) {
        return <>{children}</>
      }
      return <pre className="code-block">{children}</pre>
    },
    table({ children }) {
      return (
        <div className="table-scroll">
          <table>{children}</table>
        </div>
      )
    },
  }
  return (
    <div className={compact ? 'markdown compact' : 'markdown'}>
      <ReactMarkdown remarkPlugins={[remarkGfm, remarkCallouts]} components={components} urlTransform={urlTransform}>
        {text}
      </ReactMarkdown>
    </div>
  )
}

export default memo(Markdown)
