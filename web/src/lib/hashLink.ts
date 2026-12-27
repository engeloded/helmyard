import type { MouseEvent } from 'react'

/** Click handler for a `#` link within the page: shows its target without the browser's own hash
 *  navigation. That would add a history entry the router did not number, and Back would take it
 *  for the place where the app was entered. A click that opens a new tab keeps its default. */
export function followHashLink(event: MouseEvent<HTMLAnchorElement>) {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  const id = decodeHash(event.currentTarget.hash.slice(1))
  // Sanitized markdown prefixes the ids it keeps, but not the links to them.
  const target = document.getElementById(id) ?? document.getElementById(`user-content-${id}`)
  target?.scrollIntoView({ block: 'start' })
  target?.focus({ preventScroll: true })
}

function decodeHash(hash: string) {
  try {
    return decodeURIComponent(hash)
  } catch {
    return hash
  }
}
