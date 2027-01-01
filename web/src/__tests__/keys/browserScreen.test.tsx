import { createRef } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { BrowserScreen } from '@/components/browser/BrowserScreen'
import { hearShortcuts } from '@/lib/keys/hear'

const stops: (() => void)[] = []
afterEach(() => stops.splice(0).forEach((stop) => stop()))

describe('the keys in the built-in Browser', () => {
  it('act as shortcuts of the app, and every other one reaches the page inside it', () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    const send = vi.fn(() => true)
    const act = vi.fn()
    stops.push(hearShortcuts([{ command: 'split right', act }]))
    render(<BrowserScreen control image={createRef()} send={send} focusAddress={vi.fn()} copySelection={vi.fn()} description="d" />)
    const page = screen.getByLabelText('Chromium page input')
    const keys = () => send.mock.calls.map((call) => (call as unknown as [{ kind: string; type?: string; code?: string }])[0]).filter((sent) => sent.kind === 'key' && sent.type !== 'keyUp').map((sent) => sent.code)

    fireEvent.keyDown(page, { code: 'KeyD', key: 'd', altKey: true, shiftKey: true })
    expect(act).toHaveBeenCalledTimes(1)
    expect(keys()).toEqual([])

    fireEvent.keyDown(page, { code: 'KeyD', key: 'd' })
    fireEvent.keyDown(page, { code: 'KeyW', key: 'w', ctrlKey: true })
    expect(keys()).toEqual(['KeyD', 'KeyW'])
    vi.unstubAllGlobals()
  })
})
