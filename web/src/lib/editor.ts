/** The daemon serves VS Code at this path of its own address (internal/api/editor.go). */
export const editorPath = '/vscode/'

/** editorUrl opens the editor on a folder of the daemon's host. */
export const editorUrl = (folder?: string) => (folder ? `${editorPath}?${new URLSearchParams({ folder })}` : editorPath)

/** editorPagePath is the app's own page of the editor on a folder. */
export const editorPagePath = (folder?: string) => (folder ? `/editor?${new URLSearchParams({ folder })}` : '/editor')

/** Anything but an absolute path counts as none; the key is given then too, or the router keeps
 *  the value as it stands in the address. */
export const parseEditorSearch = (raw: Record<string, unknown>): { folder?: string } => ({
  folder: typeof raw.folder === 'string' && raw.folder.startsWith('/') ? raw.folder : undefined,
})
