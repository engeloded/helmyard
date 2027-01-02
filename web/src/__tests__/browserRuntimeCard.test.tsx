import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { BrowserRuntimeCard } from '@/components/browser/BrowserRuntimeCard'

const shell = vi.hoisted(() => ({ useShell: vi.fn() }))
vi.mock('@/routes/shellContext', () => shell)

it.each([
  ['hardware', undefined, 'Hardware acceleration', undefined],
  ['software', 'access', 'Software rendering', 'The SessionBay service cannot access the host GPU.'],
  ['software', undefined, 'Software rendering', undefined],
  ['unknown', 'driver', 'Unknown', 'The host is missing the Mesa Vulkan driver.'],
  ['unknown', 'driver_and_access', 'Unknown', 'The host is missing the Mesa Vulkan driver and the SessionBay service cannot access the GPU.'],
  ['unknown', undefined, 'Unknown', undefined],
])('shows %s graphics with setup state %s', (graphics, graphicsSetup, label, reason) => {
  shell.useShell.mockReturnValue({ browser: { runtime: { supported: true, installed: true, usable: true, graphics, graphicsSetup } } })
  render(<BrowserRuntimeCard />)
  expect(screen.getByText(`Graphics: ${label}.`)).toBeInTheDocument()
  expect(screen.queryByText('sessionbay browser setup') !== null).toBe(!!reason)
  if (reason) expect(screen.getByText(`${reason} Chromium can browse using software rendering.`)).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Copy the command' }) !== null).toBe(!!reason)
})

it('asks for a reboot after GPU setup and offers no installation command', () => {
  shell.useShell.mockReturnValue({
    browser: { runtime: { supported: true, installed: true, usable: true, graphics: 'software', graphicsSetup: 'restart_required' } },
  })
  render(<BrowserRuntimeCard />)
  expect(screen.getByText('GPU setup is complete')).toBeVisible()
  expect(screen.getByText(/Reboot the SessionBay host/)).toBeVisible()
  expect(screen.queryByText('sessionbay browser setup')).not.toBeInTheDocument()
})
