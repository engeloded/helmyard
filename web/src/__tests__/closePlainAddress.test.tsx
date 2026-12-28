import { act, cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ConfigFile } from '../api/types'
import { HomeClosePlain } from '../components/home/HomeClosePlain'
import { ClosePlainAddress } from '../components/remote/ClosePlainAddress'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { ORIGIN, setUp } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ getRemote: vi.fn(), getConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), toast: vi.fn(), closed: vi.fn(), changed: vi.fn() }))
vi.mock('../api/client', () => api)
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ toast: api.toast }) }))

const TEXT = '# mine\nlisten: 0.0.0.0:7171 # for the phone\nshell: [zsh]\n'
const CLOSED = '# mine\nlisten: "127.0.0.1:7171" # for the phone\nshell: [zsh]\n'
const settings = (listen: string) => ({ listen }) as unknown as ConfigFile['settings']
const file = (more: Partial<ConfigFile> = {}): ConfigFile => ({
  valid: true, problems: [], warnings: [], settings: settings('0.0.0.0:7171'), changed: [], path: '/h/config.yaml', exists: true, revision: 'r1', text: TEXT,
  fields: [], restart: { needed: false, available: true }, started_at: 't1', ...more,
})
const saved = (more: Partial<ConfigFile> = {}) =>
  file({ text: CLOSED, revision: 'r2', settings: settings('127.0.0.1:7171'), changed: ['listen'], restart: { needed: true, available: true }, ...more })
const offered = setUp({ open_listen: '0.0.0.0:7171' })
const refused = (says: string, reason: string, status = 409) => new APIError(says, status, { reason, error: says })

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  window.localStorage.clear()
  api.getRemote.mockResolvedValue(offered)
  api.getConfig.mockResolvedValue(file())
  api.saveConfig.mockResolvedValue(saved())
  api.applyConfig.mockResolvedValue({ restarting: true, started_at: 't1' })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

const card = () => screen.queryByRole('region', { name: 'Plain address' })
const button = (name = 'Close the plain address') => screen.getByRole('button', { name })
const press = async (name?: string) => act(async () => void fireEvent.click(button(name)))
const tick = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)))

async function show(status = offered) {
  renderInRouter(() => <ClosePlainAddress status={status} toast={api.toast} onClosed={api.closed} onChanged={api.changed} />)
  await act(async () => {})
}

describe('Close the plain address: the card', () => {
  it('is not there without an address to close', async () => {
    await show(setUp())
    expect(card()).toBeNull()
  })

  it('says what closing does', async () => {
    await show()
    expect(card()).toHaveTextContent('You are here over https now')
    expect(card()).toHaveTextContent('over plain http on the network too, at 0.0.0.0:7171')
    expect(card()).toHaveTextContent(`Then only ${ORIGIN} and the computer that runs Helmyard itself lead here`)
    expect(card()).toHaveTextContent('Sessions keep running')
    expect(screen.queryByRole('button', { name: 'Not now' })).toBeNull()
  })
})

describe('Close the plain address: the click', () => {
  it('saves listen on this computer only, restarts, and says that it is closed', async () => {
    vi.useFakeTimers()
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockRejectedValueOnce(new Error('away')).mockResolvedValue(saved({ started_at: 't2', restart: { needed: false, available: true } }))
    await press()
    expect(api.saveConfig).toHaveBeenCalledWith(CLOSED, 'r1')
    expect(card()).toHaveTextContent('Helmyard restarts')
    await tick(1000)
    await tick(1000)
    expect(api.closed).toHaveBeenCalled()
    expect(api.toast).toHaveBeenCalledWith({ title: 'The plain address is closed' })
    expect(card()).toBeNull()
  })

  it('does nothing on a second click while it runs', async () => {
    api.getConfig.mockReturnValue(new Promise(() => {}))
    await show()
    await press()
    fireEvent.click(screen.getByRole('button', { name: /Closing|Close the plain address/ }))
    expect(api.getConfig).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['whose text is withheld', file({ withheld: 'it holds a key', text: '', settings: null })],
    ['that is not valid', file({ valid: false, settings: null })],
    ['that cannot be edited here', file({ text: 'a: [\n' })],
  ])('says what to do by hand with a file %s, and changes nothing', async (_, read) => {
    api.getConfig.mockResolvedValue(read)
    await show()
    await press()
    expect(card()).toHaveTextContent('listen: 127.0.0.1:7171')
    expect(card()).toHaveTextContent('/h/config.yaml')
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).not.toHaveBeenCalled()
  })

  it('changes nothing while the file has other changes that are not in force, and leads to the Settings', async () => {
    api.getConfig.mockResolvedValue(file({ changed: ['shell'], restart: { needed: true, available: true } }))
    await show()
    await press()
    expect(card()).toHaveTextContent('other changes that are not in force')
    expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/settings/network')
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).not.toHaveBeenCalled()
  })

  it('only restarts when the one change not in force is this one', async () => {
    api.getConfig.mockResolvedValue(saved())
    api.applyConfig.mockRejectedValue(refused('VS Code is being installed', 'editor_busy'))
    await show()
    await press()
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).toHaveBeenCalled()
  })

  it('says how to restart where Helmyard cannot do it', async () => {
    api.saveConfig.mockResolvedValue(saved({ restart: { needed: true, available: false, how: 'end helmyard serve and start it again' } }))
    await show()
    await press()
    expect(card()).toHaveTextContent('Saved, but not in force yet')
    expect(card()).toHaveTextContent('End helmyard serve and start it again.')
    expect(api.applyConfig).not.toHaveBeenCalled()
  })

  it('shows a refusal of the save in the words of the daemon', async () => {
    api.saveConfig.mockRejectedValue(refused('with this address the page you are on would not be reached any more', 'listen_not_reached'))
    await show()
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('would not be reached any more')
    expect(api.applyConfig).not.toHaveBeenCalled()
    expect(button()).toBeEnabled()
  })

  it('says that nothing is lost when the file changed meanwhile', async () => {
    api.saveConfig.mockRejectedValue(refused('the file was changed', 'config_changed'))
    await show()
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('changed meanwhile, so nothing was written')
  })

  it('says that it is saved when the restart is refused, and then tries the restart alone', async () => {
    api.applyConfig.mockRejectedValueOnce(refused('VS Code is being installed or removed', 'editor_busy'))
    await show()
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('Saved, but not in force yet. VS Code is being installed or removed')
    expect(api.changed).toHaveBeenCalled()
    api.applyConfig.mockReturnValue(new Promise(() => {}))
    await press('Try the restart again')
    expect(api.getConfig).toHaveBeenCalledTimes(1)
    expect(api.saveConfig).toHaveBeenCalledTimes(1)
    expect(api.applyConfig).toHaveBeenCalledTimes(2)
  })

  it('says that Helmyard did not restart when no answer came and it stays', async () => {
    vi.useFakeTimers()
    api.applyConfig.mockRejectedValue(new TypeError('network'))
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockResolvedValue(saved())
    await press()
    for (let i = 0; i < 12; i++) await tick(1000)
    expect(screen.getByRole('alert')).toHaveTextContent('did not restart')
    expect(api.closed).not.toHaveBeenCalled()
  })

  it('says that Helmyard has not come back', async () => {
    vi.useFakeTimers()
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockRejectedValue(new Error('away'))
    await press()
    for (let i = 0; i < 95; i++) await tick(1000)
    expect(card()).toHaveTextContent('Helmyard has not come back')
  })
})

describe('Close the plain address: in the Settings', () => {
  it('stands above the address, without "Not now", also after it was put aside on Home', async () => {
    window.localStorage.setItem('helmyard-close-plain-dismissed', '1')
    renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.changed} />)
    expect(await screen.findByRole('region', { name: 'Plain address' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Not now' })).toBeNull()
  })
})

describe('Close the plain address: on Home', () => {
  const home = async () => {
    renderInRouter(HomeClosePlain)
    await act(async () => {})
  }

  it('asks once and offers it, until "Not now"', async () => {
    await home()
    expect(card()).toBeInTheDocument()
    await press('Not now')
    expect(card()).toBeNull()
    expect(api.getRemote).toHaveBeenCalledTimes(1)
    cleanup()
    await home()
    expect(card()).toBeNull()
    expect(api.getRemote).toHaveBeenCalledTimes(1)
  })

  it('shows nothing when the status cannot be read, or has nothing to close', async () => {
    api.getRemote.mockRejectedValue(new Error('no'))
    await home()
    expect(card()).toBeNull()
    cleanup()
    api.getRemote.mockResolvedValue(setUp())
    await home()
    expect(card()).toBeNull()
  })
})
