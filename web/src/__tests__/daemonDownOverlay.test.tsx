import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { DaemonDownOverlay } from '../components/DaemonDownOverlay'

// the full-screen daemon-unreachable overlay had no
// role="alert" — a screen-reader user was never told the daemon went down; the
// overlay was purely a silent visual takeover. It must announce itself as an
// alert region regardless of whether lastContactAgo is known.

describe('DaemonDownOverlay', () => {
  it('renders with role="alert" so assistive tech announces the outage', () => {
    render(<DaemonDownOverlay lastContactAgo={12} />)
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })

  it('shows the elapsed contact time inside the alert region', () => {
    render(<DaemonDownOverlay lastContactAgo={7} />)
    expect(screen.getByRole('alert')).toHaveTextContent('Last contact 7s ago')
  })

  it('falls back to "No contact established" inside the alert region when lastContactAgo is null', () => {
    render(<DaemonDownOverlay lastContactAgo={null} />)
    expect(screen.getByRole('alert')).toHaveTextContent('No contact established')
  })
})
