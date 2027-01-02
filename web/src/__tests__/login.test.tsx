import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { LoginPage } from '../routes/pages/LoginPage'
import { useLoginState } from '../hooks/useLoginState'
import { rememberPage, takeRememberedPage } from '../lib/afterLogin'
import { APIError } from '../api/types'
import { changeDraft, getDraft } from '../components/advanced/commandDraft'

const commonNameMock = vi.fn()
vi.mock('../lib/loginAddress', () => ({ isCommonName: (name: string) => commonNameMock(name) }))
const logInMock = vi.fn()
const checkLoginMock = vi.fn()
vi.mock('../api/client', () => ({
  logIn: (code: string, name: string) => logInMock(code, name),
  checkLogin: () => checkLoginMock(),
  AUTH_INVALID_EVENT: 'sessionbay:auth-invalid',
}))

function Guarded() {
  return <p>{useLoginState()}</p>
}

function renderAt(path: string) {
  const root = createRootRoute({ component: () => <Outlet /> })
  const page = (p: string, component: () => React.ReactNode) => createRoute({ getParentRoute: () => root, path: p, component })
  const router = createRouter({
    routeTree: root.addChildren([page('/', () => <p>home</p>), page('/login', LoginPage), page('/sessions/$sessionId', Guarded), page('/pulls', Guarded)]),
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(<RouterProvider router={router} />)
  return router
}

const field = () => screen.findByLabelText('Login code')

beforeEach(() => {
  commonNameMock.mockReset().mockReturnValue(false)
  logInMock.mockReset().mockResolvedValue(undefined)
  checkLoginMock.mockReset().mockResolvedValue(undefined)
  sessionStorage.clear()
})
afterEach(() => window.history.replaceState(null, '', '/'))

describe('LoginPage', () => {
  it('says before a code is typed that this address takes none, and leaves the field to who allowed it', async () => {
    commonNameMock.mockReturnValue(true)
    renderAt('/login')
    expect(await screen.findByRole('note')).toHaveTextContent('open the whole link it prints')
    expect(screen.queryByText(/type the code here/)).toBeNull()
    expect(commonNameMock).toHaveBeenCalledWith(window.location.hostname)
    fireEvent.change(await field(), { target: { value: 'abcd' } })
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
    await waitFor(() => expect(logInMock).toHaveBeenCalledWith('abcd', expect.any(String)))
  })

  it('offers the code at any other address', async () => {
    renderAt('/login')
    expect(await screen.findByText(/type the code here/)).toBeInTheDocument()
    expect(screen.queryByRole('note')).toBeNull()
  })

  it('takes the code of the link, removes it from the address and waits for the button', async () => {
    window.history.replaceState(null, '', '/login#code=ABCD1234EFGH')
    renderAt('/login')
    expect(await field()).toHaveValue('ABCD1234EFGH')
    expect(window.location.hash).toBe('')
    expect(logInMock).not.toHaveBeenCalled()
  })

  it('takes the code of a link that is opened while the page is there', async () => {
    window.history.replaceState(null, '', '/login')
    logInMock.mockRejectedValue(new APIError('refused', 401))
    renderAt('/login')
    fireEvent.change(await field(), { target: { value: 'OLD' } })
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
    await screen.findByRole('alert')
    // As the browser does it: the address changes, the page stays.
    window.history.replaceState(null, '', '/login#code=NEWC0DE12345')
    act(() => void window.dispatchEvent(new HashChangeEvent('hashchange')))
    expect(await field()).toHaveValue('NEWC0DE12345')
    expect(window.location.hash).toBe('')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(logInMock).toHaveBeenCalledTimes(1)
  })

  it('posts a typed code and goes to the page the login took the user from', async () => {
    rememberPage('/sessions/s9')
    const router = renderAt('/login')
    fireEvent.change(await field(), { target: { value: ' abcd ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/sessions/s9'))
    // With a name for the device, as the browser tells what it is.
    expect(logInMock).toHaveBeenCalledWith('abcd', expect.stringContaining('Browser'))
  })

  it.each([
    [401, /wrong, used or too old/],
    [429, /Too many wrong codes/],
  ])('says why a code was refused (%i)', async (status, text) => {
    logInMock.mockRejectedValue(new APIError('refused', status))
    const router = renderAt('/login')
    fireEvent.change(await field(), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
    expect(router.state.location.pathname).toBe('/login')
  })
})

describe('the scan button', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    Reflect.deleteProperty(navigator, 'mediaDevices')
  })
  const handheld = (coarse: boolean) =>
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: coarse && query === '(pointer: coarse)', media: query, addEventListener() {}, removeEventListener() {} }))

  it.each([
    ['a phone with a camera', true, true, 1],
    ['a computer', false, true, 0],
    ['a phone over plain http, which gives no camera', true, false, 0],
  ])('%s', async (_, coarse, camera, buttons) => {
    handheld(coarse)
    if (camera) Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia: vi.fn() }, configurable: true })
    renderAt('/login')
    await field()
    expect(screen.queryAllByRole('button', { name: 'Scan QR code' })).toHaveLength(buttons)
  })
})

describe('the login gate', () => {
  it('lets a logged-in browser in', async () => {
    renderAt('/sessions/s1')
    expect(await screen.findByText('in')).toBeInTheDocument()
  })

  it('sends a browser without a login to the login page and remembers where it was', async () => {
    checkLoginMock.mockRejectedValue(new APIError('no', 401))
    const router = renderAt('/sessions/s1')
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    expect(takeRememberedPage()).toBe('/sessions/s1')
  })

  it.each(['PR_cart', 'https://github.com/acme/shop/pull/33'])('returns to the selected pull request after login (%s)', async (pr) => {
    checkLoginMock.mockRejectedValueOnce(new APIError('no', 401))
    const router = renderAt('/pulls?pr=' + encodeURIComponent(pr))
    fireEvent.change(await field(), { target: { value: 'abcd' } })
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }))
    await screen.findByText('in')
    expect(router.state.location.pathname).toBe('/pulls')
    expect(router.state.location.search).toMatchObject({ pr })
  })

  it('opens the app when the daemon does not answer, which says nothing about the login', async () => {
    checkLoginMock.mockRejectedValue(new TypeError('Failed to fetch'))
    renderAt('/sessions/s1')
    expect(await screen.findByText('in')).toBeInTheDocument()
  })

  it('goes to the login page when a later call finds the login over', async () => {
    const router = renderAt('/sessions/s1')
    await screen.findByText('in')
    await act(async () => {
      window.dispatchEvent(new CustomEvent('sessionbay:auth-invalid'))
    })
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
  })

  it('forgets what was typed for a terminal or a ticket when the login is over', async () => {
    renderAt('/sessions/s1')
    await screen.findByText('in')
    changeDraft('s1', (draft) => ({ ...draft, text: 'secret' }))
    sessionStorage.setItem('sessionbay.kept-typed', JSON.stringify([{ label: 'A-1, comment', text: 'secret' }]))
    await act(async () => {
      window.dispatchEvent(new CustomEvent('sessionbay:auth-invalid'))
    })
    expect(getDraft('s1').text).toBe('')
    expect(sessionStorage.getItem('sessionbay.kept-typed')).toBeNull()
    expect(Object.keys(sessionStorage).filter((key) => key.includes('draft'))).toEqual([])
  })

  it('never remembers an address of another site', () => {
    for (const path of ['//evil.example', 'https://evil.example', '/login']) {
      rememberPage(path)
      expect(takeRememberedPage()).toBe('/')
    }
  })
})
