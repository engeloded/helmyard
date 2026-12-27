// The browser's offer to install the app. It may come before React has drawn anything, or while a
// page without the button is shown, and it comes once: so it is kept here from the first script on.
// main.tsx loads this first.

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

export interface Offer {
  /** The browser's offer, which can be asked once. */
  prompt: BeforeInstallPromptEvent | null
  /** The user said no to it. The browser offers again to a page that is loaded anew. */
  declined: boolean
}

const NOTHING: Offer = { prompt: null, declined: false }
let offer = NOTHING
let listeners: (() => void)[] = []

function set(next: Offer) {
  offer = next
  listeners.forEach((listener) => listener())
}

window.addEventListener('beforeinstallprompt', (event) => {
  // The app has its own button, instead of the browser's bar.
  event.preventDefault()
  set({ prompt: event as BeforeInstallPromptEvent, declined: false })
})
window.addEventListener('appinstalled', () => set(NOTHING))

export const currentOffer = () => offer

export function onOffer(listener: () => void): () => void {
  listeners = [...listeners, listener]
  return () => {
    listeners = listeners.filter((l) => l !== listener)
  }
}

/** Asks the user with the browser's own question. It needs a click to call it from. */
export async function askToInstall(): Promise<void> {
  const { prompt } = offer
  if (!prompt) return
  set(NOTHING)
  await prompt.prompt()
  if ((await prompt.userChoice).outcome === 'dismissed') set({ prompt: offer.prompt, declined: !offer.prompt })
}
