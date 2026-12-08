import { useEffect } from 'react'
import { useLocation } from 'react-router-dom'

/**
 * Night Watch · Graphite (brand v1.1) is rolled out page by page. Only these
 * routes use it for now; every other page keeps the Buku Jaga look. The class
 * goes on <html> so portals (modals, popovers, toasts) follow the page.
 */
export const GRAPHITE_ROUTES = ['/', '/patrol'] as const

export function isGraphiteRoute(pathname: string): boolean {
  return GRAPHITE_ROUTES.some((r) => (r === '/' ? pathname === '/' : pathname === r || pathname.startsWith(`${r}/`)))
}

/** True on a Graphite page; keeps `html.theme-graphite` in step with the route. */
export function useGraphite(): boolean {
  const { pathname } = useLocation()
  const on = isGraphiteRoute(pathname)
  useEffect(() => {
    document.documentElement.classList.toggle('theme-graphite', on)
  }, [on])
  return on
}
