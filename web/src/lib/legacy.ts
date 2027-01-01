// What the browser kept under the app's earlier name is copied to today's names, once. The name is in
// internal/legacy, which alone has it. Imported first, so that nothing is read before.
import names from '../../../internal/legacy/names.json'

const DONE = 'sessionbay-copied'

export function adoptStorage(storage: Storage, earlier: string = names.name) {
  if (storage.getItem(DONE) !== null) return
  for (const key of Object.keys(storage)) {
    if (!key.startsWith(earlier)) continue
    const next = 'sessionbay' + key.slice(earlier.length)
    const value = storage.getItem(key)
    if (value !== null && storage.getItem(next) === null) storage.setItem(next, value)
  }
  storage.setItem(DONE, '1')
}

// Storage can be shut, as in a private window of some browsers.
try {
  adoptStorage(localStorage)
} catch {
  // The app then starts with its defaults.
}
