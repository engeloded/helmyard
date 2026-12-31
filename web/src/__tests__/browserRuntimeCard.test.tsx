import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { BrowserRuntimeCard } from '@/components/browser/BrowserRuntimeCard'

const shell = vi.hoisted(() => ({ useShell: vi.fn() }))
vi.mock('@/routes/shellContext', () => shell)

it.each([
  ['hardware', 'linux', 'Hardware acceleration', false],
  ['software', 'linux', 'Software rendering', true],
  ['mixed', 'linux', 'Hardware and software rendering', true],
  ['unknown', 'linux', 'Unknown', true],
  ['software', 'darwin', 'Software rendering', false],
])('shows %s graphics on %s', (graphics, hostOS, label, setup) => {
  shell.useShell.mockReturnValue({ browser: { runtime: { supported: true, installed: true, usable: true, graphics, hostOS } } })
  render(<BrowserRuntimeCard />)
  expect(screen.getByText(`Graphics: ${label}.`)).toBeInTheDocument()
  expect(screen.queryByText('helmyard browser setup') !== null).toBe(setup)
})
