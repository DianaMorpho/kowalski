// Comments find the words they quote in the rendered notes the way a W3C TextQuoteSelector does: by the quoted words,
// with the words right before and after them telling repeated words apart. Matching leaves out every whitespace
// character, so words found again across inline tags, list items or table cells, and context the server trimmed, still
// match.

export interface TextQuote {
  quote: string
  prefix?: string
  suffix?: string
}

// CompactRange is a range of the notes' visible text with every whitespace character left out.
export interface CompactRange {
  start: number
  end: number
}

// QuoteDraft is the words the user selected to comment on, with the words around them and where they are.
export interface QuoteDraft extends TextQuote {
  prefix: string
  suffix: string
  range: CompactRange
}

export interface Highlight {
  key: string
  range: CompactRange
}

export const highlightClass = 'comment-highlight'
export const draftKey = 'draft'
// contextChars is how many characters of the words around a selection a comment keeps on each side, whitespace aside.
export const contextChars = 40

const skipSelector = '.mermaid, .mermaid-error, svg'
const blockSelector = 'p, li, td, th, h1, h2, h3, h4, h5, h6, pre, blockquote, dt, dd, div'
const whitespace = /\s/

export interface TextIndex {
  root: Element
  nodes: Text[]
  // text is the visible text without whitespace; its i-th character is at offsetAt[i] of nodes[nodeAt[i]].
  text: string
  nodeAt: number[]
  offsetAt: number[]
  // nodeStart[n] is where the characters of nodes[n] start in text.
  nodeStart: number[]
}

export function compact(text: string): string {
  return text.replace(/\s+/g, '')
}

function collapse(text: string): string {
  return text.replace(/\s+/g, ' ').trim()
}

// indexText reads the visible text under root, leaving out Mermaid diagrams.
export function indexText(root: Element): TextIndex {
  const nodes: Text[] = []
  const chars: string[] = []
  const nodeAt: number[] = []
  const offsetAt: number[] = []
  const nodeStart: number[] = []
  const walker = root.ownerDocument.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node as Text
    if (text.parentElement?.closest(skipSelector)) continue
    const n = nodes.push(text) - 1
    nodeStart.push(chars.length)
    const data = text.data
    for (let i = 0; i < data.length; i++) {
      if (whitespace.test(data[i])) continue
      chars.push(data[i])
      nodeAt.push(n)
      offsetAt.push(i)
    }
  }
  return { root, nodes, text: chars.join(''), nodeAt, offsetAt, nodeStart }
}

function commonSuffixLength(text: string, suffix: string): number {
  let n = 0
  while (n < text.length && n < suffix.length && text[text.length - 1 - n] === suffix[suffix.length - 1 - n]) n++
  return n
}

function commonPrefixLength(text: string, prefix: string): number {
  let n = 0
  while (n < text.length && n < prefix.length && text[n] === prefix[n]) n++
  return n
}

// findQuote finds the quoted words: first where the words before and after both match, then where one of them does,
// then the first place; among equals, the place whose surrounding words match the most characters, then the earliest.
export function findQuote(index: TextIndex, selector: TextQuote): CompactRange | null {
  const quote = compact(selector.quote)
  if (!quote) return null
  const prefix = compact(selector.prefix ?? '')
  const suffix = compact(selector.suffix ?? '')
  let best: CompactRange | null = null
  let bestScore = -1
  for (let start = index.text.indexOf(quote); start >= 0; start = index.text.indexOf(quote, start + 1)) {
    const end = start + quote.length
    const before = commonSuffixLength(index.text.slice(Math.max(0, start - prefix.length), start), prefix)
    const after = commonPrefixLength(index.text.slice(end, end + suffix.length), suffix)
    const tier = (before === prefix.length ? 1 : 0) + (after === suffix.length ? 1 : 0)
    const score = tier * 10000 + before + after
    if (score > bestScore) {
      best = { start, end }
      bestScore = score
    }
  }
  return best
}

interface Segment {
  node: Text
  start: number
  end: number
}

function segmentsOf(index: TextIndex, range: CompactRange): Segment[] {
  const segments: Segment[] = []
  for (let i = Math.max(0, range.start); i < Math.min(range.end, index.text.length); i++) {
    const node = index.nodes[index.nodeAt[i]]
    const last = segments[segments.length - 1]
    if (last?.node === node) {
      last.end = index.offsetAt[i] + 1
    } else {
      segments.push({ node, start: index.offsetAt[i], end: index.offsetAt[i] + 1 })
    }
  }
  // the whitespace at the inner edges of the pieces is inside the quote too, so the marks read as one
  segments.forEach((segment, i) => {
    if (i > 0) segment.start = 0
    if (i < segments.length - 1) segment.end = segment.node.length
  })
  return segments
}

function blockOf(node: Node): Element | null {
  return node.parentElement?.closest(blockSelector) ?? null
}

// textOf gives the words of the range as they read, one space wherever whitespace or a block boundary was.
export function textOf(index: TextIndex, range: CompactRange): string {
  let text = ''
  let previous = -1
  for (let i = Math.max(0, range.start); i < Math.min(range.end, index.text.length); i++) {
    if (previous >= 0) {
      const [prevNode, node] = [index.nodeAt[previous], index.nodeAt[i]]
      if (prevNode === node) {
        text += index.nodes[node].data.slice(index.offsetAt[previous] + 1, index.offsetAt[i])
      } else {
        const tail = index.nodes[prevNode].data.slice(index.offsetAt[previous] + 1)
        const head = index.nodes[node].data.slice(0, index.offsetAt[i])
        const apart = node - prevNode > 1 || whitespace.test(tail + head) || blockOf(index.nodes[prevNode]) !== blockOf(index.nodes[node])
        if (apart) text += ' '
      }
    }
    text += index.text[i]
    previous = i
  }
  return collapse(text)
}

// compactOffset counts the characters of the index before a boundary point, such as an end of a selection.
export function compactOffset(index: TextIndex, container: Node, offset: number): number {
  const point = index.root.ownerDocument.createRange()
  point.setStart(container, offset)
  for (let n = 0; n < index.nodes.length; n++) {
    const node = index.nodes[n]
    if (node === container) return index.nodeStart[n] + compact(node.data.slice(0, offset)).length
    if (point.comparePoint(node, 0) > 0) return index.nodeStart[n]
  }
  return index.text.length
}

// quoteSelection turns the part of a selection inside the index's root into the quoted words, the words around them
// and their place, or null when it selects no visible words there.
export function quoteSelection(index: TextIndex, range: Range): QuoteDraft | null {
  if (!range.intersectsNode(index.root)) return null
  const start = compactOffset(index, range.startContainer, range.startOffset)
  const end = compactOffset(index, range.endContainer, range.endOffset)
  if (end <= start) return null
  const quote = textOf(index, { start, end })
  const prefix = textOf(index, { start: Math.max(0, start - contextChars), end: start })
  const suffix = textOf(index, { start: end, end: end + contextChars })
  return { quote, prefix, suffix, range: { start, end } }
}

function wrap(text: Text, keys: string[]) {
  const mark = text.ownerDocument.createElement('mark')
  mark.className = highlightClass
  mark.dataset.commentKeys = keys.join(' ')
  if (keys.filter((key) => key !== draftKey).length > 1) mark.classList.add('stacked')
  if (keys.includes(draftKey)) mark.classList.add('draft')
  text.parentNode?.insertBefore(mark, text)
  mark.appendChild(text)
}

// applyHighlights wraps each highlighted range in marks; where ranges overlap, one mark carries every key.
export function applyHighlights(index: TextIndex, highlights: Highlight[]) {
  const spanMap = new Map<Text, (Segment & { key: string })[]>()
  for (const highlight of highlights) {
    for (const segment of segmentsOf(index, highlight.range)) {
      const spans = spanMap.get(segment.node) ?? []
      spans.push({ ...segment, key: highlight.key })
      spanMap.set(segment.node, spans)
    }
  }
  for (const [node, spans] of spanMap) {
    const cuts = [...new Set(spans.flatMap((span) => [span.start, span.end]))].sort((a, b) => a - b)
    const pieces: { start: number; end: number; keys: string[] }[] = []
    for (let i = 0; i + 1 < cuts.length; i++) {
      const [start, end] = [cuts[i], cuts[i + 1]]
      const keys = spans.filter((span) => span.start <= start && span.end >= end).map((span) => span.key)
      if (keys.length > 0) pieces.push({ start, end, keys })
    }
    // wrap from the right, so the offsets of the pieces to the left stay valid
    for (const piece of pieces.reverse()) {
      if (piece.end < node.length) node.splitText(piece.end)
      wrap(piece.start > 0 ? node.splitText(piece.start) : node, piece.keys)
    }
  }
}

// clearHighlights takes the marks out again, leaving the text as it was.
export function clearHighlights(root: Element) {
  for (const mark of Array.from(root.querySelectorAll(`mark.${highlightClass}`))) {
    const parent = mark.parentNode
    if (!parent) continue
    while (mark.firstChild) parent.insertBefore(mark.firstChild, mark)
    parent.removeChild(mark)
    parent.normalize()
  }
}

export function markKeys(mark: Element): string[] {
  return (mark as HTMLElement).dataset.commentKeys?.split(' ').filter(Boolean) ?? []
}

export function marksOf(root: Element, key: string): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(`mark.${highlightClass}`)).filter((mark) => markKeys(mark).includes(key))
}

function headingText(title: string): string {
  return compact(title.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/[*_`~#]/g, ''))
}

// findHeading finds the heading a `> [!kowalski]` callout sat under.
export function findHeading(root: Element, title: string): HTMLElement | null {
  const wanted = headingText(title)
  if (!wanted) return null
  const headings = Array.from(root.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6'))
  return headings.find((heading) => headingText(heading.textContent ?? '') === wanted) ?? null
}
