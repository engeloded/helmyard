import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { DaemonBadge } from '../components/DaemonBadge'

// One small icon: colour and shape say it to the eye, words to a pointer and a screen reader.
describe('DaemonBadge', () => {
  it.each([
    ['up', false, 'daemon up', 'text-success'],
    ['up', true, 'daemon up, live updates lost: polling', 'text-warning-foreground'],
    ['checking', false, 'checking the daemon', 'text-muted-foreground'],
    ['down', true, 'daemon down', 'text-destructive-text'],
  ] as const)('%s (polling: %s) reads "%s"', (status, polling, text, colour) => {
    render(<DaemonBadge status={status} polling={polling} />)
    expect(screen.getByText(text)).toHaveClass('sr-only')
    expect(screen.getByText(text).parentElement).toHaveClass(colour)
  })

  it('has another shape when the daemon is down, not only another colour', () => {
    const icon = (status: 'up' | 'down') => render(<DaemonBadge status={status} />).container.querySelector('svg')!.innerHTML
    expect(icon('down')).not.toBe(icon('up'))
  })
})
