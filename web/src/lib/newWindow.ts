import type { Healthz } from '@/api/types'
import { editorPagePath } from './editor'
import { useIsMobile } from './useIsMobile'

/** Opens a page of the app beside this one. An installed app gets another app window for an address in
 *  its scope; a browser tab gets another tab. */
export const openInNewWindow = (path: string) => void window.open(path, '_blank', 'noopener')

/** A phone shows one window at a time, and an installed app on an iPhone can open no other. */
export const useNewWindows = () => !useIsMobile()

/** The windows that need no session: the app's home, and the editor on the daemon's usual folder. */
export const appWindows = (healthz?: Healthz | null) => [
  { name: 'SessionBay', path: '/' },
  ...(healthz?.editor?.installed ? [{ name: 'Editor', path: editorPagePath(healthz.default_cwd) }] : []),
]
