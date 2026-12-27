import { afterEach, describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { PushPanel } from '../components/PushPanel'
import type { PushSubscriptionState } from '../hooks/usePushSubscription'

let state: PushSubscriptionState
vi.mock('../hooks/usePushSubscription', () => ({ usePushSubscription: () => state }))

const base: PushSubscriptionState = {
  status: 'unsubscribed', error: '', reason: '', lastError: '', sent: '', available: true,
  enable: async () => {}, disable: async () => {}, test: async () => {},
}

const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36'
const browser = (userAgent: string, more: object = {}) => vi.stubGlobal('navigator', { userAgent, maxTouchPoints: 0, ...more })

describe('PushPanel', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says that the browser was not asked yet', () => {
    vi.stubGlobal('Notification', { permission: 'default' })
    state = base
    render(<PushPanel />)
    expect(screen.getByText(/has not been asked/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Enable push notifications' })).toBeEnabled()
  })

  it('offers a test and what to do when nothing shows, once on', () => {
    state = { ...base, status: 'subscribed' }
    render(<PushPanel />)
    expect(screen.getByRole('button', { name: 'Send a test notification' })).toBeInTheDocument()
    expect(screen.getByText(/On an iPhone or iPad/)).toBeInTheDocument()
  })
  it('can turn push off for this device, once on', () => {
    const disable = vi.fn(async () => {})
    state = { ...base, status: 'subscribed', disable }
    render(<PushPanel />)
    screen.getByRole('button', { name: 'Disable push notifications' }).click()
    expect(disable).toHaveBeenCalled()
  })

  it.each(['subscribed', 'unsubscribed'] as const)('says on a Mac to allow the browser in the System Settings, when %s', (status) => {
    browser(mac)
    state = { ...base, status }
    render(<PushPanel />)
    expect(screen.getByText(/System Settings → Notifications → Google Chrome/)).toBeVisible()
    expect(screen.queryByText(/Nothing arrived\?/) !== null).toBe(status === 'subscribed')
  })

  it.each([
    ['Microsoft Edge', mac + ' Edg/140.0.0.0', {}],
    ['Firefox', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:140.0) Gecko/20100101 Firefox/140.0', {}],
    ['Brave', mac, { userAgentData: { brands: [{ brand: 'Chromium' }, { brand: 'Brave' }] } }],
    ['your browser', mac, { userAgentData: { brands: [{ brand: 'Chromium' }] } }],
  ])('names %s', (name, userAgent, more) => {
    browser(userAgent, more)
    state = base
    render(<PushPanel />)
    expect(screen.getByText(new RegExp(`Notifications → ${name}`))).toBeVisible()
  })

  it.each([
    ['Linux', 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0.0.0 Safari/537.36', 0],
    ['an iPad', 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.0 Safari/605.1.15', 5],
  ])('says nothing of macOS on %s', (_, userAgent, maxTouchPoints) => {
    browser(userAgent, { maxTouchPoints })
    state = { ...base, status: 'subscribed' }
    render(<PushPanel />)
    expect(screen.queryByText(/macOS/)).not.toBeInTheDocument()
  })
})
