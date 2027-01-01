// The picture of a drag: a small card with the icon and the name of what is dragged. Without one the
// browser draws its own, and for a link that is its address.

/** The icon of what is dragged: the state of a session, or the icon of a page. */
const ICON = '[data-state-dot], svg'
/** From the edge of the picture to the card, so that its shadow fits in. */
const MARGIN = 12
/** From the edge of the card to the pointer, which is over the icon. */
const GRIP = 18

/** The first text that is in sight, as a whole. */
function textOf(element: Element): string {
  const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
  while (walker.nextNode()) {
    const parent = walker.currentNode.parentElement
    if (parent && !parent.closest('.sr-only') && walker.currentNode.textContent?.trim()) return parent.textContent!.trim()
  }
  return ''
}

/** What is on the card of an element that is dragged. */
function contentOf(source: HTMLElement): { name: string; icon: Element | null } {
  // The header of a pane has buttons too, and its name is its heading.
  const heading = source.querySelector('h1')
  return {
    name: source.dataset.name || (heading?.textContent?.trim() ?? '') || textOf(source) || (source.getAttribute('aria-label') ?? ''),
    icon: (heading?.parentElement ?? source).querySelector(ICON),
  }
}

/** Shows a card at the pointer for the drag that starts now. */
export function showDragCard(data: DataTransfer, source: HTMLElement) {
  const { name, icon } = contentOf(source)
  if (!name) return
  const picture = document.createElement('div')
  picture.dataset.dragCard = ''
  picture.setAttribute('aria-hidden', 'true')
  picture.className = 'pointer-events-none fixed left-0 w-max'
  Object.assign(picture.style, { top: '-1000px', padding: `${MARGIN}px` })
  const card = document.createElement('div')
  card.className = 'flex h-10 max-w-64 items-center gap-2.5 rounded-xl border border-primary bg-popover px-3.5 text-sm font-medium text-popover-foreground shadow-md'
  if (icon) {
    const copy = icon.cloneNode(true) as Element
    copy.setAttribute('class', icon.matches('svg') ? 'h-4 w-4 shrink-0 text-primary' : 'inline-flex shrink-0 items-center')
    card.append(copy)
  }
  const label = document.createElement('span')
  label.className = 'min-w-0 truncate'
  label.textContent = name
  card.append(label)
  picture.append(card)
  document.body.append(picture)
  data.setDragImage(picture, MARGIN + GRIP, picture.offsetHeight / 2)
  // The browser takes the picture once this event is over.
  window.setTimeout(() => picture.remove())
}
