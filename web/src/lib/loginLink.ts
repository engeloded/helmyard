/** The code of a login link of this very address, or '' for anything else that a QR code can hold. */
export function codeOfLoginLink(text: string, origin: string): string {
  try {
    const link = new URL(text)
    if (link.origin !== origin || link.pathname !== '/login') return ''
    return new URLSearchParams(link.hash.slice(1)).get('code') ?? ''
  } catch {
    return ''
  }
}
