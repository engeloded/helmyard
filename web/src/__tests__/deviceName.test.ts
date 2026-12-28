import { describe, expect, it } from 'vitest'
import { deviceName } from '../lib/deviceName'

const webkit = 'AppleWebKit/605.1.15 (KHTML, like Gecko)'
const blink = 'AppleWebKit/537.36 (KHTML, like Gecko)'
const IPHONE = `Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) ${webkit} Version/18.1 Mobile/15E148 Safari/604.1`
// An app on the Home Screen leaves the Safari words out.
const IPHONE_APP = `Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) ${webkit} Mobile/15E148`
const IPHONE_CHROME = `Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) ${webkit} CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1`
const IPHONE_FIREFOX = `Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) ${webkit} FxiOS/133.0 Mobile/15E148 Safari/605.1.15`
const IPAD_AS_MAC = `Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) ${webkit} Version/18.1 Safari/605.1.15`
const ANDROID_CHROME = `Mozilla/5.0 (Linux; Android 10; K) ${blink} Chrome/131.0.0.0 Mobile Safari/537.36`
const ANDROID_SAMSUNG = `Mozilla/5.0 (Linux; Android 10; K) ${blink} SamsungBrowser/27.0 Chrome/125.0.0.0 Mobile Safari/537.36`
const LINUX_FIREFOX = 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0'
const WINDOWS_EDGE = `Mozilla/5.0 (Windows NT 10.0; Win64; x64) ${blink} Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0`
const MAC_CHROME = `Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) ${blink} Chrome/131.0.0.0 Safari/537.36`
const CHROMEBOOK = `Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) ${blink} Chrome/131.0.0.0 Safari/537.36`

describe('deviceName', () => {
  it.each([
    [IPHONE, 5, 'Safari on iPhone'],
    [IPHONE_CHROME, 5, 'Chrome on iPhone'],
    [IPHONE_FIREFOX, 5, 'Firefox on iPhone'],
    [IPAD_AS_MAC, 5, 'Safari on iPad'],
    [IPAD_AS_MAC, 0, 'Safari on Mac'],
    [ANDROID_CHROME, 5, 'Chrome on Android'],
    [ANDROID_SAMSUNG, 5, 'Samsung Internet on Android'],
    [LINUX_FIREFOX, 0, 'Firefox on Linux'],
    [WINDOWS_EDGE, 0, 'Edge on Windows'],
    [MAC_CHROME, 0, 'Chrome on Mac'],
    [CHROMEBOOK, 0, 'Chrome on ChromeOS'],
  ])('%s', (agent, touches, name) => {
    expect(deviceName(agent, touches, false)).toBe(name)
  })

  it('says that it is the installed app', () => {
    expect(deviceName(IPHONE_APP, 5, true)).toBe('Safari on iPhone, app')
    expect(deviceName(ANDROID_CHROME, 5, true)).toBe('Chrome on Android, app')
  })

  it('falls back to Browser for what it does not know', () => {
    expect(deviceName('', 0, false)).toBe('Browser')
    expect(deviceName('curl/8.5.0', 0, false)).toBe('Browser')
    expect(deviceName('Mozilla/5.0 (Windows NT 10.0) Other/1', 0, false)).toBe('Browser on Windows')
  })
})
