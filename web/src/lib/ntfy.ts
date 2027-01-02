// What the pages know about alerts through ntfy.

const LETTERS = 'abcdefghijklmnopqrstuvwxyz234567'

/** A topic that nobody guesses. crypto.randomUUID needs HTTPS, getRandomValues does not. */
export const randomTopic = () => 'sessionbay-' + Array.from(crypto.getRandomValues(new Uint8Array(26)), (byte) => LETTERS[byte % 32]).join('')

/** The address that links in alerts open and where it is from, as the daemon takes it. */
export function linkBase(publicUrl: string, allowedOrigins: string[], remoteOrigin: string, listen: string): { base: string; from: string } {
  if (publicUrl) return { base: publicUrl.replace(/\/$/, ''), from: 'Address in links' }
  if (allowedOrigins[0]) return { base: allowedOrigins[0], from: 'the first of Other addresses' }
  if (remoteOrigin) return { base: remoteOrigin, from: 'the address of Remote access' }
  return { base: `http://${listen.replace(/^(0\.0\.0\.0|\[::\])(?=:)/, '<this-machine>')}`, from: 'the listen address' }
}
