/**
 * Whether every program of a machine knows this name of it: localhost, a name below it, or a loopback
 * address. No browser logs in there, unless allowed_origins names the address, which the page cannot
 * know. The name of the login link, <random>.sessionbay.localhost, is none of them.
 */
export function isCommonName(hostname: string): boolean {
  const name = hostname.toLowerCase()
  if (/^[^.]+\.sessionbay\.localhost$/.test(name)) return false
  return name === 'localhost' || name.endsWith('.localhost') || name === '[::1]' || /^127(\.\d{1,3}){3}$/.test(name)
}
