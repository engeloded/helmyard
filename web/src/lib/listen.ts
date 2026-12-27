/** Where the daemon listens. */
export interface Listen {
  host: string
  port: string
}

export const THIS_MACHINE = '127.0.0.1'
export const EVERY_ADDRESS = '0.0.0.0'

export function readListen(address: string): Listen {
  const at = address.lastIndexOf(':')
  if (at < 0) return { host: address, port: '' }
  return { host: address.slice(0, at).replace(/^\[|\]$/g, ''), port: address.slice(at + 1) }
}

export const writeListen = ({ host, port }: Listen) => `${host.includes(':') ? `[${host}]` : host}:${port}`

/** Only this machine reaches it. */
export const isLoopback = (host: string) => host === 'localhost' || host === '::1' || /^127\./.test(host)

export const isPort = (port: string) => /^\d{1,5}$/.test(port) && Number(port) > 0 && Number(port) < 65536
