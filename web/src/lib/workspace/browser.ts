export function webAddress(text: string): URL | null {
  const address = text.trim()
  if (!/^https?:\/\//i.test(address)) return null
  try {
    const url = new URL(address)
    return !url.username && !url.password ? url : null
  } catch {
    return null
  }
}

/** The address bar also accepts a host and optional port, path, query, and fragment. */
export function enteredWebAddress(text: string): URL | null {
  const address = text.trim()
  if (/^https?:\/\//i.test(address)) return webAddress(address)
  if (!/^(?:\[[\da-f:.]+\]|[^:/\\?#\s@]+)(?::\d+)?(?:[/?#]|$)/i.test(address)) return null

  const url = webAddress(`https://${address}`)
  if (!url) return null
  const host = url.hostname.replace(/\.$/, '')
  const local = !host.includes('.') && !host.startsWith('[')
    || /\.(?:local|localhost)$/.test(host)
    || /^(?:10\.|127\.|169\.254\.|172\.(?:1[6-9]|2\d|3[01])\.|192\.168\.)\d+(?:\.\d+){1,2}$/.test(host)
    || host === '[::1]'
  return local ? webAddress(`http://${address}`) : url
}
