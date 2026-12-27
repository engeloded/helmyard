import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { ServerRows, ServersMenu } from '@/components/ServersMenu'
import type { OtherServer } from '@/lib/servers'
import { ShellContext, type ShellState } from '@/routes/shellContext'

const show = (servers?: OtherServer[]) =>
  render(
    <ShellContext.Provider value={{ healthz: { status: 'ok', servers } } as ShellState}>
      <ServersMenu />
      <ServerRows />
    </ShellContext.Provider>,
  )
const desk = { name: 'Desk', url: 'https://desk.example' }

afterEach(cleanup)

describe('the other servers', () => {
  it('has nothing without any', () => {
    show()
    show([])
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('navigation')).toBeNull()
  })

  it('links to each from the header, beside this page and without telling it where from', () => {
    show([desk])
    fireEvent.keyDown(screen.getByRole('button', { name: 'Other servers' }), { key: 'Enter' })
    const link = screen.getByRole('menuitem', { name: /Desk/ })
    expect(link.tagName).toBe('A')
    expect(link).toHaveAttribute('href', desk.url)
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('links to each from the sheet of a phone', () => {
    show([desk])
    const link = screen.getByRole('link', { name: 'Desk' })
    expect(link).toHaveAttribute('href', desk.url)
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  })
})
