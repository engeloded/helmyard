import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { PushPanel } from '../components/PushPanel'
import type { PushSubscriptionState } from '../hooks/usePushSubscription'

let state: PushSubscriptionState
vi.mock('../hooks/usePushSubscription', () => ({ usePushSubscription: () => state }))

const base: PushSubscriptionState = {
  status: 'unsubscribed', error: '', reason: '', lastError: '', sent: '', available: true,
  enable: async () => {}, disable: async () => {}, test: async () => {},
}

describe('PushPanel', () => {
  it('says that the browser was not asked yet', () => {
    vi.stubGlobal('Notification', { permission: 'default' })
    state = base
    render(<PushPanel />)
    expect(screen.getByText(/has not been asked/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Enable push notifications' })).toBeEnabled()
    vi.unstubAllGlobals()
  })

  it('offers a test and what to do when nothing shows, once on', () => {
    state = { ...base, status: 'subscribed' }
    render(<PushPanel />)
    expect(screen.getByRole('button', { name: 'Send a test notification' })).toBeInTheDocument()
    expect(screen.getByText(/System Settings → Notifications/)).toBeInTheDocument()
  })
})
