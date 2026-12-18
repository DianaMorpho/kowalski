import { useEffect, useRef, useState } from 'react'

type MermaidAPI = typeof import('mermaid')['default']

let loaded: Promise<MermaidAPI> | null = null
let initializedTheme = ''
let renderCount = 0

function loadMermaid(): Promise<MermaidAPI> {
  loaded ??= import('mermaid').then((module) => module.default)
  return loaded
}

// Mermaid draws a ```mermaid block; mermaid itself loads only when a page first has one.
export default function Mermaid({ chart }: { chart: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [error, setError] = useState('')
  const theme = document.documentElement.dataset.theme === 'dark' ? 'dark' : 'neutral'

  useEffect(() => {
    let cancelled = false
    loadMermaid()
      .then(async (mermaid) => {
        if (initializedTheme !== theme) {
          mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', theme, fontFamily: 'inherit' })
          initializedTheme = theme
        }
        const { svg } = await mermaid.render(`kow-mermaid-${++renderCount}`, chart)
        if (!cancelled && ref.current) {
          ref.current.innerHTML = svg
          setError('')
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err))
      })
    return () => {
      cancelled = true
    }
  }, [chart, theme])

  if (error) {
    return (
      <div className="mermaid-error">
        <div className="muted">Mermaid 图无法渲染：{error}</div>
        <pre>
          <code>{chart}</code>
        </pre>
      </div>
    )
  }
  return <div className="mermaid" ref={ref} />
}
