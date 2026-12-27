// The one way to the system clipboard. Browsers offer the asynchronous API only on a secure
// page, and may refuse it even there, so all functions tell when they did not work.

/** Puts text on the clipboard, and tells whether it is there. Call it from a user's gesture. */
export async function writeClipboardText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return copyByCommand(text)
  }
}

/** Puts a text there that is still loading, and tells whether it is there. Safari takes it only
 *  within the gesture, so the clipboard gets the promise of it. */
export async function writeClipboardLater(text: Promise<string>): Promise<boolean> {
  try {
    const blob = () => text.then((loaded) => new Blob([loaded], { type: 'text/plain' }))
    await navigator.clipboard.write([new ClipboardItem({ 'text/plain': blob() })])
    return true
  } catch {
    return false
  }
}

/** What can be pasted: text, or photos where there is no text. */
export interface PasteContent {
  text: string
  photos: File[]
}

/** What a paste or a drop brings. A copied table or a piece of a page also comes with a picture
 *  of itself, so text goes first. But a Mac gives a file copied in Finder its name as text. */
export function pasteContent(data: DataTransfer): PasteContent {
  const text = data.getData('text/plain')
  const files = Array.from(data.files)
  const photos = files.filter((file) => file.type.startsWith('image/'))
  if (photos.length > 0 && (!text || isNamesOf(files, text))) return { text: '', photos }
  return { text, photos: [] }
}

function isNamesOf(files: File[], text: string): boolean {
  // A Mac may write an accent as a character of its own in one of them.
  const sorted = (names: string[]) => names.map((name) => name.normalize()).sort().join('\n')
  return sorted(text.split(/[\r\n]+/).filter(Boolean)) === sorted(files.map(({ name }) => name))
}

/** Reads the clipboard, or gives null where the browser does not let the page read it. */
export async function readClipboard(): Promise<PasteContent | null> {
  try {
    const items = await navigator.clipboard.read()
    const read = (pick: (type: string) => boolean) =>
      Promise.all(items.flatMap((item) => item.types.filter(pick).slice(0, 1).map((type) => item.getType(type))))
    const texts = await read((type) => type === 'text/plain')
    const text = (await Promise.all(texts.map((blob) => blob.text()))).join('\n')
    if (text) return { text, photos: [] }
    const pictures = await read((type) => type.startsWith('image/'))
    return { text, photos: pictures.map((blob) => new File([blob], 'clipboard', { type: blob.type })) }
  } catch {
    return null
  }
}

/** Copies as the browser's own Copy does, which also works on a page without TLS. It selects
 *  the text without moving the focus, which a dialog would take back. */
function copyByCommand(text: string): boolean {
  const selection = document.getSelection()
  if (!selection) return false
  const before = Array.from({ length: selection.rangeCount }, (_, i) => selection.getRangeAt(i))
  const holder = document.createElement('span')
  holder.textContent = text
  Object.assign(holder.style, { position: 'fixed', top: '0', opacity: '0', whiteSpace: 'pre', userSelect: 'text', webkitUserSelect: 'text' })
  // The browser may say that it copied without asking for the text.
  let isTaken = false
  const setText = (event: ClipboardEvent) => {
    event.preventDefault()
    event.stopImmediatePropagation()
    event.clipboardData?.setData('text/plain', text)
    isTaken = Boolean(event.clipboardData)
  }
  document.body.append(holder)
  document.addEventListener('copy', setText, true)
  try {
    selection.selectAllChildren(holder)
    return document.execCommand('copy') && isTaken
  } catch {
    return false
  } finally {
    document.removeEventListener('copy', setText, true)
    holder.remove()
    selection.removeAllRanges()
    before.forEach((range) => selection.addRange(range))
  }
}

/** The toast that tells what became of a copy. */
export function copyToast(copied: boolean): { title: string; description?: string; variant?: 'warning' } {
  if (copied) return { title: 'Copied to clipboard' }
  return { title: 'Could not copy', description: 'The browser refused. Select the text and copy it yourself.', variant: 'warning' }
}
