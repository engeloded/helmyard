/** The user is selecting some of what the element shows, or has done so to copy it. */
export function isSelecting(el: HTMLElement): boolean {
  const selection = document.getSelection()
  return selection !== null && !selection.isCollapsed && el.contains(selection.anchorNode)
}
