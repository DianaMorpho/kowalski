import { useState } from 'react'

// NotifyState is off until the user turns desktop notifications on and the browser allows them; denied when the
// browser refuses them, which only the browser's site settings can undo.
export type NotifyState = 'unsupported' | 'denied' | 'off' | 'on'

const storageKey = 'kowalski-desktop-notify'

function readStored(): boolean {
  try {
    return localStorage.getItem(storageKey) === 'on'
  } catch {
    return false
  }
}

function store(on: boolean) {
  try {
    localStorage.setItem(storageKey, on ? 'on' : 'off')
  } catch {
    // the choice still applies for this visit
  }
}

function supported(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window
}

// useDesktopNotify keeps whether the page shows the browser's own notifications, asking the browser for permission
// the first time the user turns them on.
export function useDesktopNotify(): [NotifyState, () => Promise<void>] {
  const [enabled, setEnabled] = useState(readStored)
  const [permission, setPermission] = useState<NotificationPermission>(() => (supported() ? Notification.permission : 'denied'))

  let state: NotifyState = 'off'
  if (!supported()) state = 'unsupported'
  else if (permission === 'denied') state = 'denied'
  else if (enabled && permission === 'granted') state = 'on'

  const toggle = async () => {
    if (!supported()) return
    if (state === 'on') {
      setEnabled(false)
      store(false)
      return
    }
    let next = Notification.permission
    if (next === 'default') next = await Notification.requestPermission()
    setPermission(next)
    if (next === 'granted') {
      setEnabled(true)
      store(true)
    }
  }
  return [state, toggle]
}

// showUrgentNotification shows one notification for the urgent items, replacing the one before; clicking it brings the
// dashboard forward.
export function showUrgentNotification(count: number, headline: string, onClick: () => void) {
  if (!supported() || Notification.permission !== 'granted') return
  const notification = new Notification(`Kowalski：${count} 件紧急事项待处理`, {
    body: headline,
    tag: 'kowalski-urgent',
  })
  notification.onclick = () => {
    window.focus()
    onClick()
    notification.close()
  }
}

export const notifyLabels: Record<NotifyState, { icon: string; title: string }> = {
  on: { icon: '🔔', title: '桌面通知已开：有紧急事项时弹系统通知。点击关闭' },
  off: { icon: '🔕', title: '桌面通知已关。点击开启（首次会请求浏览器授权）' },
  denied: { icon: '🔕', title: '浏览器拒绝了通知：在浏览器的网站设置里允许本站通知后再开启' },
  unsupported: { icon: '🔕', title: '这个浏览器不支持桌面通知' },
}
