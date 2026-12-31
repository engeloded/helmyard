import { change, get, resolveWsBase } from './client'

export interface BrowserRuntime {
  supported: boolean
  installed: boolean
  usable: boolean
  version?: string
  offered?: string
  reason?: string
  graphics?: 'hardware' | 'software' | 'mixed' | 'unknown'
  graphicsSetup?: 'driver' | 'access' | 'driver_and_access' | 'restart_required'
  job?: { running: boolean; action: string; error?: string }
}

export const getBrowserRuntime = (signal: AbortSignal) => get<BrowserRuntime>('/browser/runtime', { signal })
export const installBrowserRuntime = (version: string) => change<BrowserRuntime>('POST', '/browser/runtime/install', { version })
export const removeBrowserRuntime = () => change<BrowserRuntime>('POST', '/browser/runtime/remove', {})
export const openBrowserStream = (pane: string) => new WebSocket(`${resolveWsBase()}/browser/stream?pane=${pane}`)
export const closeBrowserPane = (pane: string) => change('POST', `/browser/pane/close?pane=${pane}`)

export function devToolsAddress(view: string): string {
  const socket = new URL(`${resolveWsBase()}/browser/inspect`)
  socket.searchParams.set('view', view)
  const frontend = new URL('/api/browser/devtools/front_end/devtools_app.html', window.location.origin)
  frontend.searchParams.set('can_dock', 'true')
  frontend.searchParams.set('dockSide', 'right')
  frontend.searchParams.set(socket.protocol.slice(0, -1), socket.href.replace(/^wss?:\/\//, ''))
  return frontend.href
}

export interface BrowserState {
  kind: 'state'
  url?: string
  title?: string
  view?: string
  back?: boolean
  loading?: boolean
  error?: string
  control: boolean
  secondary?: boolean
  target?: number
}

export interface BrowserApproval {
  kind: 'approve'
  url: string
  origin: string
  addresses: string[]
  canAdd?: boolean
}

export interface BrowserSelection { kind: 'clipboard'; text: string }

export type MouseButton = 'none' | 'left' | 'middle' | 'right' | 'back' | 'forward'
export type BrowserCommand =
  | { kind: 'navigate'; url: string; approve?: boolean; add?: boolean }
  | { kind: 'back' | 'reload' | 'take' | 'return' | 'copy' }
  | { kind: 'resize'; width: number; height: number }
  | {
      kind: 'mouse'; type: 'mousePressed' | 'mouseReleased' | 'mouseMoved' | 'mouseWheel'
      x: number; y: number; button: MouseButton; buttons: number; modifiers: number
      clickCount?: number; deltaX?: number; deltaY?: number
    }
  | { kind: 'key'; type: 'keyDown' | 'rawKeyDown' | 'keyUp'; key: string; code: string; text?: string; modifiers: number }
  | { kind: 'text'; text: string }

export function readBrowserMessage(message: string): BrowserState | BrowserApproval | BrowserSelection | undefined {
  let value: unknown
  try {
    value = JSON.parse(message)
  } catch {
    return
  }
  if (!value || typeof value !== 'object' || !('kind' in value)) return
  if (value.kind === 'state') {
    const state = value as Record<string, unknown>
    return {
      kind: 'state',
      url: typeof state.url === 'string' ? state.url : '',
      title: typeof state.title === 'string' ? state.title : '',
      view: typeof state.view === 'string' ? state.view : '',
      error: typeof state.error === 'string' ? state.error : '',
      control: state.control === true,
      back: state.back === true,
      loading: state.loading === true,
      secondary: state.secondary === true,
      target: typeof state.target === 'number' ? state.target : 0,
    }
  }
  if (value.kind === 'clipboard' && 'text' in value && typeof value.text === 'string') return { kind: 'clipboard', text: value.text }
  if (value.kind === 'approve' && 'url' in value && typeof value.url === 'string' &&
    'origin' in value && typeof value.origin === 'string' && 'addresses' in value &&
    Array.isArray(value.addresses) && value.addresses.every((address: unknown) => typeof address === 'string')) {
    return { kind: 'approve', url: value.url, origin: value.origin, addresses: value.addresses, canAdd: 'canAdd' in value && value.canAdd === true }
  }
}
