// DiffView colors a unified git diff by line: added, removed, and hunk headers.
export default function DiffView({ diff }: { diff: string }) {
  const lines = diff.split('\n')
  return (
    <pre className="diff">
      {lines.map((line, i) => {
        let kind = ''
        if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('diff ') || line.startsWith('index ')) kind = 'meta'
        else if (line.startsWith('@@')) kind = 'hunk'
        else if (line.startsWith('+')) kind = 'add'
        else if (line.startsWith('-')) kind = 'del'
        return (
          <div key={i} className={`diff-line ${kind}`}>
            {line || ' '}
          </div>
        )
      })}
    </pre>
  )
}
