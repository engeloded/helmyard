import { useLayoutEffect } from 'react'

let place = 0

/** useListPlace brings the list of a phone back to where the user left it. The page scrolls, and it is
 *  another page meanwhile. */
export function useListPlace(isList: boolean) {
  useLayoutEffect(() => {
    const page = document.getElementById('main-content')
    if (!isList || !page) return
    page.scrollTop = place
    const keep = () => {
      place = page.scrollTop
    }
    page.addEventListener('scroll', keep, { passive: true })
    return () => page.removeEventListener('scroll', keep)
  }, [isList])
}
