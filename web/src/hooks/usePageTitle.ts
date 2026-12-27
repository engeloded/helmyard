import { useEffect } from 'react'

/** Names the page in the browser tab. */
export function usePageTitle(title: string): void {
  useEffect(() => {
    document.title = `${title} · Helmyard`
  }, [title])
}
