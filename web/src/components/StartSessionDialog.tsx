import { useEffect, useState } from 'react'
import { api, type Bot, type StartedSession } from '../api'

interface Props {
  direction: string
  onClose: () => void
  onStarted: (session: StartedSession) => void
}

// StartSessionDialog starts a headless session of a bot in a working directory on a task. Kowalski tells the session
// the direction and its notes in the first turn, and assigns the session to the direction.
export default function StartSessionDialog({ direction, onClose, onStarted }: Props) {
  const [bots, setBots] = useState<Bot[] | null>(null)
  const [botAppId, setBotAppId] = useState('')
  const [workingDir, setWorkingDir] = useState('')
  const [title, setTitle] = useState('')
  const [prompt, setPrompt] = useState('')
  const [error, setError] = useState('')
  const [starting, setStarting] = useState(false)

  useEffect(() => {
    api
      .bots()
      .then((list) => {
        setBots(list)
        if (list.length > 0) {
          setBotAppId(list[0].botAppId)
          setWorkingDir(list[0].workingDirs[0] ?? '')
        }
      })
      .catch((err: Error) => setError(`读不到 bot 列表：${err.message}`))
  }, [])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => event.key === 'Escape' && !starting && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose, starting])

  const bot = bots?.find((item) => item.botAppId === botAppId)

  const chooseBot = (appId: string) => {
    setBotAppId(appId)
    const dirs = bots?.find((item) => item.botAppId === appId)?.workingDirs ?? []
    if (!workingDir || !dirs.includes(workingDir)) setWorkingDir(dirs[0] ?? '')
  }

  const submit = async () => {
    setStarting(true)
    setError('')
    try {
      onStarted(await api.startSession(direction, { botAppId, workingDir: workingDir.trim(), title: title.trim(), prompt }))
    } catch (err) {
      setError((err as Error).message)
      setStarting(false)
    }
  }

  return (
    <>
      <div className="drawer-backdrop" onClick={() => !starting && onClose()} />
      <div className="dialog card" role="dialog" aria-label="拉起新会话">
        <header className="dialog-header">
          <div>
            <div className="drawer-title">在「{direction}」拉起新会话</div>
            <div className="muted small">本地 headless 会话，不进聊天群；首轮会带上方向描述和方向笔记路径，建好后自动归属这个方向。</div>
          </div>
          <button className="btn ghost" onClick={onClose} disabled={starting} aria-label="关闭">
            ✕
          </button>
        </header>
        <form
          className="form dialog-body"
          onSubmit={(event) => {
            event.preventDefault()
            submit()
          }}
        >
          <label className="field">
            <span className="field-label">Bot</span>
            <select className="select" value={botAppId} onChange={(event) => chooseBot(event.target.value)} disabled={!bots?.length}>
              {!bots && <option value="">加载中…</option>}
              {bots?.length === 0 && <option value="">botmux 没有列出 bot</option>}
              {bots?.map((item) => (
                <option key={item.botAppId} value={item.botAppId}>
                  {item.botName}
                  {item.cli ? ` · ${item.cli}` : ''}
                </option>
              ))}
            </select>
          </label>
          <label className="field">
            <span className="field-label">工作目录</span>
            <input
              className="input mono"
              list="start-session-dirs"
              placeholder="绝对路径，可从下拉选择最近用过的目录"
              value={workingDir}
              onChange={(event) => setWorkingDir(event.target.value)}
            />
            <datalist id="start-session-dirs">
              {bot?.workingDirs.map((dir) => <option key={dir} value={dir} />)}
            </datalist>
          </label>
          <label className="field">
            <span className="field-label">会话标题</span>
            <input className="input" placeholder="留空则取任务说明的第一行" value={title} onChange={(event) => setTitle(event.target.value)} />
          </label>
          <label className="field">
            <span className="field-label">任务说明</span>
            <textarea
              className="input"
              rows={6}
              placeholder="要这个会话做什么"
              value={prompt}
              onChange={(event) => setPrompt(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
                  event.preventDefault()
                  submit()
                }
              }}
            />
          </label>
          {error && <div className="notice error">{error}</div>}
          <div className="dialog-actions">
            <span className="spacer" />
            <button className="btn ghost" type="button" onClick={onClose} disabled={starting}>
              取消
            </button>
            <button className="btn primary" type="submit" disabled={starting || !botAppId || !workingDir.trim() || !prompt.trim()}>
              {starting ? '拉起中…' : '拉起会话'}
            </button>
          </div>
        </form>
      </div>
    </>
  )
}
