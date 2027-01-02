import { useEffect } from 'react'
import { tell } from '@/lib/workspace/pane'

/** Names the page in the browser tab. */
export function usePageTitle(title: string): void {
  useEffect(() => {
    document.title = `${title} · SessionBay`
    // The title of the window is that of the pane in use.
    tell({ kind: 'title', title })
  }, [title])
}
