const plain = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, '')

/** What a list calls a model. Some agents name only a family, such as Opus, and tell the version
 *  that answers beside it. */
export function modelLabel(name: string, runs = ''): string {
  if (plain(name).includes(plain(runs))) return name
  return plain(runs).startsWith(plain(name)) ? runs : `${name} · ${runs}`
}
