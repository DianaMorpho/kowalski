import { beforeEach, describe, expect, it } from 'vitest'
import {
  applyHighlights,
  clearHighlights,
  draftKey,
  findHeading,
  findQuote,
  indexText,
  markKeys,
  quoteSelection,
  type Highlight,
  type TextQuote,
} from './anchor'

let root: HTMLElement

function render(html: string): HTMLElement {
  root = document.createElement('div')
  root.className = 'markdown'
  root.innerHTML = html
  document.body.replaceChildren(root)
  return root
}

// highlight anchors each quote under the key of its position, and returns the keys it could not anchor.
function highlight(quotes: TextQuote[]): string[] {
  const index = indexText(root)
  const highlights: Highlight[] = []
  const detached: string[] = []
  quotes.forEach((quote, i) => {
    const range = findQuote(index, quote)
    if (range) highlights.push({ key: String(i + 1), range })
    else detached.push(String(i + 1))
  })
  applyHighlights(index, highlights)
  return detached
}

function marks(): { text: string; keys: string[]; stacked: boolean }[] {
  return Array.from(root.querySelectorAll('mark.comment-highlight')).map((mark) => ({
    text: mark.textContent ?? '',
    keys: markKeys(mark),
    stacked: mark.classList.contains('stacked'),
  }))
}

function select(startNode: Node, startOffset: number, endNode: Node, endOffset: number): Range {
  const range = document.createRange()
  range.setStart(startNode, startOffset)
  range.setEnd(endNode, endOffset)
  return range
}

beforeEach(() => {
  document.body.replaceChildren()
})

describe('findQuote and applyHighlights', () => {
  it('when the quote occurs once, marks those words', () => {
    render('<p>值守只列 P0 告警</p>')

    expect(highlight([{ quote: '只列 P0' }])).toEqual([])

    expect(marks()).toEqual([{ text: '只列 P0', keys: ['1'], stacked: false }])
  })

  it('when the quote occurs more than once, marks the place whose words before and after match', () => {
    render('<p>告警 A 要删</p><p>告警 B 要留</p><p>告警 C 要改</p>')

    highlight([
      { quote: '告警', prefix: '要删', suffix: 'B 要留' },
      { quote: '告警', prefix: '要留', suffix: '' },
      { quote: '告警', prefix: '', suffix: 'A' },
    ])

    const paragraphs = Array.from(root.querySelectorAll('p'))
    expect(paragraphs.map((p) => p.querySelector('mark')?.dataset.commentKeys ?? '')).toEqual(['3', '1', '2'])
  })

  it('when only the words before or after match, still prefers that place over the first one', () => {
    render('<p>告警 A 要删</p><p>告警 B 要留</p>')

    highlight([{ quote: '告警', prefix: '笔记改过了', suffix: 'B 要留' }])

    expect(root.querySelectorAll('p')[1].querySelector('mark')?.textContent).toBe('告警')
    expect(root.querySelectorAll('p')[0].querySelector('mark')).toBeNull()
  })

  it('when neither matches, marks the first place, as for an older comment without context', () => {
    render('<p>告警 A</p><p>告警 B</p>')

    highlight([{ quote: '告警' }])

    expect(root.querySelectorAll('p')[0].querySelector('mark')?.textContent).toBe('告警')
  })

  it('when the quote crosses inline tags, marks each text piece and keeps the tags', () => {
    render('<p>先 <strong>加粗</strong> 再 <code>code</code> 后</p>')

    highlight([{ quote: '加粗 再 code' }])

    expect(marks().map((mark) => mark.text)).toEqual(['加粗', ' 再 ', 'code'])
    expect(root.querySelector('strong mark')?.textContent).toBe('加粗')
    expect(root.querySelector('code mark')?.textContent).toBe('code')
  })

  it('when the quote crosses list items or table cells, matches without the line breaks between them', () => {
    render('<ul><li>第一项</li>\n<li>第二项</li></ul><table><tr><td>进行中</td><td>负责人</td></tr></table>')

    highlight([{ quote: '第一项\n第二项' }, { quote: '进行中 负责人' }])

    expect(marks().map((mark) => mark.text)).toEqual(['第一项', '第二项', '进行中', '负责人'])
  })

  it('when two comments quote overlapping words, gives the shared words one stacked mark with both keys', () => {
    render('<p>只列 P0 告警，删掉旧的</p>')

    highlight([{ quote: '只列 P0 告警' }, { quote: 'P0 告警，删掉' }])

    expect(marks()).toEqual([
      { text: '只列 ', keys: ['1'], stacked: false },
      { text: 'P0 告警', keys: ['1', '2'], stacked: true },
      { text: '，删掉', keys: ['2'], stacked: false },
    ])
  })

  it('when the quoted words are gone, anchors nothing and marks nothing', () => {
    render('<p>笔记重写过了</p>')

    expect(highlight([{ quote: '旧的说法', prefix: '前', suffix: '后' }])).toEqual(['1'])

    expect(marks()).toEqual([])
  })

  it('when the words also occur in a Mermaid diagram, leaves the diagram alone', () => {
    render('<div class="mermaid"><svg><text>告警</text></svg></div><p>告警</p>')

    highlight([{ quote: '告警' }])

    expect(root.querySelector('.mermaid mark')).toBeNull()
    expect(root.querySelector('p mark')?.textContent).toBe('告警')
  })

  it('when the highlights are cleared, leaves the text and the tags as they were', () => {
    const html = '<p>先 <strong>加粗</strong> 再 <a href="kowalski://message/s1/m1">[m1]</a> 后</p>'
    render(html)
    highlight([{ quote: '加粗 再 [m1]' }, { quote: '再' }])

    clearHighlights(root)

    expect(root.innerHTML).toBe(html)
    expect(root.querySelector('a')?.getAttribute('href')).toBe('kowalski://message/s1/m1')
  })

  it('when the draft overlaps a comment, marks the shared words as both', () => {
    render('<p>只列 P0 告警</p>')
    const index = indexText(root)

    applyHighlights(index, [
      { key: '1', range: findQuote(index, { quote: '只列 P0' })! },
      { key: draftKey, range: findQuote(index, { quote: 'P0 告警' })! },
    ])

    const shared = Array.from(root.querySelectorAll('mark')).find((mark) => mark.textContent === 'P0')
    expect(markKeys(shared!)).toEqual(['1', draftKey])
    expect(shared!.classList.contains('draft')).toBe(true)
    expect(shared!.classList.contains('stacked')).toBe(false)
  })
})

describe('quoteSelection', () => {
  it('when the selection is inside one paragraph, gives the words and up to 40 characters around them', () => {
    render(`<p>${'甲'.repeat(50)}告警要删${'乙'.repeat(50)}</p>`)
    const text = root.querySelector('p')!.firstChild!

    const draft = quoteSelection(indexText(root), select(text, 50, text, 54))

    expect(draft).toMatchObject({ quote: '告警要删', prefix: '甲'.repeat(40), suffix: '乙'.repeat(40), range: { start: 50, end: 54 } })
  })

  it('when the selection crosses inline tags and list items, reads the words with a space at each boundary', () => {
    render('<ul><li>先 <strong>加粗</strong></li><li>第二项 后</li></ul>')
    const first = root.querySelector('li')!.firstChild!
    const last = root.querySelectorAll('li')[1].firstChild!

    const draft = quoteSelection(indexText(root), select(first, 2, last, 3))

    expect(draft).toMatchObject({ quote: '加粗 第二项', prefix: '先', suffix: '后' })
  })

  it('when the selection ends on an element boundary, such as a whole paragraph, reads up to that boundary', () => {
    render('<p>第一段</p><p>第二段</p>')

    const draft = quoteSelection(indexText(root), select(root, 0, root, 1))

    expect(draft).toMatchObject({ quote: '第一段', prefix: '', suffix: '第二段' })
  })

  it('when the selection starts before the notes and ends inside them, takes the part inside', () => {
    render('<p>第一段</p><p>第二段</p>')
    const before = document.createElement('h1')
    before.textContent = '页面标题'
    document.body.prepend(before)

    const draft = quoteSelection(indexText(root), select(before.firstChild!, 1, root.querySelectorAll('p')[1].firstChild!, 2))

    expect(draft).toMatchObject({ quote: '第一段 第二', prefix: '', suffix: '段', range: { start: 0, end: 5 } })
  })

  it('when the selection holds only whitespace or lies outside the notes, gives nothing', () => {
    render('<p>甲 乙</p>')
    const text = root.querySelector('p')!.firstChild!
    const outside = document.createElement('p')
    outside.textContent = '外面'
    document.body.appendChild(outside)

    expect(quoteSelection(indexText(root), select(text, 1, text, 2))).toBeNull()
    expect(quoteSelection(indexText(root), select(outside.firstChild!, 0, outside.firstChild!, 2))).toBeNull()
  })

  it('when the selected words are quoted, they anchor back to the selection, not an earlier copy', () => {
    render('<p>告警 A</p><p>告警 B</p>')
    const second = root.querySelectorAll('p')[1].firstChild!
    const index = indexText(root)

    const draft = quoteSelection(index, select(second, 0, second, 2))!

    expect(findQuote(index, draft)).toEqual(draft.range)
  })
})

describe('findHeading', () => {
  it('when a callout sat under a heading, finds the heading by its words, ignoring Markdown marks', () => {
    render('<h2>主线一</h2><h3>值守 告警</h3><p>正文</p>')

    expect(findHeading(root, '**值守** 告警')?.tagName).toBe('H3')
    expect(findHeading(root, '没有这一节')).toBeNull()
  })
})
