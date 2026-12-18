import { useCallback, useEffect, useLayoutEffect, useRef, useState, type MouseEvent } from 'react'
import { createPortal } from 'react-dom'
import type { NoteComment } from '../api'
import {
  applyHighlights,
  clearHighlights,
  draftKey,
  findHeading,
  findQuote,
  highlightClass,
  indexText,
  markKeys,
  marksOf,
  quoteSelection,
  type Highlight,
  type QuoteDraft,
  type TextIndex,
} from './anchor'
import Markdown, { type MessageRef } from './Markdown'

// AnchorKind says where a comment points in the notes: words it highlights, a section a `> [!kowalski]` callout sat
// under, words the notes no longer have, or the whole notes.
export type AnchorKind = 'text' | 'section' | 'detached' | 'whole'

// Activation is the comment the user picked in the notes or in the comment list; the other side then shows it.
export interface Activation {
  id: number
  from: 'notes' | 'list'
}

// Draft is words the user selected to comment on, in the notes as they were then.
export interface Draft extends QuoteDraft {
  markdown: string
}

interface Popover {
  draft: Draft
  range: Range
  top: number
  left: number
  below: boolean
}

const popoverHeight = 34
const popoverGap = 8
const popoverMargin = 8
const sectionFlashMillis = 1500

function placePopover(range: Range): Pick<Popover, 'top' | 'left' | 'below'> {
  const rect = range.getBoundingClientRect()
  const below = rect.top - popoverHeight - popoverGap < popoverMargin
  const left = Math.min(Math.max(rect.left + rect.width / 2, 60), window.innerWidth - 60)
  return { top: below ? rect.bottom + popoverGap : rect.top - popoverHeight - popoverGap, left, below }
}

function anchorComments(index: TextIndex, comments: NoteComment[]): [Highlight[], Map<number, AnchorKind>] {
  const highlights: Highlight[] = []
  const kinds = new Map<number, AnchorKind>()
  for (const comment of comments) {
    if (!comment.quote) {
      kinds.set(comment.id, 'whole')
    } else if (comment.source === 'obsidian') {
      kinds.set(comment.id, 'section')
    } else {
      const range = findQuote(index, { quote: comment.quote, prefix: comment.quotePrefix, suffix: comment.quoteSuffix })
      if (range) highlights.push({ key: String(comment.id), range })
      kinds.set(comment.id, range ? 'text' : 'detached')
    }
  }
  return [highlights, kinds]
}

interface Props {
  markdown: string
  comments: NoteComment[]
  draft: Draft | null
  active: Activation | null
  onMessageRef: (ref: MessageRef) => void
  onQuote: (draft: Draft) => void
  onActivate: (activation: Activation) => void
  onAnchors: (kinds: Map<number, AnchorKind>) => void
}

// AnnotatedMarkdown shows the notes with the open comments highlighted where their words are, offers 💬 批注 on
// selected words, and picks a comment when its highlight is clicked.
export default function AnnotatedMarkdown({ markdown, comments, draft, active, onMessageRef, onQuote, onActivate, onAnchors }: Props) {
  const rootRef = useRef<HTMLDivElement>(null)
  const [painted, setPainted] = useState(0)
  const [popover, setPopover] = useState<Popover | null>(null)
  // The marks move React's text nodes, so React must not render the notes again until they change, when the key
  // makes it build them anew: the notes get a message handler that never changes.
  const messageRefHandler = useRef(onMessageRef)
  messageRefHandler.current = onMessageRef
  const openMessageRef = useCallback((ref: MessageRef) => messageRefHandler.current(ref), [])

  useLayoutEffect(() => {
    const root = rootRef.current
    if (!root) return
    clearHighlights(root)
    const index = indexText(root)
    const [highlights, kinds] = anchorComments(index, comments)
    if (draft) {
      const range = draft.markdown === markdown ? draft.range : findQuote(index, draft)
      if (range) highlights.push({ key: draftKey, range })
    }
    applyHighlights(index, highlights)
    onAnchors(kinds)
    setPainted((n) => n + 1)
  }, [markdown, comments, draft, onAnchors])

  useLayoutEffect(() => {
    const root = rootRef.current
    if (!root) return
    for (const mark of Array.from(root.querySelectorAll(`mark.${highlightClass}.active`))) mark.classList.remove('active')
    if (active) for (const mark of marksOf(root, String(active.id))) mark.classList.add('active')
  }, [active, painted])

  // a comment picked in the list scrolls its words, or its section, to the middle of the notes; only a new pick
  // scrolls, not a repaint or a new list of comments
  useEffect(() => {
    const root = rootRef.current
    if (!root || active?.from !== 'list') return
    const target = marksOf(root, String(active.id))[0]
    if (target) {
      target.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
      return
    }
    const comment = comments.find((item) => item.id === active.id)
    const heading = comment?.source === 'obsidian' && comment.quote ? findHeading(root, comment.quote) : null
    if (!heading) return
    heading.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    heading.classList.add('section-flash')
    const timer = window.setTimeout(() => heading.classList.remove('section-flash'), sectionFlashMillis)
    return () => window.clearTimeout(timer)
  }, [active])

  const readSelection = useCallback(() => {
    const root = rootRef.current
    const selection = window.getSelection()
    if (!root || !selection || selection.isCollapsed || selection.rangeCount === 0) {
      setPopover(null)
      return
    }
    const range = selection.getRangeAt(0)
    const quoted = quoteSelection(indexText(root), range)
    if (!quoted) {
      setPopover(null)
      return
    }
    setPopover({ draft: { ...quoted, markdown }, range: range.cloneRange(), ...placePopover(range) })
  }, [markdown])

  // a drag that started in the notes may end outside them, so any mouseup reads the selection
  useEffect(() => {
    const onMouseUp = () => window.setTimeout(readSelection)
    document.addEventListener('mouseup', onMouseUp)
    return () => document.removeEventListener('mouseup', onMouseUp)
  }, [readSelection])

  useEffect(() => {
    if (!popover) return
    const onSelectionChange = () => {
      if (window.getSelection()?.isCollapsed ?? true) setPopover(null)
    }
    const onScroll = () => setPopover((current) => current && { ...current, ...placePopover(current.range) })
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setPopover(null)
    }
    document.addEventListener('selectionchange', onSelectionChange)
    document.addEventListener('keydown', onKeyDown)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onScroll)
    return () => {
      document.removeEventListener('selectionchange', onSelectionChange)
      document.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onScroll)
    }
  }, [popover])

  const onClick = (event: MouseEvent<HTMLDivElement>) => {
    const target = event.target as Element
    // a message link opens its message, also inside a highlight; a drag that ended on a highlight selected words
    if (target.closest('a') || !(window.getSelection()?.isCollapsed ?? true)) return
    const mark = target.closest(`mark.${highlightClass}`)
    if (!mark) return
    const ids = markKeys(mark)
      .filter((key) => key !== draftKey)
      .map(Number)
    if (ids.length === 0) return
    // clicking where comments overlap goes through them in turn
    const at = active ? ids.indexOf(active.id) : -1
    onActivate({ id: ids[(at + 1) % ids.length], from: 'notes' })
  }

  const quote = () => {
    if (!popover) return
    onQuote(popover.draft)
    window.getSelection()?.removeAllRanges()
    setPopover(null)
  }

  return (
    <div
      ref={rootRef}
      className="annotated"
      onClick={onClick}
      onKeyUp={readSelection}
    >
      <Markdown key={markdown} text={markdown} onMessageRef={openMessageRef} />
      {popover &&
        createPortal(
          <div
            className={`selection-popover ${popover.below ? 'below' : ''}`}
            style={{ top: popover.top, left: popover.left }}
            onMouseDown={(event) => event.preventDefault()}
          >
            <button className="btn small" onClick={quote}>
              💬 批注
            </button>
          </div>,
          document.body,
        )}
    </div>
  )
}
