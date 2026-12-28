/** The name of the host in what the user typed as an address, "" while it names none. */
export function hostOf(typed: string): string {
  const text = typed.trim()
  try {
    const { hostname } = new URL(text.includes('://') ? text : `https://${text}`)
    return /^([a-z0-9-]+\.)+[a-z0-9-]+$/.test(hostname) ? hostname : ''
  } catch {
    return ''
  }
}
