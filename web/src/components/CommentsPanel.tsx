import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { api, type NewComment, type NoteComment } from '../api'
import { formatAgo } from '../format'
import type { Activation, AnchorKind, Draft } from './AnnotatedMarkdown'
import Markdown, { type MessageRef } from './Markdown'

const sourceLabels: Record<string, string> = {
  dashboard: '网页',
  cli: 'CLI',
  obsidian: 'Obsidian',
}

const anchorLabels: Partial<Record<AnchorKind, { text: string; title: string }>> = {
  section: { text: '小节引用', title: '批注针对这个小节，正文里不高亮' },
  detached: { text: '原文已变更', title: '笔记里已找不到引用的文字，Kowalski 仍会处理这条批注' },
  whole: { text: '整篇', title: '批注针对整篇笔记' },
}

// submitKeys submits on ⌘/Ctrl+Enter and cancels on Esc.
function submitKeys(onSubmit: () => void, onCancel: () => void) {
  return (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
      event.preventDefault()
      onSubmit()
    } else if (event.key === 'Escape') {
      event.preventDefault()
      onCancel()
    }
  }
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

interface ComposerProps {
  quote?: string
  placeholder: string
  syncing: boolean
  onSubmit: (body: string, sync: boolean) => Promise<void>
  onCancel: () => void
}

function Composer({ quote, placeholder, syncing, onSubmit, onCancel }: ComposerProps) {
  const [body, setBody] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const submit = async (sync: boolean) => {
    if (!body.trim() || saving) return
    setSaving(true)
    setError('')
    try {
      await onSubmit(body.trim(), sync)
    } catch (err) {
      setError(errorText(err))
      setSaving(false)
    }
  }
  return (
    <div className="comment composer">
      {quote && <blockquote className="comment-quote">{quote}</blockquote>}
      <textarea
        className="input"
        rows={3}
        autoFocus
        placeholder={placeholder}
        value={body}
        onChange={(event) => setBody(event.target.value)}
        onKeyDown={submitKeys(() => submit(false), onCancel)}
      />
      {error && <div className="notice error">{error}</div>}
      <div className="comment-actions">
        <button className="btn small primary" disabled={!body.trim() || saving} onClick={() => submit(false)} title="⌘/Ctrl + Enter">
          添加批注
        </button>
        <button
          className="btn small"
          disabled={!body.trim() || saving || syncing}
          onClick={() => submit(true)}
          title={syncing ? '笔记正在同步，等这一轮结束' : '添加后立即让 Kowalski 处理'}
        >
          添加并立即同步
        </button>
        <button className="btn small ghost" onClick={onCancel} title="Esc">
          取消
        </button>
      </div>
    </div>
  )
}

type CardMode = 'view' | 'edit' | 'resolve' | 'delete'

interface CardProps {
  comment: NoteComment
  kind?: AnchorKind
  active: boolean
  onActivate: (id: number) => void
  onChanged: () => void
  onMessageRef: (ref: MessageRef) => void
}

function CommentCard({ comment, kind, active, onActivate, onChanged, onMessageRef }: CardProps) {
  const [mode, setMode] = useState<CardMode>('view')
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  // pointing is set while a press focuses the card, so the click picks it and the focus does not pick it again
  const pointing = useRef(false)
  const open = comment.status === 'open'
  const anchor = open && kind ? anchorLabels[kind] : undefined

  const start = (next: CardMode) => {
    setMode(next)
    setText(next === 'edit' ? comment.body : '')
    setError('')
  }
  const run = async (action: () => Promise<unknown>) => {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await action()
      setMode('view')
      onChanged()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }
  const save = () => text.trim() && run(() => api.editComment(comment.id, text.trim()))
  const resolve = () => run(() => api.resolveComment(comment.id, text.trim()))
  const remove = () => run(() => api.deleteComment(comment.id))

  return (
    <div
      className={`comment ${comment.status} ${active ? 'active' : ''}`}
      data-comment-id={comment.id}
      tabIndex={0}
      onMouseDown={() => (pointing.current = true)}
      onClick={(event) => {
        pointing.current = false
        if (!(event.target as Element).closest('button, textarea, a, input')) onActivate(comment.id)
      }}
      onFocus={(event) => {
        if (event.target === event.currentTarget && !pointing.current) onActivate(comment.id)
      }}
    >
      <div className="comment-meta">
        <span className="badge gray">{sourceLabels[comment.source] ?? comment.source}</span>
        <span className="muted small">{formatAgo(comment.createdAt)}</span>
        {anchor && (
          <span className="badge anchor-tag" title={anchor.title}>
            {anchor.text}
          </span>
        )}
        {!open && <span className="badge green">已解决</span>}
      </div>
      {comment.quote && <blockquote className="comment-quote">{comment.quote}</blockquote>}
      {mode === 'edit' ? (
        <textarea
          className="input"
          rows={3}
          autoFocus
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={submitKeys(save, () => setMode('view'))}
        />
      ) : (
        <div className="comment-body">{comment.body}</div>
      )}
      {comment.reply && (
        <div className="comment-reply">
          <span className="label">回复</span>
          <Markdown text={comment.reply} compact onMessageRef={onMessageRef} />
        </div>
      )}
      {mode === 'resolve' && (
        <textarea
          className="input"
          rows={2}
          autoFocus
          placeholder="回复（可选）：为什么不用改了"
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={submitKeys(resolve, () => setMode('view'))}
        />
      )}
      {mode === 'delete' && <div className="comment-confirm">删除这条批注？删除后 Kowalski 不会再处理它。</div>}
      {error && <div className="notice error">{error}</div>}
      {open && (
        <div className="comment-actions">
          {mode === 'view' && (
            <>
              <button className="btn small ghost" onClick={() => start('edit')}>
                编辑
              </button>
              <button className="btn small ghost" onClick={() => start('delete')}>
                删除
              </button>
              <button className="btn small ghost push" onClick={() => start('resolve')}>
                标记已解决
              </button>
            </>
          )}
          {mode === 'edit' && (
            <button className="btn small primary" disabled={busy || !text.trim()} onClick={save} title="⌘/Ctrl + Enter">
              保存
            </button>
          )}
          {mode === 'resolve' && (
            <button className="btn small primary" disabled={busy} onClick={resolve} title="⌘/Ctrl + Enter">
              确认解决
            </button>
          )}
          {mode === 'delete' && (
            <button className="btn small danger" disabled={busy} onClick={remove}>
              删除
            </button>
          )}
          {mode !== 'view' && (
            <button className="btn small ghost" disabled={busy} onClick={() => setMode('view')}>
              取消
            </button>
          )}
        </div>
      )}
    </div>
  )
}

interface Props {
  direction: string
  version: number
  openComments: NoteComment[]
  anchorKinds: Map<number, AnchorKind>
  draft: Draft | null
  active: Activation | null
  syncing: boolean
  onDraftDone: () => void
  onChanged: () => void
  onSync: () => void
  onActivate: (activation: Activation) => void
  onMessageRef: (ref: MessageRef) => void
}

// CommentsPanel lists the comments on the notes, adds one on selected words or the whole notes, and edits, deletes
// or resolves an open one in place.
export default function CommentsPanel(props: Props) {
  const { direction, version, openComments, anchorKinds, draft, active, syncing } = props
  const [showResolved, setShowResolved] = useState(false)
  const [allComments, setAllComments] = useState<NoteComment[]>([])
  const [composingWhole, setComposingWhole] = useState(false)
  const [error, setError] = useState('')
  const listRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!showResolved) return
    api
      .comments(direction, true)
      .then(setAllComments)
      .catch((err: Error) => setError(err.message))
  }, [direction, showResolved, version, openComments])

  // a comment picked in the notes scrolls its card into view
  useEffect(() => {
    if (active?.from !== 'notes') return
    listRef.current?.querySelector(`[data-comment-id="${active.id}"]`)?.scrollIntoView?.({ behavior: 'smooth', block: 'nearest' })
  }, [active])

  const add = async (comment: NewComment, sync: boolean) => {
    await api.addComment(direction, comment)
    props.onChanged()
    if (sync) props.onSync()
  }

  const shown = showResolved ? allComments : openComments
  return (
    <aside className="comments">
      <div className="side-head">
        <div className="side-title">批注</div>
        <div className="segmented small">
          <button className={!showResolved ? 'active' : ''} onClick={() => setShowResolved(false)}>
            未结
          </button>
          <button className={showResolved ? 'active' : ''} onClick={() => setShowResolved(true)}>
            全部
          </button>
        </div>
      </div>
      {draft && (
        <Composer
          key={`${draft.range.start}-${draft.range.end}-${draft.quote}`}
          quote={draft.quote}
          placeholder="告诉 Kowalski 这里怎么改"
          syncing={syncing}
          onSubmit={async (body, sync) => {
            await add({ quote: draft.quote, quotePrefix: draft.prefix, quoteSuffix: draft.suffix, body }, sync)
            props.onDraftDone()
          }}
          onCancel={props.onDraftDone}
        />
      )}
      {composingWhole ? (
        <Composer
          placeholder="对整篇笔记的批注，比如写法或结构"
          syncing={syncing}
          onSubmit={async (body, sync) => {
            await add({ body }, sync)
            setComposingWhole(false)
          }}
          onCancel={() => setComposingWhole(false)}
        />
      ) : (
        <div className="comments-toolbar">
          <button className="btn small" onClick={() => setComposingWhole(true)}>
            + 整篇批注
          </button>
          <span className="muted small">{draft ? '' : '在正文里选中文字可以划词批注'}</span>
        </div>
      )}
      {syncing && <div className="notice small">正在同步笔记，Kowalski 会处理未结批注…</div>}
      {error && <div className="notice error">{error}</div>}
      <div className="comment-list" ref={listRef}>
        {shown.length === 0 && <div className="muted pad small">{showResolved ? '没有批注' : '没有未结批注'}</div>}
        {shown.map((comment) => (
          <CommentCard
            key={comment.id}
            comment={comment}
            kind={anchorKinds.get(comment.id)}
            active={active?.id === comment.id}
            onActivate={(id) => props.onActivate({ id, from: 'list' })}
            onChanged={props.onChanged}
            onMessageRef={props.onMessageRef}
          />
        ))}
      </div>
    </aside>
  )
}
