const listeners = new Set<() => void>()

/** Tells the mocked shell that the world has changed. */
export const told = {
  tell: () => listeners.forEach((listener) => listener()),
  subscribe: (listener: () => void) => {
    listeners.add(listener)
    return () => void listeners.delete(listener)
  },
}
