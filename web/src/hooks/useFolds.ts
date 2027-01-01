import { browserChoice } from '@/lib/browserChoice'

/** The most folds that are remembered: groups come and go, and the oldest are let go. */
const KEPT = 200

const isList = (word: string) => {
  try {
    const list: unknown = JSON.parse(word)
    return Array.isArray(list) && list.every((item) => typeof item === 'string')
  } catch {
    return false
  }
}

export const foldChoice = browserChoice<string>('sessionbay-folds', '[]', isList)

/** What this browser has folded in the session lists, sections and groups alike. */
export function useFolds() {
  const folded: ReadonlySet<string> = new Set(JSON.parse(foldChoice.use()) as string[])
  const toggle = (key: string) =>
    foldChoice.set(JSON.stringify(folded.has(key) ? [...folded].filter((one) => one !== key) : [...folded, key].slice(-KEPT)))
  return { folded, toggle }
}
