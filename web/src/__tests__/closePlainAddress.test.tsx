import { useState } from 'react'
import { act, cleanup, fireEvent, renderHook, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ConfigFile } from '../api/types'
import { HomeClosePlain } from '../components/home/HomeClosePlain'
import { ClosePlainAddress } from '../components/remote/ClosePlainAddress'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { useClosePlainAddress } from '../components/remote/useClosePlainAddress'
import { ORIGIN, setUp } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ getRemote: vi.fn(), lookAtRemote: vi.fn(), getConfig: vi.fn(), saveConfig: vi.fn(), applyConfig: vi.fn(), toast: vi.fn(), closed: vi.fn(), changed: vi.fn() }))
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
  api.lookAtRemote.mockResolvedValue(undefined)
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

  it('says what closing does, shortly', async () => {
    await show()
    expect(card()).toHaveTextContent('Others on the network can still open SessionBay over plain http at port 7171.')
    expect(card()).toHaveTextContent(`Then only ${ORIGIN} and the computer that runs SessionBay lead here. Sessions keep running.`)
    expect(card()).not.toHaveTextContent('0.0.0.0')
    expect(card()).not.toHaveTextContent('another computer')
    expect(screen.queryByRole('button', { name: 'Not now' })).toBeNull()
  })

  it('names every address that goes on working, and which of them may not', async () => {
    await show(setUp({ open_listen: '0.0.0.0:7171', origins: ['https://a.example.com', ORIGIN, 'https://b.example.com'] }))
    expect(card()).toHaveTextContent(`Then only https://a.example.com, ${ORIGIN}, https://b.example.com and the computer that runs SessionBay lead here.`)
    expect(card()).toHaveTextContent('If the proxy of https://a.example.com or https://b.example.com runs on another computer, that address stops working.')
  })
})

describe('Close the plain address: the click', () => {
  it('saves listen on this computer only, restarts, and says that it is closed', async () => {
    vi.useFakeTimers()
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockRejectedValueOnce(new Error('away')).mockResolvedValue(saved({ started_at: 't2', restart: { needed: false, available: true } }))
    await press()
    expect(api.saveConfig).toHaveBeenCalledWith(CLOSED, 'r1')
    expect(card()).toHaveTextContent('SessionBay restarts')
    await tick(1000)
    await tick(1000)
    expect(api.closed).toHaveBeenCalled()
    expect(api.toast).toHaveBeenCalledWith({ title: 'The plain address is closed' })
    expect(card()).toBeNull()
  })

  it('runs once, also when asked twice before the card could show that it runs', async () => {
    api.getRemote.mockReturnValue(new Promise(() => {}))
    const { result } = renderHook(() => useClosePlainAddress({ onClosed: api.closed }))
    await act(async () => {
      void result.current.close('0.0.0.0:7171')
      void result.current.close('0.0.0.0:7171')
    })
    expect(api.getRemote).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['without a reason', setUp(), ''],
    ['with the warning of the daemon', setUp({ warning: 'tailscale does not answer.' }), ' Tailscale does not answer.'],
  ])('asks the daemon first, and writes nothing where it cannot be closed any more, %s', async (_, now, why) => {
    await show()
    api.getRemote.mockResolvedValue(now)
    await press()
    expect(screen.getByRole('alert').textContent).toBe(`The plain address cannot be closed right now, so nothing was changed.${why}`)
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).not.toHaveBeenCalled()
  })

  it('takes a file whose text is withheld for one to change by hand, whatever else it says', async () => {
    api.getConfig.mockResolvedValue(file({ withheld: 'it holds a key.' }))
    await show()
    await press()
    expect(card()).toHaveTextContent('from here: it holds a key. This click changed nothing.')
    expect(card()).not.toHaveTextContent('key..')
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('does not take a change of listen to another address for its own', async () => {
    api.getConfig.mockResolvedValue(saved({ settings: settings('0.0.0.0:8000') }))
    await show()
    await press()
    expect(card()).toHaveTextContent('other changes that are not in force')
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).not.toHaveBeenCalled()
  })

  it('does not say "closed" just because nothing was to restart', async () => {
    api.applyConfig.mockResolvedValue({ restarting: false, started_at: 't1' })
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockResolvedValue(file())
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('does not run with listen: 127.0.0.1:7171')
    expect(api.closed).not.toHaveBeenCalled()
    expect(api.toast).not.toHaveBeenCalled()
  })

  it('says "closed" where nothing was to restart and the daemon runs with the change', async () => {
    api.applyConfig.mockResolvedValue({ restarting: false, started_at: 't1' })
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockResolvedValue(saved({ changed: [], restart: { needed: false, available: true } }))
    await press()
    expect(api.closed).toHaveBeenCalled()
  })

  it('does not say "closed" after a restart that did not put it in force', async () => {
    vi.useFakeTimers()
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockResolvedValue(file({ started_at: 't2' }))
    await press()
    await tick(1000)
    expect(screen.getByRole('alert')).toHaveTextContent('does not run with listen: 127.0.0.1:7171')
    expect(api.closed).not.toHaveBeenCalled()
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

  it('says how to restart where SessionBay cannot do it', async () => {
    api.saveConfig.mockResolvedValue(saved({ restart: { needed: true, available: false, how: 'end sessionbay serve and start it again' } }))
    await show()
    await press()
    expect(card()).toHaveTextContent('Saved, but not in force yet')
    expect(card()).toHaveTextContent('End sessionbay serve and start it again.')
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

  it('says that it is saved when the restart is refused, and reads the file again before it tries once more', async () => {
    api.applyConfig.mockRejectedValueOnce(refused('VS Code is being installed or removed', 'editor_busy'))
    await show()
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('Saved, but not in force yet. VS Code is being installed or removed.')
    expect(api.changed).toHaveBeenCalled()
    api.getConfig.mockResolvedValue(saved())
    api.applyConfig.mockReturnValue(new Promise(() => {}))
    await press('Try the restart again')
    expect(api.getConfig).toHaveBeenCalledTimes(2)
    expect(api.saveConfig).toHaveBeenCalledTimes(1)
    expect(api.applyConfig).toHaveBeenCalledTimes(2)
  })

  it('puts nothing else in force when the file changed before the second try', async () => {
    api.applyConfig.mockRejectedValueOnce(refused('VS Code is being installed or removed', 'editor_busy'))
    await show()
    await press()
    api.getConfig.mockResolvedValue(saved({ changed: ['listen', 'shell'] }))
    await press('Try the restart again')
    expect(card()).toHaveTextContent('other changes that are not in force')
    expect(api.applyConfig).toHaveBeenCalledTimes(1)
  })

  it('says that SessionBay did not restart when no answer came and it stays', async () => {
    vi.useFakeTimers()
    api.applyConfig.mockRejectedValue(new TypeError('network'))
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockResolvedValue(saved())
    await press()
    for (let i = 0; i < 12; i++) await tick(1000)
    expect(screen.getByRole('alert')).toHaveTextContent('did not restart')
    expect(api.closed).not.toHaveBeenCalled()
  })

  it('says that SessionBay has not come back', async () => {
    vi.useFakeTimers()
    await show()
    api.getConfig.mockResolvedValueOnce(file()).mockRejectedValue(new Error('away'))
    await press()
    for (let i = 0; i < 95; i++) await tick(1000)
    expect(card()).toHaveTextContent('SessionBay has not come back')
  })
})

describe('Close the plain address: after the daemon started anew', () => {
  const later = setUp({ started_at: 't2' })
  /** The card with a status that the test can change. */
  async function showChanging() {
    let now = offered
    let redraw = () => {}
    function Changing() {
      const [, setTurn] = useState(0)
      redraw = () => setTurn((turn) => turn + 1)
      return <ClosePlainAddress status={now} toast={api.toast} />
    }
    renderInRouter(Changing)
    await act(async () => {})
    return async (next: typeof offered) =>
      act(async () => {
        now = next
        redraw()
      })
  }

  it('goes with its words about a restart by hand', async () => {
    api.saveConfig.mockResolvedValue(saved({ restart: { needed: true, available: false, how: 'start it again.' } }))
    const change = await showChanging()
    await press()
    expect(card()).toHaveTextContent('Saved, but not in force yet. Start it again.')
    expect(card()).not.toHaveTextContent('again..')
    await change(later)
    expect(card()).toBeNull()
  })

  it.each([
    ['the words on other changes', () => file({ changed: ['shell'], restart: { needed: true, available: true } }), 'other changes'],
    ['the words on changing it by hand', () => file({ withheld: 'it holds a key' }), 'by hand'],
  ])('goes back to the plain offer from %s', async (_, read, says) => {
    api.getConfig.mockResolvedValue(read())
    const change = await showChanging()
    await press()
    expect(card()).toHaveTextContent(says)
    await change({ ...offered, started_at: 't2' })
    expect(card()).not.toHaveTextContent(says)
    expect(button()).toBeEnabled()
  })

  it('goes back to the plain offer from a refused restart', async () => {
    api.applyConfig.mockRejectedValue(refused('busy', 'busy'))
    const change = await showChanging()
    await press()
    expect(button('Try the restart again')).toBeEnabled()
    await change({ ...offered, started_at: 't2' })
    expect(card()).not.toHaveTextContent('Saved')
    expect(button()).toBeEnabled()
  })

  it('goes with "has not come back"', async () => {
    vi.useFakeTimers()
    const change = await showChanging()
    api.getConfig.mockResolvedValueOnce(file()).mockRejectedValue(new Error('away'))
    await press()
    await change(later)
    expect(card()).toHaveTextContent('SessionBay restarts')
    for (let i = 0; i < 95; i++) await tick(1000)
    expect(card()).toBeNull()
  })
})

describe('Close the plain address: with Tailscale', () => {
  const tailscale = setUp({ open_listen: '0.0.0.0:7171', way: 'tailscale' })

  it('has Tailscale looked at first, and writes only if the address is offered after that', async () => {
    api.getRemote.mockResolvedValue(tailscale)
    api.lookAtRemote.mockImplementation(async () => void api.getRemote.mockResolvedValue(setUp({ way: 'tailscale', warning: 'Tailscale does not answer.' })))
    await show(tailscale)
    await press()
    expect(api.lookAtRemote).toHaveBeenCalledOnce()
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(card()).toHaveTextContent('nothing was changed. Tailscale does not answer.')
  })

  it('writes nothing when the look fails, and says so', async () => {
    api.getRemote.mockResolvedValue(tailscale)
    api.lookAtRemote.mockRejectedValue(refused('tailscale is not running', 'tailscale_unavailable'))
    await show(tailscale)
    await press()
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(card()).toHaveTextContent('nothing was changed. Tailscale could not be asked: tailscale is not running.')
  })

  it('can be pressed again when neither the look nor the file gives an answer', async () => {
    api.getRemote.mockResolvedValue(tailscale)
    api.lookAtRemote.mockRejectedValue(refused('tailscale is not running', 'tailscale_unavailable'))
    api.getConfig.mockRejectedValue(new Error('The file cannot be read'))
    await show(tailscale)
    await press()
    expect(screen.getByRole('alert')).toHaveTextContent('The file cannot be read')
    expect(screen.getByRole('button', { name: 'Close the plain address' })).toBeEnabled()
    expect(api.saveConfig).not.toHaveBeenCalled()
  })

  it('does not say that nothing was changed when the look fails after an earlier save', async () => {
    api.getRemote.mockResolvedValue(tailscale)
    api.applyConfig.mockRejectedValueOnce(refused('VS Code is being installed or removed', 'editor_busy'))
    await show(tailscale)
    await press()
    api.getConfig.mockResolvedValue(saved())
    api.lookAtRemote.mockRejectedValue(refused('tailscale is not running', 'tailscale_unavailable'))
    await press('Try the restart again')
    expect(card()).toHaveTextContent('Saved, but not in force yet. Tailscale could not be asked: tailscale is not running.')
    expect(card()).not.toHaveTextContent('nothing was changed')
    expect(api.applyConfig).toHaveBeenCalledOnce()
  })

  it('writes when the look went well', async () => {
    api.getRemote.mockResolvedValue(tailscale)
    await show(tailscale)
    await press()
    expect(api.saveConfig).toHaveBeenCalled()
  })

  it('asks for no look by another way', async () => {
    await show()
    await press()
    expect(api.lookAtRemote).not.toHaveBeenCalled()
    expect(api.saveConfig).toHaveBeenCalled()
  })
})

describe('Close the plain address: no longer offered at the click', () => {
  const click = async (now: ConfigFile) => {
    api.getRemote.mockResolvedValue(setUp({ warning: 'The address does not answer.' }))
    api.getConfig.mockResolvedValue(now)
    await show()
    await press()
    expect(api.saveConfig).not.toHaveBeenCalled()
    expect(api.applyConfig).not.toHaveBeenCalled()
  }

  it('says that it is closed where the daemon runs with the change', async () => {
    await click(saved({ restart: { needed: false, available: true } }))
    expect(api.toast).toHaveBeenCalledWith({ title: 'The plain address is closed' })
    expect(card()).toBeNull()
  })

  it('says that it is saved where the change is in the file and not in force', async () => {
    await click(saved())
    expect(card()).toHaveTextContent('Saved, but not in force yet. The address does not answer.')
    expect(card()).not.toHaveTextContent('nothing was changed')
  })

  it('says that nothing was changed only where the file has no such change', async () => {
    await click(file())
    expect(card()).toHaveTextContent('cannot be closed right now, so nothing was changed. The address does not answer.')
  })
})

describe('Close the plain address: in the Settings', () => {
  it('stands above the address, without "Not now", also after it was put aside on Home', async () => {
    window.localStorage.setItem('sessionbay-close-plain-dismissed', '1')
    renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.changed} />)
    expect(await screen.findByRole('region', { name: 'Plain address' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Not now' })).toBeNull()
  })
})

describe('Close the plain address: with unsaved changes', () => {
  it('does not offer the click', async () => {
    renderInRouter(() => <ClosePlainAddress status={offered} toast={api.toast} unsaved />)
    await act(async () => {})
    expect(card()).toHaveTextContent('Save or discard your unsaved changes first.')
    expect(screen.queryByRole('button', { name: 'Close the plain address' })).toBeNull()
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
