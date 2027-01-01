// How this browser installs a web app when it offers no prompt of its own.

/** Whether the app runs as an installed one, in a window of its own. */
export function runsInstalled(): boolean {
  return (
    window.matchMedia?.('(display-mode: standalone)').matches === true ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true
  )
}

/** What to tell a browser that has not offered to install: the steps from its own menus, or why it
 *  cannot. Null where there is nothing to tell. */
export function installSteps(userAgent: string, touchPoints: number, secure: boolean): string | null {
  // An iPad calls itself a Mac; only it has a touch screen.
  const isIOS = /iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && touchPoints > 1)
  // Apple gives a page no way to ask, so no browser there has an Install button.
  if (isIOS) return 'Safari allows no Install button. Tap Share, then “Add to Home Screen”.'
  const isChromium = /Chrome|Chromium|Edg/.test(userAgent)
  const isAndroid = /Android/.test(userAgent)
  // Over plain HTTP a browser neither offers to install nor runs a service worker.
  if (!secure && (isChromium || isAndroid)) return 'This address is plain HTTP, which cannot be installed. Open SessionBay over HTTPS to get the Install button.'
  // Chrome offers only after a moment on the page, and not where the app is installed already.
  if (isAndroid) return 'The Install button shows once the browser offers it. You can also use its menu: “Install app” or “Add to Home screen”.'
  const isMacSafari = /Macintosh/.test(userAgent) && /Safari\//.test(userAgent) && !/Chrome|Chromium|Edg|Firefox/.test(userAgent)
  if (isMacSafari) return 'In the File menu, choose “Add to Dock”.'
  return null
}
