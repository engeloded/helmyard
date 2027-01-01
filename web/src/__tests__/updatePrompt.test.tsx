import { act, fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { UpdateJob, UpdateStatus } from '../api/update'
import { UpdatePanel } from '../components/settings/UpdatePanel'
import { Toaster } from '../components/Toaster'
import { ToastProvider } from '../components/ui/toast'
import { useToast } from '../hooks/useToast'
import { useUpdatePrompt } from '../hooks/useUpdatePrompt'

const api = vi.hoisted(() => ({ startUpdate: vi.fn(), lookForUpdate: vi.fn() }))
const shell = vi.hoisted(() => ({ healthz: {} as { update?: unknown; version?: string } }))
vi.mock('../api/client', () => api)
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const NOTES = 'https://notes.example/v1.1.0'
const status = (more: Partial<UpdateStatus> = {}): UpdateStatus => ({ current: '1.0.0', check: true, offer: { version: '1.1.0', notes: NOTES }, ...more })
const job = (phase: UpdateJob['phase'], more: Partial<UpdateJob> = {}): UpdateJob => ({
  from: '1.0.0', to: '1.1.0', phase, started_at: '2030-01-02T03:04:05Z', running: ['downloading', 'installing', 'going_back'].includes(phase), ...more,
})

function Page({ update }: { update?: UpdateStatus }) {
  const { toasts, toast, dismiss } = useToast()
  useUpdatePrompt(update, toast, dismiss)
  return (
    <ToastProvider>
      <Toaster toasts={toasts} onDismiss={dismiss} />
    </ToastProvider>
  )
}
const click = (name: string) => act(async () => fireEvent.click(screen.getByRole('button', { name })))

beforeEach(() => {
  window.localStorage.clear()
  Object.values(api).forEach((mock) => mock.mockReset())
})

describe('The offer of a new release', () => {
  it('names the version, links to its notes and installs nothing before the click', async () => {
    api.startUpdate.mockResolvedValue(status({ job: job('downloading') }))
    const { rerender } = render(<Page />)
    expect(screen.queryByText(/is available/)).toBeNull()
    rerender(<Page update={status()} />)
    rerender(<Page update={status()} />)
    expect(screen.getAllByText('SessionBay 1.1.0 is available')).toHaveLength(1)
    const notes = screen.getByRole('link', { name: 'Release notes' })
    expect(notes).toHaveAttribute('href', NOTES)
    expect(notes).toHaveAttribute('target', '_blank')
    expect(document.activeElement).toBe(document.body)
    expect(api.startUpdate).not.toHaveBeenCalled()

    await click('Update')
    expect(api.startUpdate).toHaveBeenCalledExactlyOnceWith('1.1.0')
    expect(screen.queryByText('SessionBay 1.1.0 is available')).toBeNull()
    // Read before the click: an earlier update that failed is not this one.
    rerender(<Page update={status({ job: job('failed', { to: '1.0.9', started_at: '2029-01-01T00:00:00Z' }) })} />)
    expect(screen.getByText('Starting the update to 1.1.0…')).toBeInTheDocument()
    rerender(<Page update={status({ job: job('installing') })} />)
    expect(screen.getByText('Installing SessionBay 1.1.0…')).toBeInTheDocument()
    rerender(<Page update={{ current: '1.1.0', check: true, job: job('done') }} />)
    expect(screen.getByText('SessionBay was updated to 1.1.0')).toBeInTheDocument()
    expect(screen.queryByText('Installing SessionBay 1.1.0…')).toBeNull()
  })

  it.each(['Later', 'Dismiss'])('is made once for each version, after %s', async (answer) => {
    const { unmount } = render(<Page update={status()} />)
    await click(answer)
    expect(screen.queryByText(/is available/)).toBeNull()
    expect(api.startUpdate).not.toHaveBeenCalled()
    unmount()
    const { rerender } = render(<Page update={status()} />)
    expect(screen.queryByText(/is available/)).toBeNull()
    rerender(<Page update={status({ offer: { version: '1.2.0', notes: NOTES } })} />)
    expect(screen.getByText('SessionBay 1.2.0 is available')).toBeInTheDocument()
  })

  it('says why an update went back, and does not offer that version again', () => {
    const { rerender } = render(<Page update={status({ job: job('going_back') })} />)
    expect(screen.getByText('Going back to SessionBay 1.0.0…')).toBeInTheDocument()
    rerender(<Page update={status({ job: job('went_back', { error: 'the service did not start' }) })} />)
    expect(screen.getByText('SessionBay 1.1.0 did not work, so 1.0.0 runs again')).toBeInTheDocument()
    expect(screen.getByText('the service did not start')).toBeInTheDocument()
    expect(screen.queryByText(/is available/)).toBeNull()
  })

  it('has no button where SessionBay cannot update itself, and tells a refusal', async () => {
    const { unmount } = render(<Page update={status({ by_hand: 'run sessionbay update' })} />)
    expect(screen.getByText(/run sessionbay update/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Update' })).toBeNull()
    unmount()
    api.startUpdate.mockRejectedValue(new Error('another version is offered by now'))
    render(<Page update={status()} />)
    await click('Update')
    expect(screen.getByText('another version is offered by now')).toBeInTheDocument()
  })
})

describe('The version in the Settings', () => {
  it.each([{ version: '1.0.0' }, { version: '1.0.0', update: status() }])('links to the source and names the licence', (healthz) => {
    shell.healthz = healthz
    render(<UpdatePanel />)
    expect(screen.getByRole('link', { name: 'Source' })).toHaveAttribute('href', 'https://github.com/engeloded/sessionbay')
    expect(screen.getByText(/AGPL-3\.0/)).toBeInTheDocument()
  })

  it('has no button for a build from the source', () => {
    shell.healthz = { version: 'dev' }
    render(<UpdatePanel />)
    expect(screen.getByText(/SessionBay dev/)).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('says after a click that it is up to date, or why it cannot tell, also with the checks turned off', async () => {
    const off = status({ offer: undefined, check: false })
    shell.healthz = { update: off }
    render(<UpdatePanel />)
    expect(screen.getByText('SessionBay 1.0.0')).toBeInTheDocument()
    expect(screen.queryByText(/up to date/)).toBeNull()
    api.lookForUpdate.mockResolvedValue({ ...off, checked_at: new Date().toISOString() })
    await click('Check for updates')
    expect(screen.getByRole('status')).toHaveTextContent('You’re up to date.')
    api.lookForUpdate.mockResolvedValue({ ...off, checked_at: new Date().toISOString(), error: 'the newest release could not be read: offline' })
    await click('Check for updates')
    expect(screen.getByRole('alert')).toHaveTextContent('could not be read: offline')
    expect(screen.queryByText(/up to date/)).toBeNull()
    api.lookForUpdate.mockRejectedValue(new Error('no contact'))
    await click('Check for updates')
    expect(screen.getByRole('alert')).toHaveTextContent('no contact')
  })

  it('checks, offers and updates once that is confirmed', async () => {
    shell.healthz = { update: status({ offer: undefined, checked_at: new Date().toISOString() }) }
    render(<UpdatePanel />)
    expect(screen.getByText(/up to date/)).toBeInTheDocument()
    api.lookForUpdate.mockResolvedValue(status())
    await click('Check for updates')
    expect(screen.getByRole('link', { name: 'Release notes' })).toHaveAttribute('href', NOTES)
    api.startUpdate.mockResolvedValue(status({ job: job('downloading') }))
    await click('Update to 1.1.0…')
    await click('Cancel')
    await click('Update to 1.1.0…')
    expect(screen.getByText(/Your sessions keep running/)).toBeInTheDocument()
    expect(api.startUpdate).not.toHaveBeenCalled()
    await click('Update')
    expect(api.startUpdate).toHaveBeenCalledWith('1.1.0')
    expect(screen.getByRole('status')).toHaveTextContent('Downloading SessionBay 1.1.0…')
  })

  it('says why the last update failed and lets the user try again', () => {
    shell.healthz = { update: status({ job: job('failed', { error: 'offline' }) }) }
    render(<UpdatePanel />)
    expect(screen.getByRole('alert')).toHaveTextContent('SessionBay was not updated to 1.1.0: offline')
    expect(screen.getByRole('button', { name: 'Update to 1.1.0…' })).toBeEnabled()
  })
})
