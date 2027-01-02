// Loads the page again, once, where it is there but the app did not start: a browser can cancel the
// request for the app's script, and tries no second time. The page would stay empty.
// A file of its own, since the page allows no script inside itself. main.tsx says that it started.
addEventListener('load', () => {
  // The panes of a window share its storage, and each has a name.
  const KEY = `sessionbay-start-again:${window.name}`
  try {
    if ('started' in document.documentElement.dataset) {
      sessionStorage.removeItem(KEY)
      return
    }
    if (sessionStorage.getItem(KEY)) return
    sessionStorage.setItem(KEY, '1')
  } catch {
    return // Without a note of it, this could go on for ever.
  }
  location.reload()
})
