import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import type { EditorSetup } from '../api/editor'
import { EditorPanel } from '../components/editor/EditorPanel'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ getEditorSetup: vi.fn(), installEditor: vi.fn(), uninstallEditor: vi.fn() }))
const shell = vi.hoisted(() => ({ healthz: { status: 'ok', editor: { installed: true, running: true } } }))
vi.mock('../api/client', () => api)
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const LICENSE = 'https://license.example'
const setup = (more: Partial<Extract<EditorSetup, { supported: true }>> = {}): EditorSetup => ({
  supported: true, installed: false, running: false, version: '', offered: '1.2.3', license: LICENSE, accepted: false, job: null, ...more,
})
const DONE = setup({ installed: true, running: true, version: '1.2.3', accepted: true, job: { action: 'install', running: false, steps: ['ok'] } })
const working = (step: string) => setup({ job: { action: 'install', running: true, steps: ['first', step] } })

const button = (name: string) => screen.getByRole('button', { name })
const open = () => renderInRouter(EditorPanel, '/settings')

beforeEach(() => Object.values(api).forEach((mock) => mock.mockReset()))

describe('VS Code in the Settings', () => {
  it('is installed only after the license was accepted, shows its steps and then opens', async () => {
    api.getEditorSetup.mockResolvedValue(setup())
    api.installEditor.mockResolvedValue(working('Downloading VS Code 1.2.3 ...'))
    open()
    expect(await screen.findByRole('link', { name: 'Read Microsoft’s license' })).toHaveAttribute('href', LICENSE)
    expect(button('Install VS Code')).toBeDisabled()
    fireEvent.click(button('Install VS Code'))
    expect(api.installEditor).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: /Remove/ })).toBeNull()

    fireEvent.click(screen.getByRole('checkbox', { name: /I accept the license of VS Code Server 1.2.3/ }))
    vi.useFakeTimers()
    try {
      await act(async () => fireEvent.click(button('Install VS Code')))
      expect(api.installEditor).toHaveBeenCalledWith('1.2.3')
      expect(screen.getByRole('status')).toHaveTextContent('Downloading VS Code 1.2.3')
      expect(screen.queryByRole('button')).toBeNull()
      api.getEditorSetup.mockResolvedValue(DONE)
      await act(() => vi.advanceTimersByTimeAsync(2000))
    } finally {
      vi.useRealTimers()
    }
    expect(screen.getByRole('link', { name: 'Open the editor' })).toHaveAttribute('href', '/editor')
    expect(screen.queryByRole('checkbox')).toBeNull()
  })

  it('says why an install failed, and asks for the license again', async () => {
    api.getEditorSetup.mockResolvedValue(setup({ job: { action: 'install', running: false, steps: ['Downloading'], error: 'the checksum is wrong' } }))
    open()
    expect(await screen.findByRole('alert')).toHaveTextContent('could not be installed: the checksum is wrong')
    expect(button('Install VS Code')).toBeDisabled()
  })

  it('asks for the license of a newer version, and repairs one that was accepted without asking', async () => {
    api.getEditorSetup.mockResolvedValue(setup({ installed: true, running: true, version: '1.2.2' }))
    const { unmount } = open()
    expect(await screen.findByText(/comes with VS Code 1.2.3/)).toBeInTheDocument()
    expect(button('Update VS Code')).toBeDisabled()
    unmount()
    api.getEditorSetup.mockResolvedValue(setup({ installed: true, version: '1.2.3', accepted: true }))
    api.installEditor.mockResolvedValue(DONE)
    open()
    expect(await screen.findByText(/does not run/)).toBeInTheDocument()
    await act(async () => fireEvent.click(button('Repair VS Code')))
    expect(api.installEditor).toHaveBeenCalledWith('1.2.3')
  })

  it('is removed after a second click', async () => {
    api.getEditorSetup.mockResolvedValue(DONE)
    api.uninstallEditor.mockResolvedValue(setup())
    open()
    fireEvent.click(await screen.findByRole('button', { name: 'Remove VS Code…' }))
    expect(api.uninstallEditor).not.toHaveBeenCalled()
    await act(async () => fireEvent.click(button('Remove')))
    expect(api.uninstallEditor).toHaveBeenCalled()
    expect(button('Install VS Code')).toBeDisabled()
  })

  it('is not mentioned where it cannot be installed', async () => {
    api.getEditorSetup.mockResolvedValue({ supported: false })
    open()
    await act(async () => {})
    expect(screen.queryByText(/VS Code/)).toBeNull()
  })
})
