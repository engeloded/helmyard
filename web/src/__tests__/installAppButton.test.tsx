import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, cleanup } from '@testing-library/react'
import { InstallAppButton } from '@/components/InstallAppButton'
import type { InstallPromptState } from '@/lib/useInstallPrompt'

// InstallAppButton is a presentation-only component — it receives the shared
// install-prompt state (available + onInstall) from useInstallPrompt, which is
// called once in the shell. These tests verify the rendering contract: renders
// nothing when unavailable, renders the button (or full labeled row) when
// available, and calls onInstall on click. The hook's event/listener/dismissal
// behavior is tested in useInstallPrompt.test.tsx.

const unavailable: InstallPromptState = { available: false, onInstall: vi.fn(() => Promise.resolve()) }
const available: InstallPromptState = { available: true, onInstall: vi.fn(() => Promise.resolve()) }

describe('InstallAppButton (default variant="button")', () => {
  afterEach(() => cleanup())

  it('renders nothing when install is unavailable (iOS Safari posture)', () => {
    const { container } = render(<InstallAppButton {...unavailable} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('renders an Install button when install is available', () => {
    render(<InstallAppButton {...available} />)
    expect(screen.getByRole('button', { name: 'Install app' })).toBeInTheDocument()
  })

  it('calls onInstall on click (user gesture)', async () => {
    const onInstall = vi.fn(() => Promise.resolve())
    render(<InstallAppButton available onInstall={onInstall} />)
    await fireEvent.click(screen.getByRole('button', { name: 'Install app' }))
    expect(onInstall).toHaveBeenCalledTimes(1)
  })
})

describe('InstallAppButton variant="row" (mobile overflow Sheet)', () => {
  afterEach(() => cleanup())

  it('renders NOTHING — no wrapper, no label, no divider — when install is unavailable', () => {
    // Regression: the mobile "More" Sheet previously wrapped the button in a
    // py-3 row div inside a divide-y parent. When unavailable the wrapper still
    // painted, leaving a visible empty row + a stray top border on iOS Safari /
    // desktop FF (the common mobile case).
    const { container } = render(<InstallAppButton variant="row" {...unavailable} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('renders the full labeled row (label + button) when install is available', () => {
    render(<InstallAppButton variant="row" {...available} />)
    expect(screen.getByText('Install app')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Install app' })).toBeInTheDocument()
  })

  it('calls onInstall on click from the row variant', async () => {
    const onInstall = vi.fn(() => Promise.resolve())
    render(<InstallAppButton variant="row" available onInstall={onInstall} />)
    await fireEvent.click(screen.getByRole('button', { name: 'Install app' }))
    expect(onInstall).toHaveBeenCalledTimes(1)
  })
})
