import { fireEvent, render, screen } from '@testing-library/react'
import { Outlet, RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { router as app } from '../router'

afterEach(() => vi.restoreAllMocks())

it('a page of a session that fails leaves the rest of the app, says so in its own words, and can be tried again', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  let answer: unknown = { evil: 'from elsewhere' }
  const root = createRootRoute({ component: () => <><nav>the shell</nav><Outlet /></> })
  const Page = () => <p>{answer as string}</p>
  const errorComponent = app.routesByPath['/sessions/$sessionId'].options.errorComponent
  const page = createRoute({ getParentRoute: () => root, path: '/sessions/$sessionId', component: Page, errorComponent })
  const home = createRoute({ getParentRoute: () => root, path: '/', component: () => <p>home</p> })
  const router = createRouter({ routeTree: root.addChildren([page, home]), history: createMemoryHistory({ initialEntries: ['/sessions/kf3x9a~b'] }) })
  render(<RouterProvider router={router} />)
  expect(await screen.findByRole('alert')).toHaveTextContent('This session cannot be shown')
  expect(screen.getByText('the shell')).toBeInTheDocument()
  expect(screen.queryByText(/evil|elsewhere/)).toBeNull()
  answer = 'all is well'
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByText('all is well')).toBeInTheDocument()
})

it('any other page that fails says so too, in its own words, inside the app', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const root = createRootRoute({ component: () => <><nav>the shell</nav><Outlet /></> })
  const Page = (): never => {
    throw new Error('words from elsewhere')
  }
  const page = createRoute({ getParentRoute: () => root, path: '/', component: Page })
  const router = createRouter({ routeTree: root.addChildren([page]), history: createMemoryHistory(), defaultErrorComponent: app.options.defaultErrorComponent })
  render(<RouterProvider router={router} />)
  expect(await screen.findByRole('alert')).toHaveTextContent('This page cannot be shown')
  expect(screen.getByText('the shell')).toBeInTheDocument()
  expect(screen.queryByText(/elsewhere/)).toBeNull()
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
})
