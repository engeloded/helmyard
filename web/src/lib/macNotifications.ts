const byBrand = ['Google Chrome', 'Microsoft Edge', 'Brave', 'Opera', 'Vivaldi']

type Hints = { userAgentData?: { brands?: { brand: string }[] } }

/** The browser as macOS lists it, "" when it cannot be told. */
function browserName(): string {
  const brands = (navigator as Navigator & Hints).userAgentData?.brands
  // Browsers built on Chromium have Chrome's user agent, but their own brand or none.
  if (brands) return byBrand.find((name) => brands.some(({ brand }) => brand === name)) ?? ''
  const agent = navigator.userAgent
  if (/Edg\//.test(agent)) return 'Microsoft Edge'
  if (/Firefox\//.test(agent)) return 'Firefox'
  if (/Chrome\//.test(agent)) return 'Google Chrome'
  return /Safari\//.test(agent) ? 'Safari' : ''
}

/** What macOS has to allow before a notification of this browser shows, null on other systems. */
export function macNotificationHint(): string | null {
  // An iPad says that it is a Mac, but has a touch screen.
  if (!/Macintosh/.test(navigator.userAgent) || navigator.maxTouchPoints > 1) return null
  const name = browserName()
  const app = name === 'Safari' ? '' : ` The installed app counts as ${name || 'the browser'}.`
  return `macOS shows notifications only after you allow them in System Settings → Notifications → ${name || 'your browser'}.${app}`
}
