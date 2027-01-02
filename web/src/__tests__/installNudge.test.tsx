import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { InstallNudge } from '@/components/InstallNudge'
import { installSteps } from '@/lib/installHelp'
import { renderInRouter } from './renderInRouter'

const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1'
const MAC_SAFARI = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15'
const MAC_CHROME = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36'
const ANDROID = 'Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36'
const LINUX = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36'

const nudge = () => screen.queryByRole('complementary', { name: 'Install SessionBay' })

function browser(userAgent: string, more: { standalone?: boolean; displayStandalone?: boolean } = {}) {
  vi.stubGlobal('navigator', { userAgent, maxTouchPoints: 0, standalone: more.standalone })
  vi.stubGlobal('matchMedia', () => ({ matches: more.displayStandalone === true }))
}

async function show(available: boolean, path = '/', onInstall = vi.fn(() => Promise.resolve())) {
  // The router draws a moment later.
  await act(async () => {
    renderInRouter(() => <InstallNudge available={available} onInstall={onInstall} />, path)
  })
  return onInstall
}

describe('installSteps', () => {
  it('knows each browser that installs from its menus, and no other', () => {
    expect(installSteps(IPHONE, 5, true)).toContain('Share')
    expect(installSteps(MAC_SAFARI, 5, true)).toContain('Share') // an iPad
    expect(installSteps(MAC_SAFARI, 0, true)).toContain('Add to Dock')
    expect(installSteps(ANDROID, 5, true)).toContain('menu')
    expect(installSteps(MAC_CHROME, 0, true)).toBeNull()
    expect(installSteps(LINUX, 0, true)).toBeNull()
  })

  it('says why where a Chromium browser cannot install', () => {
    expect(installSteps(LINUX, 0, false)).toContain('HTTPS')
    expect(installSteps(ANDROID, 5, false)).toContain('HTTPS')
  })
})

describe('InstallNudge', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => vi.unstubAllGlobals())

  it('tells the steps where there is no prompt, without an Install button', async () => {
    browser(IPHONE)
    await show(false)
    expect(nudge()).toHaveTextContent('Add to Home Screen')
    expect(screen.queryByRole('button', { name: 'Install' })).toBeNull()
  })

  it('offers the browser’s prompt, and stays away after it', async () => {
    browser(LINUX)
    const onInstall = await show(true)
    fireEvent.click(screen.getByRole('button', { name: 'Install' }))
    expect(onInstall).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(nudge()).toBeNull())
  })

  it('remembers "Not now"', async () => {
    browser(IPHONE)
    await show(false)
    fireEvent.click(screen.getByRole('button', { name: 'Not now' }))
    expect(nudge()).toBeNull()
    await show(false)
    expect(nudge()).toBeNull()
  })

  it.each([
    ['display-mode standalone', { displayStandalone: true }],
    ['navigator.standalone', { standalone: true }],
  ])('is not shown in the installed app (%s)', async (_, installed) => {
    browser(IPHONE, installed)
    await show(true)
    expect(nudge()).toBeNull()
  })

  it.each(['/sessions/abc', '/editor', '/setup'])('leaves %s alone', async (path) => {
    browser(IPHONE)
    await show(true, path)
    expect(nudge()).toBeNull()
  })

  it('has nothing to say to a browser that cannot install', async () => {
    browser(LINUX)
    await show(false)
    expect(nudge()).toBeNull()
  })

  it('goes away when the app is installed some other way', async () => {
    browser(ANDROID)
    await show(false)
    act(() => void window.dispatchEvent(new Event('appinstalled')))
    expect(nudge()).toBeNull()
  })
})
