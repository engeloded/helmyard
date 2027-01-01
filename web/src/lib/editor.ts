import { folderName } from './folderName'

/** The daemon serves VS Code at this path of its own address (internal/api/editor.go). */
export const editorPath = '/vscode/'

export interface EditorFile {
  /** Absolute, on the daemon's host. */
  file: string
  line?: number
}

/** editorUrl opens the editor on a folder of the daemon's host, and a file of it if one is given:
 *  VS Code takes what to open from the payload of its address. */
export const editorUrl = (folder?: string, open?: EditorFile) => {
  const query = new URLSearchParams(folder ? { folder } : {})
  if (open) {
    const uri = `vscode-remote://${window.location.host}${encodeURI(open.file).replace(/[?#]/g, encodeURIComponent)}`
    const payload = [['openFile', open.line ? `${uri}:${open.line}` : uri], ...(open.line ? [['gotoLineMode', 'true']] : [])]
    query.set('payload', JSON.stringify(payload))
  }
  return query.size ? `${editorPath}?${query}` : editorPath
}

export interface EditorSearch {
  folder?: string
  /** The session whose folder is looked up before the editor opens; `folder` counts if that fails. */
  session?: string
  /** A file to open, and the line to show. */
  file?: string
  line?: number
}

/** editorPagePath is the app's own page of the editor on a folder. */
export const editorPagePath = (folder?: string, session?: string) => {
  const query = new URLSearchParams({ ...(folder && { folder }), ...(session && { session }) }).toString()
  return query ? `/editor?${query}` : '/editor'
}

/** What the editor opens for a session. The session is named, so that its folder is looked up again
 *  on the click: a worktree can have been removed since. `found`, or until it is known the
 *  session's own, counts if that fails. */
export const editorTarget = (session: { id: string; cwd: string }, found?: string): EditorSearch => ({ folder: found ?? session.cwd, session: session.id })

/** The name of the folder that the editor opens, where that is not the session's own. */
export function editorElsewhere(cwd: string, found?: string): string | undefined {
  if (!found || found === cwd) return undefined
  const name = folderName(found)
  return name === folderName(cwd) ? found.split('/').filter(Boolean).slice(-2).join('/') : name
}

/** Anything but an absolute path counts as none; the keys are given then too, or the router keeps
 *  the values as they stand in the address. */
export const parseEditorSearch = (raw: Record<string, unknown>): EditorSearch => ({
  folder: typeof raw.folder === 'string' && raw.folder.startsWith('/') ? raw.folder : undefined,
  session: typeof raw.session === 'string' && /^[\w-]+$/.test(raw.session) ? raw.session : undefined,
  file: typeof raw.file === 'string' && raw.file.startsWith('/') ? raw.file : undefined,
  line: Number.isInteger(Number(raw.line)) && Number(raw.line) > 0 ? Number(raw.line) : undefined,
})
