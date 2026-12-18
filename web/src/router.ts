import { useEffect, useState } from 'react'

export type Route =
  | { view: 'queue' }
  | { view: 'notes'; direction?: string }
  | { view: 'sessions' }
  | { view: 'usage' }
  | { view: 'worklog' }
  | { view: 'health' }

export function parseRoute(pathname: string): Route {
  const parts = pathname.split('/').filter(Boolean).map(decodeURIComponent)
  switch (parts[0]) {
    case 'notes':
      return { view: 'notes', direction: parts[1] }
    case 'sessions':
      return { view: 'sessions' }
    case 'usage':
      return { view: 'usage' }
    case 'worklog':
      return { view: 'worklog' }
    case 'health':
      return { view: 'health' }
    default:
      return { view: 'queue' }
  }
}

export function routePath(route: Route): string {
  switch (route.view) {
    case 'notes':
      return route.direction ? `/notes/${encodeURIComponent(route.direction)}` : '/notes'
    case 'queue':
      return '/'
    default:
      return `/${route.view}`
  }
}

export function navigate(route: Route) {
  const path = routePath(route)
  if (path !== window.location.pathname) {
    window.history.pushState(null, '', path)
    window.dispatchEvent(new PopStateEvent('popstate'))
  }
}

export function useRoute(): Route {
  const [route, setRoute] = useState(() => parseRoute(window.location.pathname))
  useEffect(() => {
    const update = () => setRoute(parseRoute(window.location.pathname))
    window.addEventListener('popstate', update)
    return () => window.removeEventListener('popstate', update)
  }, [])
  return route
}
