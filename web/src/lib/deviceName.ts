// The name that a browser proposes for itself at the login, so that the list of devices says which
// is which. The user can change it, and the server bounds and cleans whatever arrives.

/** The first that matches names the browser: most of them call themselves Chrome or Safari too. */
const BROWSERS: [RegExp, string][] = [
  [/Edg(e|A|iOS)?\//, 'Edge'],
  [/OPR\/|OPT\//, 'Opera'],
  [/SamsungBrowser\//, 'Samsung Internet'],
  [/Firefox\/|FxiOS\//, 'Firefox'],
  [/Chrome\/|Chromium\/|CriOS\//, 'Chrome'],
  [/Safari\//, 'Safari'],
]

function systemOf(userAgent: string, touchPoints: number): string {
  if (userAgent.includes('iPhone')) return 'iPhone'
  // An iPad calls itself a Mac; only it has a touch screen.
  if (userAgent.includes('iPad') || (userAgent.includes('Macintosh') && touchPoints > 1)) return 'iPad'
  if (userAgent.includes('Android')) return 'Android'
  if (userAgent.includes('CrOS')) return 'ChromeOS'
  if (userAgent.includes('Windows')) return 'Windows'
  if (userAgent.includes('Macintosh')) return 'Mac'
  return userAgent.includes('Linux') ? 'Linux' : ''
}

/** As "Safari on iPhone", or "Safari on iPhone, app" for the installed app. */
export function deviceName(userAgent: string, touchPoints: number, installed: boolean): string {
  const system = systemOf(userAgent, touchPoints)
  const known = BROWSERS.find(([sign]) => sign.test(userAgent))?.[1]
  // An app on the Home Screen of an iPhone or iPad says nothing of Safari.
  const appOfApple = (system === 'iPhone' || system === 'iPad') && userAgent.includes('AppleWebKit')
  const browser = known ?? (appOfApple ? 'Safari' : 'Browser')
  return `${browser}${system && ` on ${system}`}${installed ? ', app' : ''}`.slice(0, 60)
}
