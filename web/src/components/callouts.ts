import type { Blockquote, Paragraph, PhrasingContent, Root } from 'mdast'
import { visit } from 'unist-util-visit'

const calloutMarker = /^\[!([\w-]+)\][+-]?[ \t]*/

export const calloutLabels: Record<string, string> = {
  note: '注意',
  info: '信息',
  tip: '提示',
  success: '完成',
  question: '问题',
  warning: '警告',
  danger: '危险',
  bug: '缺陷',
  example: '示例',
  quote: '引用',
  abstract: '摘要',
  todo: '待办',
  kowalski: '给 Kowalski',
}

// splitFirstLine splits the paragraph's inline nodes at its first line break: the first line is the callout's title.
function splitFirstLine(children: PhrasingContent[]): [PhrasingContent[], PhrasingContent[]] {
  const title: PhrasingContent[] = []
  const rest: PhrasingContent[] = []
  let inTitle = true
  for (const child of children) {
    if (!inTitle) {
      rest.push(child)
    } else if (child.type === 'break') {
      inTitle = false
    } else if (child.type === 'text' && child.value.includes('\n')) {
      const at = child.value.indexOf('\n')
      if (at > 0) title.push({ type: 'text', value: child.value.slice(0, at) })
      if (at < child.value.length - 1) rest.push({ type: 'text', value: child.value.slice(at + 1) })
      inTitle = false
    } else {
      title.push(child)
    }
  }
  return [title, rest]
}

// remarkCallouts turns an Obsidian callout, a blockquote that starts with [!type] title, into a div with the classes
// callout and callout-<type> and a title line, so it can be styled like Obsidian draws it.
export function remarkCallouts() {
  return (tree: Root) => {
    visit(tree, 'blockquote', (node: Blockquote) => {
      const first = node.children[0]
      if (first?.type !== 'paragraph') return
      const head = first.children[0]
      if (head?.type !== 'text') return
      const match = calloutMarker.exec(head.value)
      if (!match) return
      const type = match[1].toLowerCase()
      head.value = head.value.slice(match[0].length)
      const [title, rest] = splitFirstLine(first.children)
      const hasTitle = title.some((child) => child.type !== 'text' || child.value.trim() !== '')
      const titleNode: Paragraph = {
        type: 'paragraph',
        data: { hName: 'div', hProperties: { className: ['callout-title'] } },
        children: hasTitle ? title : [{ type: 'text', value: calloutLabels[type] ?? type }],
      }
      const body = rest.length > 0 ? [{ ...first, children: rest }, ...node.children.slice(1)] : node.children.slice(1)
      node.children = [titleNode, ...body]
      node.data = { hName: 'div', hProperties: { className: ['callout', `callout-${type}`], dataCallout: type } }
    })
  }
}
