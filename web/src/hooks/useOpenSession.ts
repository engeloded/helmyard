import { useRouterState } from '@tanstack/react-router'

/** The session of a page's address, in the words of its row. */
export function openSessionOf(pathname: string): string | undefined {
  const ref = /^\/sessions\/([^/]+)\/?$/.exec(pathname)?.[1]
  return ref && decodeURIComponent(ref)
}

export const useOpenSession = () => useRouterState({ select: (s) => openSessionOf(s.location.pathname) })
