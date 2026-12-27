/** The parts of a text, where every second one is what was searched for. The daemon looks for the
 *  search as it stands, not for its words. */
export function splitMatches(text: string, query: string): string[] {
  const wanted = query.trim()
  if (!wanted) return [text]
  return text.split(new RegExp(`(${wanted.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'gi'))
}
